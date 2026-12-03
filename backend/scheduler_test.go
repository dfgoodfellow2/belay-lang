package backend

// CS-1: the compiled scheduler substrate. These are C-harness tests in the
// identity/foreign/RC pattern: a small C program drives the runtime surface
// directly (there is no emitted runloop yet — that is CS-2), compiled through
// the production Build seam so a compile failure here is a runtime compile
// failure, and exercised in modes selected by argv[1].
//
// The tests pin the five substrate claims the IT-5 design requires before a
// runloop can be lowered:
//
//   - spawn attribution: a main spawn carries no owner, a handler spawn (and
//     its transitive descendants) carries the loop id;
//   - childrenOf: creation order, and children_settled as the drain predicate;
//   - settle: a child completes under the budget; a parked child with no ready
//     task is the deterministic E_DEADLOCK; budget exhaustion is the same
//     deterministic failure;
//   - the inbox: bounded push (admitted/full/stopped), FIFO pop, close leaves
//     admitted work for the drain, and the blocking pop pumps rather than spins;
//   - fuel: the per-handler reset snapshots/restores the gym and reports the
//     steps used, and a task body charges the same fuel as any emitted code.

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

const schedulerHarnessC = `#include "belay_rt.h"

#include <inttypes.h>
#include <stdio.h>
#include <string.h>

static bel_gym G;

/* ---- task bodies ---- */

static bel_task_result body_noop(bel_gym *g, bel_sched *s, void *ctx) {
    (void)g;
    (void)s;
    (void)ctx;
    return BEL_TASK_DONE;
}

static bel_task_result body_mark(bel_gym *g, bel_sched *s, void *ctx) {
    (void)g;
    (void)s;
    *(int *)ctx = 1;
    return BEL_TASK_DONE;
}

/* Spawns while running. The task that carries it is owned by a loop, so the
 * grandchild must inherit the same tag (transitive attribution). */
static bel_task_result body_spawn(bel_gym *g, bel_sched *s, void *ctx) {
    (void)g;
    (void)ctx;
    bel_rt_sched_spawn(s, "grandchild", body_noop, NULL, 7, 7);
    return BEL_TASK_DONE;
}

static bel_task_result body_park(bel_gym *g, bel_sched *s, void *ctx) {
    (void)g;
    (void)s;
    (void)ctx;
    return BEL_TASK_PARKED;
}

/* Each run spawns one more owned child: a settle can never reach the closure's
 * end, so a finite budget is the honest exit. */
static bel_task_result body_chain(bel_gym *g, bel_sched *s, void *ctx) {
    (void)g;
    (void)ctx;
    bel_rt_sched_spawn(s, "chain", body_chain, NULL, 7, 7);
    return BEL_TASK_DONE;
}

static bel_task_result body_tick(bel_gym *g, bel_sched *s, void *ctx) {
    (void)s;
    (void)ctx;
    bel_tick(g, 1, 1);
    bel_tick(g, 1, 1);
    return BEL_TASK_DONE;
}

static bel_task_result body_fail(bel_gym *g, bel_sched *s, void *ctx) {
    (void)g;
    (void)s;
    (void)ctx;
    return BEL_TASK_FAILED;
}

static bel_task_result body_push(bel_gym *g, bel_sched *s, void *ctx) {
    bel_inbox *b = ctx;
    bel_loop_event ev;
    (void)g;
    (void)s;
    ev.variant = "Placed";
    ev.payload = NULL;
    (void)bel_inbox_push(b, ev);
    return BEL_TASK_DONE;
}

/* ---- modes ---- */

static void mode_attribution(void) {
    bel_sched *s = bel_rt_sched_new(&G);
    bel_loop_id orders = {"orders"};
    bel_loop_mark m;
    bel_loop_id owner;
    int64_t i;

    bel_rt_sched_spawn(s, "main_task", body_noop, NULL, 1, 1);      /* 1 */
    bel_rt_sched_with_loop(s, &orders, &m);
    bel_rt_sched_spawn(s, "handler_a", body_noop, NULL, 2, 2);      /* 2 */
    bel_rt_sched_spawn(s, "handler_b", body_spawn, NULL, 3, 3);     /* 3 */
    bel_rt_sched_restore_loop(s, &m);
    bel_rt_sched_spawn(s, "after", body_noop, NULL, 4, 4);          /* 4 */

    while (bel_rt_sched_step(s) != 0) {
        /* run the whole ready set: handler_b spawns the grandchild (5) */
    }
    for (i = 1; i <= 5; i++) {
        if (bel_rt_sched_task_owner(s, i, &owner)) {
            printf("owner %" PRId64 "=%s\n", i, owner.name);
        } else {
            printf("owner %" PRId64 "=-\n", i);
        }
    }
    printf("children=%d\n", bel_rt_sched_children_count(s, &orders));
    bel_rt_sched_free(s);
}

static void mode_children_order(void) {
    bel_sched *s = bel_rt_sched_new(&G);
    bel_loop_id orders = {"orders"};
    bel_loop_mark m;
    int64_t ids[8];
    int n;

    bel_rt_sched_spawn(s, "main", body_noop, NULL, 1, 1);           /* 1 */
    bel_rt_sched_with_loop(s, &orders, &m);
    bel_rt_sched_spawn(s, "a", body_noop, NULL, 1, 1);              /* 2 */
    bel_rt_sched_spawn(s, "b", body_noop, NULL, 1, 1);              /* 3 */
    bel_rt_sched_spawn(s, "c", body_noop, NULL, 1, 1);              /* 4 */
    bel_rt_sched_restore_loop(s, &m);

    n = bel_rt_sched_children_of(s, &orders, ids, 8);
    printf("count=%d ids=%" PRId64 ",%" PRId64 ",%" PRId64 "\n",
           n, ids[0], ids[1], ids[2]);
    printf("settled_before=%d\n", bel_rt_sched_children_settled(s, &orders));
    while (bel_rt_sched_step(s) != 0) {
    }
    printf("settled_after=%d\n", bel_rt_sched_children_settled(s, &orders));
    bel_rt_sched_free(s);
}

static void mode_settle(void) {
    bel_sched *s = bel_rt_sched_new(&G);
    bel_loop_id orders = {"orders"};
    bel_loop_mark m;
    int ran_child = 0;
    int rc;

    bel_rt_sched_with_loop(s, &orders, &m);
    bel_rt_sched_spawn(s, "child", body_mark, &ran_child, 1, 1);
    bel_rt_sched_restore_loop(s, &m);

    rc = bel_rt_sched_settle(s, &orders, 8, 1, 1);
    printf("settle=%d ran=%d settled=%d\n",
           rc, ran_child, bel_rt_sched_children_settled(s, &orders));
    bel_rt_sched_free(s);
}

static void mode_deadlock(void) {
    bel_sched *s = bel_rt_sched_new(&G);
    bel_loop_id orders = {"orders"};
    bel_loop_mark m;

    bel_rt_sched_with_loop(s, &orders, &m);
    bel_rt_sched_spawn(s, "blocked", body_park, NULL, 12, 3);
    bel_rt_sched_restore_loop(s, &m);

    bel_rt_sched_settle(s, &orders, 8, 12, 3);
    printf("SETTLE RETURNED\n");
    bel_rt_sched_free(s);
}

static void mode_budget(void) {
    bel_sched *s = bel_rt_sched_new(&G);
    bel_loop_id orders = {"orders"};
    bel_loop_mark m;

    bel_rt_sched_with_loop(s, &orders, &m);
    bel_rt_sched_spawn(s, "chain", body_chain, NULL, 4, 2);
    bel_rt_sched_restore_loop(s, &m);

    bel_rt_sched_settle(s, &orders, 5, 4, 2);
    printf("SETTLE RETURNED\n");
    bel_rt_sched_free(s);
}

static void mode_inbox(void) {
    bel_inbox *b;
    bel_loop_event ev;
    bel_loop_event out;
    bel_pop_status st;

    b = bel_inbox_new(2);
    printf("cap=%d\n", bel_inbox_capacity(b));

    ev.variant = "A";
    ev.payload = NULL;
    printf("push1=%d\n", (int)bel_inbox_push(b, ev));
    ev.variant = "B";
    printf("push2=%d\n", (int)bel_inbox_push(b, ev));
    ev.variant = "C";
    printf("push3=%d\n", (int)bel_inbox_push(b, ev));
    printf("len=%d\n", bel_inbox_len(b));

    memset(&out, 0, sizeof out);
    st = bel_inbox_pop(b, &out);
    printf("pop1=%d/%s\n", (int)st, out.variant);
    memset(&out, 0, sizeof out);
    st = bel_inbox_pop(b, &out);
    printf("pop2=%d/%s\n", (int)st, out.variant);
    printf("pop3=%d\n", (int)bel_inbox_pop(b, &out));

    bel_inbox_close(b);
    ev.variant = "D";
    printf("push4=%d\n", (int)bel_inbox_push(b, ev));
    printf("pop5=%d\n", (int)bel_inbox_pop(b, &out));
    bel_inbox_free(b);

    /* close leaves admitted work for the drain: pop_ready serves it FIFO. */
    b = bel_inbox_new(2);
    ev.variant = "X";
    ev.payload = NULL;
    (void)bel_inbox_push(b, ev);
    ev.variant = "Y";
    (void)bel_inbox_push(b, ev);
    bel_inbox_close(b);
    memset(&out, 0, sizeof out);
    st = bel_inbox_pop_ready(b, &out);
    printf("drain=%d/%s\n", (int)st, out.variant);
    memset(&out, 0, sizeof out);
    st = bel_inbox_pop_ready(b, &out);
    printf("drain=%d/%s\n", (int)st, out.variant);
    printf("drain=%d\n", (int)bel_inbox_pop_ready(b, &out));
    bel_inbox_free(b);

    /* A popped Shutdown marker stops admission even without close(). */
    b = bel_inbox_new(2);
    ev.variant = "Shutdown";
    ev.payload = NULL;
    (void)bel_inbox_push(b, ev);
    memset(&out, 0, sizeof out);
    st = bel_inbox_pop(b, &out);
    printf("shutdown_pop=%d/%s stopped=%d\n", (int)st, out.variant,
           bel_inbox_stopped(b));
    ev.variant = "Z";
    printf("after_shutdown_push=%d\n", (int)bel_inbox_push(b, ev));
    bel_inbox_free(b);
}

static void mode_blocking(void) {
    bel_sched *s = bel_rt_sched_new(&G);
    bel_inbox *b = bel_inbox_new(2);
    bel_loop_id orders = {"orders"};
    bel_loop_mark m;
    bel_loop_event out;
    bel_pop_status st;

    bel_rt_sched_with_loop(s, &orders, &m);
    bel_rt_sched_spawn(s, "producer", body_push, b, 1, 1);
    bel_rt_sched_restore_loop(s, &m);

    memset(&out, 0, sizeof out);
    st = bel_inbox_pop_blocking(s, b, &out, 9, 9);
    printf("status=%d variant=%s\n", (int)st, out.variant);
    bel_inbox_free(b);
    bel_rt_sched_free(s);
}

static void mode_wait_deadlock(void) {
    bel_sched *s = bel_rt_sched_new(&G);
    bel_inbox *b = bel_inbox_new(2);
    bel_loop_event out;

    bel_inbox_pop_blocking(s, b, &out, 21, 4);
    printf("WAIT RETURNED\n");
    bel_inbox_free(b);
    bel_rt_sched_free(s);
}

static void mode_fuel(void) {
    bel_sched *s = bel_rt_sched_new(&G);
    bel_fuel_mark m;
    int64_t used;

    G.steps = 40;
    G.fuel = 100;
    bel_rt_sched_fuel_begin(s, &m);
    printf("begin steps=%" PRId64 " fuel=%" PRId64 "\n", G.steps, G.fuel);
    bel_tick(&G, 1, 1);
    bel_tick(&G, 1, 1);
    bel_tick(&G, 1, 1);
    used = bel_rt_sched_fuel_end(s, &m);
    printf("end used=%" PRId64 " steps=%" PRId64 " fuel=%" PRId64 "\n",
           used, G.steps, G.fuel);

    /* A task body charges the same gym the ordinary emitted code charges. */
    G.steps = 0;
    G.fuel = 100;
    {
        bel_loop_id orders = {"orders"};
        bel_loop_mark lm;
        bel_rt_sched_with_loop(s, &orders, &lm);
        bel_rt_sched_spawn(s, "tick", body_tick, NULL, 1, 1);
        bel_rt_sched_restore_loop(s, &lm);
        bel_rt_sched_settle(s, &orders, 8, 1, 1);
    }
    printf("task steps=%" PRId64 "\n", G.steps);
    bel_rt_sched_free(s);
}

static void mode_status(void) {
    bel_sched *s = bel_rt_sched_new(&G);

    (void)bel_rt_sched_spawn(s, "ok", body_noop, NULL, 1, 1);
    (void)bel_rt_sched_spawn(s, "fail", body_fail, NULL, 1, 1);
    (void)bel_rt_sched_spawn(s, "park", body_park, NULL, 1, 1);
    while (bel_rt_sched_step(s) != 0) {
    }
    printf("status ok=%d fail=%d park=%d unknown=%d\n",
           bel_rt_sched_task_status(s, 1),
           bel_rt_sched_task_status(s, 2),
           bel_rt_sched_task_status(s, 3),
           bel_rt_sched_task_status(s, 99));
    bel_rt_sched_free(s);
}

int main(int argc, char **argv) {
    const char *mode;

    if (argc < 2) {
        fprintf(stderr, "harness: mode required\n");
        return 64;
    }
    bel_gym_init(&G, 1);
    mode = argv[1];
    if (strcmp(mode, "attribution") == 0) {
        mode_attribution();
    } else if (strcmp(mode, "children_order") == 0) {
        mode_children_order();
    } else if (strcmp(mode, "settle") == 0) {
        mode_settle();
    } else if (strcmp(mode, "deadlock") == 0) {
        mode_deadlock();
    } else if (strcmp(mode, "budget") == 0) {
        mode_budget();
    } else if (strcmp(mode, "inbox") == 0) {
        mode_inbox();
    } else if (strcmp(mode, "blocking") == 0) {
        mode_blocking();
    } else if (strcmp(mode, "wait_deadlock") == 0) {
        mode_wait_deadlock();
    } else if (strcmp(mode, "fuel") == 0) {
        mode_fuel();
    } else if (strcmp(mode, "status") == 0) {
        mode_status();
    } else {
        fprintf(stderr, "harness: unknown mode %s\n", mode);
        return 64;
    }
    return 0;
}
`

