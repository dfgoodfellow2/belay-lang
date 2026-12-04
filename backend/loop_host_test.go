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
	"os"
	"path/filepath"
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
    "orders", init_zero, host_arms, 2, 2, 8, 2, 3, NULL,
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
			// The final fold state, rendered by the one shared loop_render
			// after the settlement counts (the drain folded Paid(4) into 22).
			"state: 22",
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

// serveTickHarnessC is the C3-4b wiring harness: the live loop host, the
// generic JSON binder, and the serialized listener in one process. The tick
// hook reads a --loop-events-style JSONL stream one line at a time, binds each
// event, feeds the host, and pumps it; a Shutdown marker ends the loop. The
// listener answers requests throughout and keeps answering after the loop is
// done, until the dispatch calls bel_rt_serve_stop.
//
// The client sends five requests sequentially and the hook reads one line per
// already-served request (gated on `served > lines_read`). That makes the
// interleaving deterministic even if a poll times out: the stream can never be
// consumed ahead of the requests, so request N always observes exactly the
// folds produced by the first N-1 lines. The expected map is therefore:
//
//	req1 state 0        (no line read yet)
//	req2 state 5        (Placed p=5)
//	req3 state 12       (Paid p=7)
//	req4 state 12 done 1    (Shutdown consumed, loop drained)
//	req5 state 12 done 1    (listener still answering after Shutdown; stop)
const serveTickHarnessC = `#include "belay_rt.h"

#include <arpa/inet.h>
#include <errno.h>
#include <inttypes.h>
#include <netinet/in.h>
#include <signal.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/socket.h>
#include <sys/types.h>
#include <sys/wait.h>
#include <unistd.h>

static bel_gym G;

/* ---- the hand-built loop spec ---- */

static bel_val tick_init_zero(bel_gym *g, int line, int col) {
    (void)g;
    (void)line;
    (void)col;
    return bel_int(NULL, 0);
}

static bel_val tick_arm_add(bel_gym *g, bel_val state, bel_val *payloads, int np,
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

static const bel_loop_payload_desc tick_payloads[] = {
    {BEL_PAYLOAD_INT, "p", NULL},
};

static const bel_loop_dispatch_entry tick_arms[] = {
    {"Placed", NULL, tick_arm_add, tick_payloads, 1},
    {"Paid", NULL, tick_arm_add, tick_payloads, 1},
};

static const bel_runloop_spec tick_spec = {
    "tickloop", tick_init_zero, tick_arms, 2, 2, 8, 4, 5, NULL,
};

typedef struct tick_ctx {
    bel_serve_server *srv;
    bel_loop_host *host;
    FILE *stream;
    char line[1024];
    int served;
    int ticks;
    int lines_read;
    int feeds;
    int pumps;
    int done;
} tick_ctx;

/* The stream advances the loop: one line per already-served request, read at
 * the top of the poll iteration, before the listener is polled. Returning
 * nonzero latches "the loop is done"; the runtime then stops calling the hook
 * but leaves the listener running. */
static int tick_hook(void *vctx) {
    tick_ctx *c = (tick_ctx *)vctx;
    char *nl;

    c->ticks++;
    if (c->done) {
        return 1;
    }
    /* Deterministic ordering: never consume the stream ahead of the listener.
     * A poll timeout leaves served unchanged, so the next iteration reads the
     * same would-be line once a request has actually been answered. */
    if (c->served <= c->lines_read) {
        return 0;
    }
    if (fgets(c->line, sizeof c->line, c->stream) == NULL) {
        return 0;
    }
    nl = strchr(c->line, '\n');
    if (nl != NULL) {
        *nl = '\0';
    }
    c->lines_read++;
    if (strstr(c->line, "\"Shutdown\"") != NULL) {
        c->feeds++;
        (void)bel_rt_loop_host_feed(c->host, "Shutdown", NULL, 0);
    } else {
        bel_loop_trace_event ev;
        if (bel_rt_json_bind_loop_event(tick_payloads, 1, c->line, &ev) == 0) {
            c->feeds++;
            (void)bel_rt_loop_host_feed(c->host, ev.variant, ev.payloads, ev.np);
            bel_rt_json_bind_event_free(&ev);
        } else {
            printf("binderr=%s\n", bel_rt_json_bind_last_error());
        }
    }
    c->pumps++;
    if (bel_rt_loop_host_pump_live(c->host, stdout)) {
        c->done = 1;
        return 1;
    }
    return 0;
}

static int tick_dispatch(void *vctx, const bel_http_request *req,
                         bel_http_response *resp) {
    tick_ctx *c = (tick_ctx *)vctx;
    (void)req;
    c->served++;
    printf("served=%d state=%" PRId64 " done=%d\n", c->served,
           bel_rt_loop_host_state(c->host).i, bel_rt_loop_host_done(c->host));
    fflush(stdout);
    resp->status = 200;
    resp->body = "ok";
    resp->body_len = 2;
    /* The listener lives until an explicit stop. The loop's Shutdown does not
     * end the server (requests 4 and 5 are both answered after it). */
    if (c->served >= 5) {
        bel_rt_serve_stop(c->srv);
    }
    return 0;
}

static int tick_client_send_all(int fd, const char *p, size_t n) {
    size_t off = 0;
    while (off < n) {
        ssize_t w = send(fd, p + off, n - off, 0);
        if (w < 0) {
            if (errno == EINTR) {
                continue;
            }
            return -1;
        }
        if (w == 0) {
            return -1;
        }
        off += (size_t)w;
    }
    return 0;
}

static void tick_client(int port) {
    int i;
    for (i = 0; i < 5; i++) {
        struct sockaddr_in a;
        int fd = socket(AF_INET, SOCK_STREAM, 0);
        char req[128];
        char buf[4096];
        size_t used = 0;
        ssize_t n;
        int len = snprintf(req, sizeof req,
                           "GET /r%d HTTP/1.1\r\nHost: x\r\n"
                           "Connection: close\r\n\r\n",
                           i);
        memset(&a, 0, sizeof a);
        a.sin_family = AF_INET;
        a.sin_port = htons((unsigned short)port);
        a.sin_addr.s_addr = htonl(INADDR_LOOPBACK);
        if (fd < 0 || connect(fd, (struct sockaddr *)&a, sizeof a) != 0) {
            perror("connect");
            _exit(2);
        }
        if (tick_client_send_all(fd, req, (size_t)len) != 0) {
            perror("send");
            _exit(2);
        }
        while ((n = recv(fd, buf + used, sizeof buf - 1 - used, 0)) > 0) {
            used += (size_t)n;
        }
        buf[used] = '\0';
        if (strstr(buf, " 200 ") == NULL) {
            printf("client_bad=%d\n", i);
        }
        close(fd);
    }
    fflush(stdout);
    _exit(0);
}

static void mode_tick(const char *path) {
    tick_ctx ctx;
    bel_serve_server *srv;
    FILE *stream;
    pid_t pid;
    int port;
    int rc;
    int status = 0;

    memset(&ctx, 0, sizeof ctx);
    stream = fopen(path, "r");
    if (stream == NULL) {
        printf("stream_open=0\n");
        return;
    }
    ctx.host = bel_rt_loop_host_new(&G, &tick_spec);
    ctx.stream = stream;
    srv = bel_rt_serve_open("127.0.0.1", 0, tick_dispatch, &ctx);
    if (srv == NULL) {
        printf("open=0 errno=%d\n", errno);
        return;
    }
    ctx.srv = srv;
    bel_rt_serve_set_tick(srv, tick_hook, &ctx);
    port = bel_rt_serve_port(srv);
    printf("port=%d\n", port);
    fflush(stdout);

    pid = fork();
    if (pid < 0) {
        perror("fork");
        exit(2);
    }
    if (pid == 0) {
        tick_client(port);
    }

    rc = bel_rt_serve_run(srv);
    (void)waitpid(pid, &status, 0);
    printf("run=%d child=%d\n", rc,
           WIFEXITED(status) ? WEXITSTATUS(status) : -1);
    printf("summary ticks=%d lines=%d feeds=%d pumps=%d done=%d served=%d\n",
           ctx.ticks, ctx.lines_read, ctx.feeds, ctx.pumps, ctx.done,
           ctx.served);
    bel_rt_serve_free(srv);
    bel_rt_loop_host_free(ctx.host);
    fclose(stream);
}

int main(int argc, char **argv) {
    if (argc < 3) {
        fprintf(stderr, "usage: %s tick <stream-path>\n",
                argc > 0 ? argv[0] : "harness");
        return 2;
    }
    bel_gym_init(&G, 1);
    if (strcmp(argv[1], "tick") == 0) {
        mode_tick(argv[2]);
    } else {
        fprintf(stderr, "unknown mode %s\n", argv[1]);
        return 2;
    }
    return 0;
}
`

