package backend

// C3-4 Sub-slice A: the live loop host and the generic JSON binder, driven as a
// C harness through the production runtime units (the serve_harness pattern —
// the same header, runtime.c, foreign.c, scheduler.c, serve.c, session.c and the
// vendored TCB that Build compiles). Two modes:
//
//   - host:   a hand-built bel_runloop_spec (an init returning bel_int(NULL,0),
//             two arms folding Result.ok through bel_rt_loop_fold_result, and
//             the per-arm payload descriptors) exercised over the host's whole
//             life: feed two events and pump; feed past capacity so the feed
//             itself pumps to make room; shutdown and drain; then feed after
//             done. The pump's render must print the interpreter's exact
//             runloop:/event:/drained:/settled: lines, through the one shared
//             loop_render.
//
//   - binder: the generic JSON event binder over the same descriptors: a valid
//             run-door line binds a typed event, and malformed JSON, a missing
//             field, and a wrong type each return -1 with a human message in
//             bel_rt_json_bind_last_error (the non-fatal stream-reader contract).
//
// The ASan target recompiles this harness and re-runs both modes. It is opt-in
// (BELAY_ASAN=1), matching the established C-1/CS-1/C3-2 policy: the sanitizer
// audits the memory-honest compiled artifact, not the reasoning about it.

import (
	"strings"
	"testing"
)