var (
	schedulerBuildOnce sync.Once
	schedulerBin       string
	schedulerBuildErr  error
)

// schedulerHarness compiles the C harness once through the production Build
// seam. Build now compiles scheduler.c as a fourth translation unit, so this is
// also the scheduler runtime compile gate.
func schedulerHarness(t *testing.T) string {
	t.Helper()
	requireCC(t)
	schedulerBuildOnce.Do(func() {
		dir, err := os.MkdirTemp("", "belay-scheduler-harness-*")
		if err != nil {
			schedulerBuildErr = err
			return
		}
		schedulerBin = filepath.Join(dir, "scheduler_harness")
		schedulerBuildErr = Build(schedulerHarnessC, schedulerBin)
	})
	if schedulerBuildErr != nil {
		t.Fatalf("build scheduler harness: %v", schedulerBuildErr)
	}
	return schedulerBin
}

// runSchedulerHarness runs one mode and returns stdout, stderr, and the exit
// code. A signal or spawn failure is a test failure.
func runSchedulerHarness(t *testing.T, args ...string) (stdout, stderr string, code int) {
	t.Helper()
	cmd := exec.Command(schedulerHarness(t), args...)
	var out, errb strings.Builder
	cmd.Stdout = &out
	cmd.Stderr = &errb
	err := cmd.Run()
	if err != nil {
		exitErr, ok := err.(*exec.ExitError)
		if !ok {
			t.Fatalf("run scheduler harness %v: %v", args, err)
		}
		code = exitErr.ExitCode()
	}
	return out.String(), errb.String(), code
}

