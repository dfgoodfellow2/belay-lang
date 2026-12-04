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

/* ---- CS-2: the loop runner and the fold ---- */

static bel_val init_zero(bel_gym *g, int line, int col) {
    (void)g;
    (void)line;
    (void)col;
    return bel_int(NULL, 0);
}

static bel_val arm_add(bel_gym *g, bel_val state, bel_val *payloads, int np,
                       int line, int col) {
    (void)g;
    (void)line;
    (void)col;
    if (np < 1) {
        return bel_enum(NULL, "Result", "err", 0, bel_unit(NULL));
    }
    printf("handler: add state=%" PRId64 " payload=%" PRId64 "\n",
           state.i, payloads[0].i);
    return bel_enum(NULL, "Result", "ok", 1,
                    bel_int(NULL, state.i + payloads[0].i));
}

/* A role arm: the runtime prepends the minted principal, so payloads[0] is the
 * Principal and payloads[1] is the declared event payload. */
static bel_val arm_principal(bel_gym *g, bel_val state, bel_val *payloads,
                             int np, int line, int col) {
    (void)g;
    (void)line;
    (void)col;
    if (np < 2) {
        return bel_enum(NULL, "Result", "err", 0, bel_unit(NULL));
    }
    printf("handler: principal h=%" PRId64 " role=%s state=%" PRId64
           " payload=%" PRId64 "\n",
           payloads[0].i, payloads[0].s != NULL ? payloads[0].s : "",
           state.i, payloads[1].i);
    return bel_enum(NULL, "Result", "ok", 1,
                    bel_int(NULL, state.i + payloads[1].i));
}

/* The holding invariant: the arm only ever adds a non-negative payload, so the
 * folded state stays non-negative. */
static bel_val invariant_nonneg(bel_gym *g, bel_val state, int line, int col) {
    (void)g;
    (void)line;
    (void)col;
    return bel_bool(NULL, state.i >= 0);
}

/* The violating invariant: it rejects every state, so the runner must stop
 * after the first ok fold with E_RUNLOOP_INVARIANT. */
static bel_val invariant_never(bel_gym *g, bel_val state, int line, int col) {
    (void)g;
    (void)state;
    (void)line;
    (void)col;
    return bel_bool(NULL, 0);
}

static void fill_spec(bel_runloop_spec *spec, const bel_loop_dispatch_entry *arms,
                      int narms, int capacity, int drain) {
    memset(spec, 0, sizeof *spec);
    spec->name = "orders";
    spec->init = init_zero;
    spec->arms = arms;
    spec->narms = narms;
    spec->capacity = capacity;
    spec->drain = drain;
    spec->line = 2;
    spec->col = 3;
    spec->invariant = NULL;
}

static void mode_fold(void) {
    bel_val state = bel_int(NULL, 7);
    bel_val res;
    int ok;

    res = bel_enum(NULL, "Result", "ok", 1, bel_int(NULL, 42));
    ok = bel_rt_loop_fold_result(&G, res, &state, 1, 1);
    printf("fold ok=%d state=%" PRId64 "\n", ok, state.i);

    res = bel_enum(NULL, "Result", "err", 0, bel_unit(NULL));
    ok = bel_rt_loop_fold_result(&G, res, &state, 1, 1);
    printf("fold err=%d state=%" PRId64 "\n", ok, state.i);
}

static void mode_fold_other(void) {
    bel_val state = bel_int(NULL, 7);
    bel_val res = bel_enum(NULL, "Result", "weird", 0, bel_unit(NULL));

    bel_rt_loop_fold_result(&G, res, &state, 3, 4);
    printf("FOLD RETURNED\n");
}

static void mode_loop(void) {
    static const bel_loop_dispatch_entry arms[] = {
        {"Placed", NULL, arm_add},
        {"Paid", NULL, arm_add},
    };
    bel_loop_trace_event events[2];
    bel_val p1[1], p2[1];
    bel_runloop_spec spec;
    bel_loop_outcome out;

    p1[0] = bel_int(NULL, 5);
    p2[0] = bel_int(NULL, 7);
    events[0].variant = "Placed";
    events[0].payloads = p1;
    events[0].np = 1;
    events[1].variant = "Paid";
    events[1].payloads = p2;
    events[1].np = 1;

    fill_spec(&spec, arms, 2, 4, 2);
    out = bel_rt_loop_run(&G, &spec, events, 2, stdout);
    printf("outcome n=%d drained=%d settled=%d ok=%d,%d fuel=%" PRId64
           ",%" PRId64 "\n",
           out.nevents, out.drained, out.settled, out.events[0].ok,
           out.events[1].ok, out.events[0].fuel, out.events[1].fuel);
}