// loopHostHarnessC builds a spec by hand: the emitter's static bel_runloop_spec
// is not available in a C TUV, and the host layer must work from any caller that
// fills the same struct. The arms tick nothing, so each event's fuel is 0 —
// exactly the scheduler harness's arm_add shape.
const loopHostHarnessC = `#include "belay_rt.h"

#include <inttypes.h>
#include <stdio.h>
#include <string.h>

static bel_gym G;

/* ---- the hand-built loop spec ---- */

static bel_val init_zero(bel_gym *g, int line, int col) {
    (void)g;
    (void)line;
    (void)col;
    return bel_int(NULL, 0);
}

/* Each arm folds state + payload into Result.ok, so bel_rt_loop_fold_result has
 * a real Result to split and the host's state proves the fold ran. */
static bel_val arm_add(bel_gym *g, bel_val state, bel_val *payloads, int np,
                       int line, int col) {
    (void)g;
    (void)line;
    (void)col;
    if (np < 1) {
        return bel_enum(NULL, "Result", "err", 0, bel_unit(NULL));
    }
    return bel_enum(NULL, "Result", "ok", 1,
                    bel_int(NULL, state.i + payloads[0].i));
}

static const bel_loop_payload_desc host_placed_payloads[] = {
    {BEL_PAYLOAD_INT, "p", NULL},
};
static const bel_loop_payload_desc host_paid_payloads[] = {
    {BEL_PAYLOAD_INT, "id", NULL},
};

static const bel_loop_dispatch_entry host_arms[] = {
    {"Placed", NULL, arm_add, host_placed_payloads, 1},
    {"Paid", NULL, arm_add, host_paid_payloads, 1},
};

/* name, init, arms, narms, capacity, drain, line, col. Capacity 2 is small on
 * purpose: the third feed must pump already-admitted work to make room. */
static const bel_runloop_spec host_spec = {
    "orders", init_zero, host_arms, 2, 2, 8, 2, 3,
};

static void mode_host(void) {
    bel_loop_host *h = bel_rt_loop_host_new(&G, &host_spec);
    bel_val p[1];
    int a, b, c, d, e, f;
    int done;

    printf("init state=%" PRId64 "\n", bel_rt_loop_host_state(h).i);

    /* Feed two events, then pump. The loop stays live (no Shutdown), so the
     * pump returns 0 and renders nothing; the state proves both folds ran. */
    p[0] = bel_int(NULL, 5);
    a = (int)bel_rt_loop_host_feed(h, "Placed", p, 1);
    p[0] = bel_int(NULL, 7);
    b = (int)bel_rt_loop_host_feed(h, "Paid", p, 1);
    printf("feed=%d,%d\n", a, b);
    done = bel_rt_loop_host_pump_live(h, stdout);
    printf("pump1 done=%d state=%" PRId64 "\n", done,
           bel_rt_loop_host_state(h).i);

    /* Fill the inbox to capacity, then feed once more. Feed never returns FULL:
     * it pumps the already-admitted events and retries, so the third push is
     * admitted after the first two dispatch. */
    p[0] = bel_int(NULL, 1);
    a = (int)bel_rt_loop_host_feed(h, "Placed", p, 1);
    p[0] = bel_int(NULL, 2);
    b = (int)bel_rt_loop_host_feed(h, "Paid", p, 1);
    p[0] = bel_int(NULL, 3);
    c = (int)bel_rt_loop_host_feed(h, "Placed", p, 1);
    printf("feed_full=%d,%d,%d state=%" PRId64 "\n", a, b, c,
           bel_rt_loop_host_state(h).i);

    done = bel_rt_loop_host_pump_live(h, stdout);
    printf("pump2 done=%d state=%" PRId64 "\n", done,
           bel_rt_loop_host_state(h).i);

    /* Queue one event, then shutdown. The process-stop seam closes admission
     * and leaves the admitted event for the bounded drain (pop_ready). */
    p[0] = bel_int(NULL, 4);
    d = (int)bel_rt_loop_host_feed(h, "Paid", p, 1);
    bel_rt_loop_host_shutdown(h);
    p[0] = bel_int(NULL, 9);
    e = (int)bel_rt_loop_host_feed(h, "Placed", p, 1);
    printf("feed_drain=%d feed_after_shutdown=%d\n", d, e);

    done = bel_rt_loop_host_pump_live(h, stdout);
    printf("pump3 done=%d state=%" PRId64 " done=%d\n", done,
           bel_rt_loop_host_state(h).i, bel_rt_loop_host_done(h));

    /* A feed after completion is refused: the loop has shut down. */
    p[0] = bel_int(NULL, 9);
    f = (int)bel_rt_loop_host_feed(h, "Placed", p, 1);
    printf("feed_post_done=%d\n", f);

    bel_rt_loop_host_free(h);
}

/* ---- the generic JSON binder ---- */

static const bel_loop_payload_desc bind_elem_string = {
    BEL_PAYLOAD_STRING, NULL, NULL,
};
static const bel_loop_payload_desc bind_descs[] = {
    {BEL_PAYLOAD_INT, "id", NULL},
    {BEL_PAYLOAD_STRING, "name", NULL},
    {BEL_PAYLOAD_LIST, "tags", &bind_elem_string},
};

static void bind_one(const char *label, const char *line) {
    bel_loop_trace_event ev;
    int rc = bel_rt_json_bind_loop_event(bind_descs, 3, line, &ev);

    if (rc == 0) {
        printf("%s rc=0 variant=%s np=%d id=%" PRId64 " name=%s tags=%d\n",
               label, ev.variant != NULL ? ev.variant : "", ev.np,
               ev.np > 0 ? ev.payloads[0].i : -1,
               ev.np > 1 && ev.payloads[1].s != NULL ? ev.payloads[1].s : "",
               ev.np > 2 ? ev.payloads[2].nitems : -1);
        bel_rt_json_bind_event_free(&ev);
    } else {
        const char *err = bel_rt_json_bind_last_error();
        printf("%s rc=%d err=%s\n", label, rc, err != NULL ? err : "(null)");
    }
}

static void mode_binder(void) {
    bind_one("valid",
             "{\"variant\":\"Placed\",\"fields\":"
             "{\"id\":7,\"name\":\"bob\",\"tags\":[\"x\",\"y\"]}}");
    /* Truncated JSON: the parser fails before any field binding. */
    bind_one("malformed", "{\"variant\": ");
    /* the "tags" field is absent, so the third descriptor cannot bind. */
    bind_one("missing",
             "{\"variant\":\"Placed\",\"fields\":"
             "{\"id\":7,\"name\":\"bob\"}}");
    /* "id" is a string, not an integer. */
    bind_one("wrongtype",
             "{\"variant\":\"Placed\",\"fields\":"
             "{\"id\":\"nope\",\"name\":\"bob\",\"tags\":[]}}");
}

int main(int argc, char **argv) {
    if (argc < 2) {
        fprintf(stderr, "mode required\n");
        return 2;
    }
    bel_gym_init(&G, 1);
    if (strcmp(argv[1], "host") == 0) {
        mode_host();
    } else if (strcmp(argv[1], "binder") == 0) {
        mode_binder();
    } else {
        fprintf(stderr, "unknown mode %s\n", argv[1]);
        return 2;
    }
    return 0;
}
`