// TestSchedulerSpawnAttribution pins the owner tag: a main spawn carries nil, a
// handler spawn carries the loop id, and a task spawned by a handler's child
// carries the same id (transitive). The tag is copied, so it does not leak back
// to the caller's scope.
func TestSchedulerSpawnAttribution(t *testing.T) {
	stdout, stderr, code := runSchedulerHarness(t, "attribution")
	if code != 0 {
		t.Fatalf("attribution exit = %d, stderr: %s", code, stderr)
	}
	want := strings.Join([]string{
		"owner 1=-",
		"owner 2=orders",
		"owner 3=orders",
		"owner 4=-",
		"owner 5=orders",
		"children=3",
	}, "\n") + "\n"
	if stdout != want {
		t.Fatalf("attribution output:\n%s\nwant:\n%s", stdout, want)
	}
}

// TestSchedulerChildrenOrder pins creation order and the settled predicate.
// children_of returns ids in spawn order regardless of run order, and
// children_settled is false until every child is terminal.
func TestSchedulerChildrenOrder(t *testing.T) {
	stdout, stderr, code := runSchedulerHarness(t, "children_order")
	if code != 0 {
		t.Fatalf("children_order exit = %d, stderr: %s", code, stderr)
	}
	want := strings.Join([]string{
		"count=3 ids=2,3,4",
		"settled_before=0",
		"settled_after=1",
	}, "\n") + "\n"
	if stdout != want {
		t.Fatalf("children_order output:\n%s\nwant:\n%s", stdout, want)
	}
}