// serveTickStream is the JSONL stream the harness consumes: two folds and the
// reserved Shutdown marker, exactly the run door's line shape.
const serveTickStream = `{"variant":"Placed","fields":{"p":5}}
{"variant":"Paid","fields":{"p":7}}
{"variant":"Shutdown"}
`

// TestServeTickHarness is the C3-4b gate: the serve tick hook advances the loop
// host from a stream while the listener answers, and the listener survives the
// stream's Shutdown until an explicit stop.
func TestServeTickHarness(t *testing.T) {
	bin := buildServeBinary(t, serveTickHarnessC, "serve_tick", false)
	stream := filepath.Join(t.TempDir(), "events.jsonl")
	if err := os.WriteFile(stream, []byte(serveTickStream), 0o644); err != nil {
		t.Fatalf("write stream: %v", err)
	}

	stdout, stderr, code := runServeProcess(t, bin, nil, "tick", stream)
	if code != 0 {
		t.Fatalf("tick exit = %d\nstdout:\n%s\nstderr:\n%s", code, stdout, stderr)
	}
	for _, want := range []string{
		// The interleaving: each request sees the folds of the lines read
		// before it. req1 precedes the first event; req2 sees Placed(5);
		// req3 sees Placed+Paid(12); req4 and req5 are both answered AFTER
		// the Shutdown marker drained the loop.
		"served=1 state=0 done=0",
		"served=2 state=5 done=0",
		"served=3 state=12 done=0",
		"served=4 state=12 done=1",
		"served=5 state=12 done=1",
		// The one shared renderer fired at Shutdown, from the stream's events.
		"runloop: tickloop",
		"event: Placed ok fuel 0 principal -",
		"event: Paid ok fuel 0 principal -",
		"drained: 0",
		"settled: 0",
		// The final fold state: Placed(5) then Paid(7) = 12, rendered by the
		// one shared loop_render after the settlement counts.
		"state: 12",
		// The hook read exactly the three stream lines, fed three, pumped
		// three, and was not called after it reported done (four tick calls:
		// the no-op first one and one per line).
		"run=0 child=0",
		"summary ticks=4 lines=3 feeds=3 pumps=3 done=1 served=5",
	} {
		if !strings.Contains(stdout, want) {
			t.Errorf("tick output missing %q:\n%s", want, stdout)
		}
	}
}

// TestASanServeTick recompiles the wiring harness with ASan+UBSan and re-runs
// it. The tick path reads a file, binds malloc'd events, feeds the host (which
// copies payloads and owns variants), and drives a real socket, so it is in the
// sanitizer target with the rest of the C3 memory-touching paths.
func TestASanServeTick(t *testing.T) {
	requireASan(t)
	bin := buildServeBinary(t, serveTickHarnessC, "serve_tick_asan", true)
	stream := filepath.Join(t.TempDir(), "events.jsonl")
	if err := os.WriteFile(stream, []byte(serveTickStream), 0o644); err != nil {
		t.Fatalf("write stream: %v", err)
	}

	stdout, stderr, code := runServeProcess(t, bin, asanRunEnv(), "tick", stream)
	assertASanClean(t, "serve_tick", stderr)
	if code != 0 {
		t.Fatalf("serve_tick exit = %d\nstdout:\n%s\nstderr:\n%s",
			code, stdout, stderr)
	}
}