static void mode_loop_role(void) {
    static const bel_loop_dispatch_entry arms[] = {
        {"Placed", "Student", arm_principal},
    };
    bel_loop_trace_event events[1];
    bel_val p1[1];
    bel_runloop_spec spec;
    bel_loop_outcome out;

    p1[0] = bel_int(NULL, 3);
    events[0].variant = "Placed";
    events[0].payloads = p1;
    events[0].np = 1;

    fill_spec(&spec, arms, 1, 2, 1);
    out = bel_rt_loop_run(&G, &spec, events, 1, stdout);
    printf("outcome n=%d drained=%d settled=%d ok=%d fuel=%" PRId64
           " principals=%u\n",
           out.nevents, out.drained, out.settled, out.events[0].ok,
           out.events[0].fuel, G.nprincipals);
}

static void mode_loop_drain(void) {
    static const bel_loop_dispatch_entry arms[] = {
        {"A", NULL, arm_add},
        {"B", NULL, arm_add},
    };
    bel_loop_trace_event events[3];
    bel_val pa[1], pb[1];
    bel_runloop_spec spec;
    bel_loop_outcome out;

    pa[0] = bel_int(NULL, 1);
    pb[0] = bel_int(NULL, 2);
    events[0].variant = "A";
    events[0].payloads = pa;
    events[0].np = 1;
    events[1].variant = "Shutdown";
    events[1].payloads = NULL;
    events[1].np = 0;
    events[2].variant = "B";
    events[2].payloads = pb;
    events[2].np = 1;

    fill_spec(&spec, arms, 2, 4, 1);
    out = bel_rt_loop_run(&G, &spec, events, 3, stdout);
    printf("outcome n=%d drained=%d settled=%d ok=%d,%d\n", out.nevents,
           out.drained, out.settled, out.events[0].ok, out.events[1].ok);
}

static void mode_loop_drain_exceeded(void) {
    static const bel_loop_dispatch_entry arms[] = {
        {"A", NULL, arm_add},
        {"B", NULL, arm_add},
    };
    bel_loop_trace_event events[3];
    bel_val pa[1], pb[1];
    bel_runloop_spec spec;

    pa[0] = bel_int(NULL, 1);
    pb[0] = bel_int(NULL, 2);
    events[0].variant = "A";
    events[0].payloads = pa;
    events[0].np = 1;
    events[1].variant = "Shutdown";
    events[1].payloads = NULL;
    events[1].np = 0;
    events[2].variant = "B";
    events[2].payloads = pb;
    events[2].np = 1;

    fill_spec(&spec, arms, 2, 4, 0);
    (void)bel_rt_loop_run(&G, &spec, events, 3, stdout);
    printf("DRAIN RETURNED\n");
}

/* One handler effect and the after-effects printer: the header must not
 * appear before "handler: fire" (renderRunloopOutcome's ordering). */
static void mode_loop_order(void) {
    static const bel_loop_dispatch_entry arms[] = {
        {"Placed", NULL, arm_add},
    };
    bel_loop_trace_event events[1];
    bel_val p1[1];
    bel_runloop_spec spec;

    p1[0] = bel_int(NULL, 9);
    events[0].variant = "Placed";
    events[0].payloads = p1;
    events[0].np = 1;

    fill_spec(&spec, arms, 1, 1, 1);
    (void)bel_rt_loop_run(&G, &spec, events, 1, stdout);
}

/* The holding invariant runs after the ok fold and does not change the
 * outcome: the fold completes, the event is recorded ok, and the state renders.
 */