// TestSchedulerSettleCompletesChild pins the happy path: settle pumps the ready
// queue until the loop's child is terminal, and the child's body actually ran.
func TestSchedulerSettleCompletesChild(t *testing.T) {
	stdout, stderr, code := runSchedulerHarness(t, "settle")
	if code != 0 {
		t.Fatalf("settle exit = %d, stderr: %s", code, stderr)
	}
	if stdout != "settle=0 ran=1 settled=1\n" {
		t.Fatalf("settle output = %q", stdout)
	}
}

// TestSchedulerSettleDeadlock pins the deterministic deadlock: a child that
// parks and a ready queue with nothing left is E_DEADLOCK, not a hang. The
// process exits 4 with the structured diagnostic.
func TestSchedulerSettleDeadlock(t *testing.T) {
	stdout, stderr, code := runSchedulerHarness(t, "deadlock")
	if code != 4 {
		t.Fatalf("deadlock exit = %d, want 4\nstdout: %s\nstderr: %s", code, stdout, stderr)
	}
	if !strings.Contains(stderr, `"code":"E_DEADLOCK"`) {
		t.Errorf("deadlock stderr missing E_DEADLOCK:\n%s", stderr)
	}
	if !strings.Contains(stderr, "children are not settled and no task can run") {
		t.Errorf("deadlock stderr missing the no-runnable-task message:\n%s", stderr)
	}
	if strings.Contains(stdout, "SETTLE RETURNED") {
		t.Error("settle returned from a deadlocked child closure")
	}
}