// TestLoopHostHarness is the C3-4a gate over the live host and the binder. It
// builds the harness once through buildServeBinary (the shipped runtime units)
// and drives both modes, asserting the fold arithmetic and the render lines the
// interpreter prints.
func TestLoopHostHarness(t *testing.T) {
	bin := buildServeBinary(t, loopHostHarnessC, "loop_host", false)

	t.Run("host", func(t *testing.T) {
		stdout, stderr, code := runServeProcess(t, bin, nil, "host")
		if code != 0 {
			t.Fatalf("host exit = %d, want 0\nstdout:\n%s\nstderr:\n%s",
				code, stdout, stderr)
		}
		for _, want := range []string{
			// The lifecycle arithmetic: init 0, then 5+7=12; the full-feed
			// pump folds 1+2 into 15; the next pump folds 3 into 18; the
			// shutdown drain folds 4 into 22.
			"init state=0",
			"feed=0,0",
			"pump1 done=0 state=12",
			"feed_full=0,0,0 state=15",
			"pump2 done=0 state=18",
			"feed_drain=0 feed_after_shutdown=2",
			"pump3 done=1 state=22 done=1",
			"feed_post_done=2",
			// The one shared renderer: byte-for-byte the interpreter's lines.
			"runloop: orders",
			"event: Placed ok fuel 0 principal -",
			"event: Paid ok fuel 0 principal -",
			"drained: 1",
			"settled: 0",
		} {
			if !strings.Contains(stdout, want) {
				t.Errorf("host output missing %q:\n%s", want, stdout)
			}
		}
		// Six fold records: four live dispatches and two from the drain path
		// (Paid(1), Paid(2) folded while making room; Placed(3), then the
		// drained Paid(4)).
		if n := strings.Count(stdout, "event: "); n != 6 {
			t.Errorf("host rendered %d event lines, want 6:\n%s", n, stdout)
		}
	})

	t.Run("binder", func(t *testing.T) {
		stdout, stderr, code := runServeProcess(t, bin, nil, "binder")
		if code != 0 {
			t.Fatalf("binder exit = %d, want 0\nstdout:\n%s\nstderr:\n%s",
				code, stdout, stderr)
		}
		for _, want := range []string{
			"valid rc=0 variant=Placed np=3 id=7 name=bob tags=2",
			"malformed rc=-1 err=invalid JSON",
			"missing rc=-1 err=event `Placed` is missing field `tags`",
			"wrongtype rc=-1 err=event `Placed` field `id` is not a 64-bit integer",
		} {
			if !strings.Contains(stdout, want) {
				t.Errorf("binder output missing %q:\n%s", want, stdout)
			}
		}
	})
}

// TestASanLoopHost recompiles the same harness with ASan+UBSan and re-runs both
// modes. The host grows variant and record tables and copies payloads; the
// binder parses and allocates descriptor-shaped values. Both are new
// memory-touching paths, so both are in the sanitizer target.
func TestASanLoopHost(t *testing.T) {
	requireASan(t)
	bin := buildServeBinary(t, loopHostHarnessC, "loop_host_asan", true)

	for _, mode := range []string{"host", "binder"} {
		mode := mode
		t.Run(mode, func(t *testing.T) {
			stdout, stderr, code := runServeProcess(t, bin, asanRunEnv(), mode)
			assertASanClean(t, "loop_host/"+mode, stderr)
			if code != 0 {
				t.Fatalf("loop_host/%s exit = %d, want 0\nstdout:\n%s\nstderr:\n%s",
					mode, code, stdout, stderr)
			}
		})
	}
}