static void mode_loop_invariant(void) {
    static const bel_loop_dispatch_entry arms[] = {
        {"Placed", NULL, arm_add},
    };
    bel_loop_trace_event events[1];
    bel_val p1[1];
    bel_runloop_spec spec;
    bel_loop_outcome out;

    p1[0] = bel_int(NULL, 5);
    events[0].variant = "Placed";
    events[0].payloads = p1;
    events[0].np = 1;

    fill_spec(&spec, arms, 1, 1, 1);
    spec.invariant = invariant_nonneg;
    out = bel_rt_loop_run(&G, &spec, events, 1, stdout);
    printf("outcome n=%d drained=%d settled=%d ok=%d\n", out.nevents,
           out.drained, out.settled, out.events[0].ok);
}

/* A false verdict stops the run: the handler effect prints first, then the
 * structure. The event record is not printed because the run dies inside the
 * dispatch, before the buffered outcome renders. */
static void mode_loop_invariant_violated(void) {
    static const bel_loop_dispatch_entry arms[] = {
        {"Placed", NULL, arm_add},
    };
    bel_loop_trace_event events[1];
    bel_val p1[1];
    bel_runloop_spec spec;

    p1[0] = bel_int(NULL, 5);
    events[0].variant = "Placed";
    events[0].payloads = p1;
    events[0].np = 1;

    fill_spec(&spec, arms, 1, 1, 1);
    spec.invariant = invariant_never;
    (void)bel_rt_loop_run(&G, &spec, events, 1, stdout);
    printf("INVARIANT RETURNED\n");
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
    } else if (strcmp(mode, "fold") == 0) {
        mode_fold();
    } else if (strcmp(mode, "fold_other") == 0) {
        mode_fold_other();
    } else if (strcmp(mode, "loop") == 0) {
        mode_loop();
    } else if (strcmp(mode, "loop_role") == 0) {
        mode_loop_role();
    } else if (strcmp(mode, "loop_drain") == 0) {
        mode_loop_drain();
    } else if (strcmp(mode, "loop_drain_exceeded") == 0) {
        mode_loop_drain_exceeded();
    } else if (strcmp(mode, "loop_order") == 0) {
        mode_loop_order();
    } else if (strcmp(mode, "loop_invariant") == 0) {
        mode_loop_invariant();
    } else if (strcmp(mode, "loop_invariant_violated") == 0) {
        mode_loop_invariant_violated();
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

// TestLoopFoldResult pins splitResult: Result.ok copies its payload into the
// folded state; Result.err leaves the state untouched and continues.
func TestLoopFoldResult(t *testing.T) {
	stdout, stderr, code := runSchedulerHarness(t, "fold")
	if code != 0 {
		t.Fatalf("fold exit = %d, stderr: %s", code, stderr)
	}
	want := "fold ok=1 state=42\nfold err=0 state=42\n"
	if stdout != want {
		t.Fatalf("fold output:\n%s\nwant:\n%s", stdout, want)
	}
}

// TestLoopFoldResultOther pins the internal seam: a value that is not
// Result<state, E> is E_RUNTIME, never a silent fold.
func TestLoopFoldResultOther(t *testing.T) {
	stdout, stderr, code := runSchedulerHarness(t, "fold_other")
	if code != 4 {
		t.Fatalf("fold_other exit = %d, want 4\nstdout: %s\nstderr: %s",
			code, stdout, stderr)
	}
	if !strings.Contains(stderr, `"code":"E_RUNTIME"`) {
		t.Errorf("fold_other stderr missing E_RUNTIME:\n%s", stderr)
	}
	if !strings.Contains(stderr, "Result carried case `weird`") {
		t.Errorf("fold_other stderr missing the carried-case message:\n%s", stderr)
	}
	if strings.Contains(stdout, "FOLD RETURNED") {
		t.Error("fold_result returned for a non-Result case")
	}
}

// TestLoopRunTwoEvents pins the runloop fold: init once, two events through
// their arms, ok folds state forward (0+5=5, 5+7=12), err would freeze it. The
// runner charges no call-entry tick — the emitted handler fn's own bel_enter is
// that tick — and these hand-written arms call bel_enter nowhere, so they
// report 0 fuel. That is the arms' actual behavior, pinned honestly (CS-2-ii
// removed the double charge at the source). The outcome prints after the
// handler effects.
func TestLoopRunTwoEvents(t *testing.T) {
	stdout, stderr, code := runSchedulerHarness(t, "loop")
	if code != 0 {
		t.Fatalf("loop exit = %d, stderr: %s", code, stderr)
	}
	want := strings.Join([]string{
		"handler: add state=0 payload=5",
		"handler: add state=5 payload=7",
		"runloop: orders",
		"event: Placed ok fuel 0 principal -",
		"event: Paid ok fuel 0 principal -",
		"drained: 0",
		"settled: 0",
		"state: 12",
		"outcome n=2 drained=0 settled=0 ok=1,1 fuel=0,0",
	}, "\n") + "\n"
	if stdout != want {
		t.Fatalf("loop output:\n%s\nwant:\n%s", stdout, want)
	}
}

// TestLoopPerEventMint pins the pure per-event mint: the runtime appends one
// invisible identity row and prepends it as payloads[0]; the receipt is NOT
// printed (interp.principalForRole is a pure builder), and the outcome records
// the role. The handler sees h=1 and Student; the table grew by one. The arm
// calls bel_enter nowhere, so its fuel is 0 (the runner charges none).
func TestLoopPerEventMint(t *testing.T) {
	stdout, stderr, code := runSchedulerHarness(t, "loop_role")
	if code != 0 {
		t.Fatalf("loop_role exit = %d, stderr: %s", code, stderr)
	}
	want := strings.Join([]string{
		"handler: principal h=1 role=Student state=0 payload=3",
		"runloop: orders",
		"event: Placed ok fuel 0 principal Student",
		"drained: 0",
		"settled: 0",
		"state: 3",
		"outcome n=1 drained=0 settled=0 ok=1 fuel=0 principals=1",
	}, "\n") + "\n"
	if stdout != want {
		t.Fatalf("loop_role output:\n%s\nwant:\n%s", stdout, want)
	}
	if strings.Contains(stdout, "mint:") {
		t.Errorf("the per-event mint printed a receipt; it must be invisible:\n%s", stdout)
	}
}

// TestLoopBoundedDrain pins the drain: an event queued behind Shutdown is
// still handled FIFO (state continues 1+2=3) and counted once. The hand-written
// arms tick nothing, so each record's fuel is 0.
func TestLoopBoundedDrain(t *testing.T) {
	stdout, stderr, code := runSchedulerHarness(t, "loop_drain")
	if code != 0 {
		t.Fatalf("loop_drain exit = %d, stderr: %s", code, stderr)
	}
	want := strings.Join([]string{
		"handler: add state=0 payload=1",
		"handler: add state=1 payload=2",
		"runloop: orders",
		"event: A ok fuel 0 principal -",
		"event: B ok fuel 0 principal -",
		"drained: 1",
		"settled: 0",
		"state: 3",
		"outcome n=2 drained=1 settled=0 ok=1,1",
	}, "\n") + "\n"
	if stdout != want {
		t.Fatalf("loop_drain output:\n%s\nwant:\n%s", stdout, want)
	}
}

// TestLoopDrainExceeded pins the fail-closed drain ceiling: with at_most(0), a
// single event queued behind Shutdown is E_DRAIN_EXCEEDED naming the loop,
// never a silent drop.
func TestLoopDrainExceeded(t *testing.T) {
	stdout, stderr, code := runSchedulerHarness(t, "loop_drain_exceeded")
	if code != 4 {
		t.Fatalf("loop_drain_exceeded exit = %d, want 4\nstdout: %s\nstderr: %s",
			code, stdout, stderr)
	}
	if !strings.Contains(stderr, `"code":"E_DRAIN_EXCEEDED"`) {
		t.Errorf("stderr missing E_DRAIN_EXCEEDED:\n%s", stderr)
	}
	if !strings.Contains(stderr, "runloop `orders`: the bounded drain exceeded `at_most(0)` (0 drained)") {
		t.Errorf("stderr missing the drain message naming the loop:\n%s", stderr)
	}
	if strings.Contains(stdout, "DRAIN RETURNED") {
		t.Error("the runner returned past an exceeded drain")
	}
}

// TestLoopOutcomeOrdering pins the byte-parity hinge: handler effects print
// BEFORE the buffered runloop header/records (renderRunloopOutcome ordering).
// The arm ticks nothing, so its fuel is 0.
func TestLoopOutcomeOrdering(t *testing.T) {
	stdout, stderr, code := runSchedulerHarness(t, "loop_order")
	if code != 0 {
		t.Fatalf("loop_order exit = %d, stderr: %s", code, stderr)
	}
	want := strings.Join([]string{
		"handler: add state=0 payload=9",
		"runloop: orders",
		"event: Placed ok fuel 0 principal -",
		"drained: 0",
		"settled: 0",
		"state: 9",
	}, "\n") + "\n"
	if stdout != want {
		t.Fatalf("loop_order output:\n%s\nwant:\n%s", stdout, want)
	}
}

// TestLoopInvariantHolds pins the holding belt: the invariant runs after the ok
// fold, returns true, and the fold proceeds exactly as without one.
func TestLoopInvariantHolds(t *testing.T) {
	stdout, stderr, code := runSchedulerHarness(t, "loop_invariant")
	if code != 0 {
		t.Fatalf("loop_invariant exit = %d, stderr: %s", code, stderr)
	}
	want := strings.Join([]string{
		"handler: add state=0 payload=5",
		"runloop: orders",
		"event: Placed ok fuel 0 principal -",
		"drained: 0",
		"settled: 0",
		"state: 5",
		"outcome n=1 drained=0 settled=0 ok=1",
	}, "\n") + "\n"
	if stdout != want {
		t.Fatalf("loop_invariant output:\n%s\nwant:\n%s", stdout, want)
	}
}

// TestLoopInvariantViolated pins the fail-closed belt: a false verdict after the
// ok fold stops the run with E_RUNLOOP_INVARIANT, naming the loop, the arm, and
// the event. The buffered outcome never renders and the run does not continue.
func TestLoopInvariantViolated(t *testing.T) {
	stdout, stderr, code := runSchedulerHarness(t, "loop_invariant_violated")
	if code != 4 {
		t.Fatalf("loop_invariant_violated exit = %d, want 4\nstdout: %s\nstderr: %s",
			code, stdout, stderr)
	}
	if !strings.Contains(stderr, `"code":"E_RUNLOOP_INVARIANT"`) {
		t.Errorf("stderr missing E_RUNLOOP_INVARIANT:\n%s", stderr)
	}
	if !strings.Contains(stderr, "runloop `orders` invariant violated after arm `Placed` handled event `Placed`") {
		t.Errorf("stderr missing the invariant message:\n%s", stderr)
	}
	if strings.Contains(stdout, "INVARIANT RETURNED") {
		t.Error("the runner returned past a violated invariant")
	}
	if strings.Contains(stdout, "state:") {
		t.Error("the buffered outcome rendered after the invariant stop")
	}
}

// TestASanSchedulerSurface runs the new CS-1 surface under ASan+UBSan: the task
// table's realloc/growth, the ready queue's growth, the inbox ring's wrap and
// refusal paths, the settle's traversal, and the invariant wrapper's call. Every
// mode must be sanitizer-clean. The invariant-violated mode exits 4 by design
// (the fail-closed stop), so it is the one mode that expects a non-zero code.
func TestASanSchedulerSurface(t *testing.T) {
	requireASan(t)
	bin := buildASanHarness(t, schedulerHarnessC, "asan_sched")

	for _, mode := range []string{
		"attribution", "children_order", "settle", "inbox", "blocking",
		"fuel", "status", "fold", "loop", "loop_role", "loop_drain",
		"loop_order", "loop_invariant", "loop_invariant_violated",
	} {
		mode := mode
		t.Run(mode, func(t *testing.T) {
			stdout, stderr, code := runASanHarness(t, bin, mode)
			assertASanClean(t, "sched/"+mode, stderr)
			want := 0
			if mode == "loop_invariant_violated" {
				want = 4
			}
			if code != want {
				t.Fatalf("sched/%s exit = %d, want %d\nstdout:\n%s\nstderr:\n%s",
					mode, code, want, stdout, stderr)
			}
		})
	}
}