// TestSchedulerSettleBudget pins the bounded exit: a child chain that never
// settles exhausts the declared settle budget, and exhaustion is the same
// deterministic E_DEADLOCK naming the budget.
func TestSchedulerSettleBudget(t *testing.T) {
	stdout, stderr, code := runSchedulerHarness(t, "budget")
	if code != 4 {
		t.Fatalf("budget exit = %d, want 4\nstdout: %s\nstderr: %s", code, stdout, stderr)
	}
	if !strings.Contains(stderr, `"code":"E_DEADLOCK"`) {
		t.Errorf("budget stderr missing E_DEADLOCK:\n%s", stderr)
	}
	if !strings.Contains(stderr, "settle budget of 5 scheduled tasks") {
		t.Errorf("budget stderr missing the exhausted-budget count:\n%s", stderr)
	}
	if strings.Contains(stdout, "SETTLE RETURNED") {
		t.Error("settle returned after exhausting its budget")
	}
}

// TestSchedulerInbox pins the LoopInbox port: capacity, admitted/full/stopped,
// FIFO pop, close-beats-queued-work for pop, the drain serving admitted work
// through pop_ready, and the Shutdown marker stopping admission.
func TestSchedulerInbox(t *testing.T) {
	stdout, stderr, code := runSchedulerHarness(t, "inbox")
	if code != 0 {
		t.Fatalf("inbox exit = %d, stderr: %s", code, stderr)
	}
	want := strings.Join([]string{
		"cap=2",
		"push1=0",
		"push2=0",
		"push3=1",
		"len=2",
		"pop1=0/A",
		"pop2=0/B",
		"pop3=2",
		"push4=2",
		"pop5=1",
		"drain=0/X",
		"drain=0/Y",
		"drain=1",
		"shutdown_pop=0/Shutdown stopped=1",
		"after_shutdown_push=2",
	}, "\n") + "\n"
	if stdout != want {
		t.Fatalf("inbox output:\n%s\nwant:\n%s", stdout, want)
	}
}

// TestSchedulerInboxBlockingPop pins the blocking-or-polled pop. With a
// producer task ready, the blocking pop pumps the task and then takes the
// event; with no producer, it is E_DEADLOCK (not a spin and not a hang).
func TestSchedulerInboxBlockingPop(t *testing.T) {
	stdout, stderr, code := runSchedulerHarness(t, "blocking")
	if code != 0 {
		t.Fatalf("blocking exit = %d, stderr: %s", code, stderr)
	}
	if stdout != "status=0 variant=Placed\n" {
		t.Fatalf("blocking output = %q", stdout)
	}

	stdout, stderr, code = runSchedulerHarness(t, "wait_deadlock")
	if code != 4 {
		t.Fatalf("wait_deadlock exit = %d, want 4\nstdout: %s\nstderr: %s", code, stdout, stderr)
	}
	if !strings.Contains(stderr, `"code":"E_DEADLOCK"`) {
		t.Errorf("wait_deadlock stderr missing E_DEADLOCK:\n%s", stderr)
	}
	if !strings.Contains(stderr, "loop inbox is empty and no task can run") {
		t.Errorf("wait_deadlock stderr missing the empty-inbox message:\n%s", stderr)
	}
	if strings.Contains(stdout, "WAIT RETURNED") {
		t.Error("the blocking pop returned with no event")
	}
}

// TestSchedulerFuelDiscipline pins the per-handler fuel seam and task charge:
// fuel_begin zeroes the used steps while keeping the configured budget,
// fuel_end restores both and reports the handler's usage, and a task body's
// bel_tick calls charge the same gym.
func TestSchedulerFuelDiscipline(t *testing.T) {
	stdout, stderr, code := runSchedulerHarness(t, "fuel")
	if code != 0 {
		t.Fatalf("fuel exit = %d, stderr: %s", code, stderr)
	}
	want := strings.Join([]string{
		"begin steps=0 fuel=100",
		"end used=3 steps=40 fuel=100",
		"task steps=2",
	}, "\n") + "\n"
	if stdout != want {
		t.Fatalf("fuel output:\n%s\nwant:\n%s", stdout, want)
	}
}

// TestSchedulerTaskStatus pins the lifecycle: a DONE body is OK, a FAILED body
// is CRASHED, a PARKED body stays RUNNING, and an unknown id reports -1.
func TestSchedulerTaskStatus(t *testing.T) {
	stdout, stderr, code := runSchedulerHarness(t, "status")
	if code != 0 {
		t.Fatalf("status exit = %d, stderr: %s", code, stderr)
	}
	if stdout != "status ok=1 fail=2 park=0 unknown=-1\n" {
		t.Fatalf("status output = %q", stdout)
	}
}

// TestASanSchedulerSurface runs the new CS-1 surface under ASan+UBSan: the task
// table's realloc/growth, the ready queue's growth, the inbox ring's wrap and
// refusal paths, and the settle's traversal. Every mode must be
// sanitizer-clean. The two death modes are covered by the ordinary tests; they
// exit before any teardown, so they would add no allocator coverage here.
func TestASanSchedulerSurface(t *testing.T) {
	requireASan(t)
	bin := buildASanHarness(t, schedulerHarnessC, "asan_sched")

	for _, mode := range []string{
		"attribution", "children_order", "settle", "inbox", "blocking",
		"fuel", "status",
	} {
		mode := mode
		t.Run(mode, func(t *testing.T) {
			stdout, stderr, code := runASanHarness(t, bin, mode)
			assertASanClean(t, "sched/"+mode, stderr)
			if code != 0 {
				t.Fatalf("sched/%s exit = %d, want 0\nstdout:\n%s\nstderr:\n%s",
					mode, code, stdout, stderr)
			}
		})
	}
}
