package backend

// C3-2: the serve perimeter harness. These tests drive the new C unit through a
// small C program compiled exactly as Build compiles the runtime (the same
// header, runtime.c, foreign.c, scheduler.c, serve.c, and the vendored TCB),
// then exercise it in modes selected by argv[1]:
//
//   - parse:   a real Content-Length request parsed into method/path/headers/body,
//              plus the bounded failure classes (incomplete headers, incomplete
//              body, malformed start line, Content-Length + Transfer-Encoding,
//              and an over-cap declared body);
//   - respond: the serve.go writeRouteResult discipline — 200 text vs JSON,
//              body-type JSON, 204's no-body/no-Content-Type rule, 201's
//              Location validation (including the 500-on-invalid refusal), the
//              D-RESP error JSON, and nosniff on every response;
//   - replay:  a two-request recorded trace through parse → dispatch → respond,
//              framed deterministically; the test runs it twice and requires
//              byte-identical frames (the differential net's serve extension);
//   - socket:  a real loopback socket, a real client (fork), a real request, and
//              a real response, with the accept loop stopping gracefully after
//              one connection;
//   - signal:  the same listener stopped by SIGINT, proving the process-wide
//              stop flag is a graceful exit rather than a kill.
//
// WHY this is one binary with modes instead of several: C compilation is the
// expensive part of the C targets (the C3-1 note's per-build cost). One build
// drives every mode; ASan is the second (opt-in) build and audits the same C.

import (
	"bufio"
	"bytes"
	"encoding/binary"
	stdErrors "errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// serveHarnessC is the C3-2 test driver. It uses only the public header and the
// vendored parser, so it proves the shipped surface rather than a private one.
const serveHarnessC = `#include "belay_rt.h"

#include <arpa/inet.h>
#include <errno.h>
#include <netinet/in.h>
#include <signal.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/socket.h>
#include <sys/types.h>
#include <sys/wait.h>
#include <unistd.h>

static void show_parse(const char *label, const char *raw, size_t len) {
    bel_http_header hs[BEL_HTTP_MAX_HEADERS];
    bel_http_request req;
    size_t consumed = 0;
    int r = bel_rt_http_parse(raw, len, &req, hs, BEL_HTTP_MAX_HEADERS, &consumed);
    const bel_http_header *ct;
    const bel_http_header *cl;
    printf("%s result=%d consumed=%zu\n", label, r, consumed);
    if (r <= 0) {
        return;
    }
    printf("%s method=%.*s path=%.*s minor=%d headers=%zu body=%.*s\n",
           label, (int)req.method_len, req.method, (int)req.path_len, req.path,
           req.minor_version, req.nheaders, (int)req.body_len,
           req.body != NULL ? req.body : "");
    ct = bel_rt_http_header(&req, "CONTENT-TYPE");
    printf("%s ct=%s\n", label, ct != NULL ? "found" : "missing");
    if (ct != NULL) {
        printf("%s ctval=%.*s\n", label, (int)ct->value_len, ct->value);
    }
    cl = bel_rt_http_header(&req, "content-length");
    if (cl != NULL) {
        printf("%s clval=%.*s\n", label, (int)cl->value_len, cl->value);
    }
}

static void mode_parse(void) {
    static const char main_req[] =
        "POST /items?x=1 HTTP/1.1\r\n"
        "Host: example\r\n"
        "Content-Type: application/json\r\n"
        "Content-Length: 7\r\n"
        "\r\n"
        "{\"a\":1}";
    static const char incomplete[] =
        "GET /x HTTP/1.1\r\nHost: y\r\n";
    static const char incomplete_body[] =
        "POST /x HTTP/1.1\r\nContent-Length: 10\r\n\r\nabc";
    static const char malformed[] = "NOPE\r\n\r\n";
    static const char smuggling[] =
        "POST /x HTTP/1.1\r\nContent-Length: 3\r\nTransfer-Encoding: chunked\r\n\r\nabc";
    static const char too_large[] =
        "POST /x HTTP/1.1\r\nContent-Length: 1048577\r\n\r\n";

    show_parse("main", main_req, sizeof main_req - 1);
    show_parse("incomplete", incomplete, sizeof incomplete - 1);
    show_parse("incompletebody", incomplete_body, sizeof incomplete_body - 1);
    show_parse("malformed", malformed, sizeof malformed - 1);
    show_parse("smuggling", smuggling, sizeof smuggling - 1);
    show_parse("toolarge", too_large, sizeof too_large - 1);
}

static void print_wire(const char *label, const bel_http_response *resp) {
    size_t len = 0;
    char *wire = bel_rt_serve_format_response(resp, &len);
    if (wire == NULL) {
        printf("===%s=== alloc-failed\n", label);
        return;
    }
    printf("===%s===\n", label);
    fwrite(wire, 1, len, stdout);
    printf("===end-%s===\n", label);
    free(wire);
}

static void mode_respond(void) {
    bel_http_response r;

    memset(&r, 0, sizeof r);
    r.status = 200;
    r.body = "hello";
    r.body_len = 5;
    print_wire("text", &r);

    memset(&r, 0, sizeof r);
    r.status = 200;
    r.json = 1;
    r.body = "{\"ok\":true}";
    r.body_len = 11;
    print_wire("json", &r);

    memset(&r, 0, sizeof r);
    r.status = 200;
    r.body_type_json = 1;
    r.body = "42";
    r.body_len = 2;
    print_wire("bodytype", &r);

    memset(&r, 0, sizeof r);
    r.status = 204;
    print_wire("nocontent", &r);

    memset(&r, 0, sizeof r);
    r.status = 201;
    r.location = "/items/9";
    r.body = "{\"id\":9}";
    r.body_len = 8;
    print_wire("created", &r);

    memset(&r, 0, sizeof r);
    r.status = 201;
    r.location = "//evil";
    r.body = "{\"id\":9}";
    r.body_len = 8;
    print_wire("badloc", &r);

    memset(&r, 0, sizeof r);
    r.status = 404;
    r.error = "LookupError.missing";
    print_wire("notfound", &r);

    memset(&r, 0, sizeof r);
    r.status = 400;
    r.error = "BadRequest";
    print_wire("badrequest", &r);

    /* C-parity increment 3b: a 200 body_type_html response is text/html and
     * carries the validated HX-* channel in sorted ASCII order (after
     * Content-Type, before where a Location would sit). */
    memset(&r, 0, sizeof r);
    r.status = 200;
    r.body_type_html = 1;
    r.body = "<p>ok</p>";
    r.body_len = 9;
    r.hx[0] = "t";  /* HX-Trigger */
    r.hx[3] = "/r"; /* HX-Retarget */
    print_wire("hxwire", &r);

    /* Defense in depth at the render seam (writeRouteResult's twin): a bad
     * channel value is a server bug, refused loud as the coarse 500. */
    memset(&r, 0, sizeof r);
    r.status = 200;
    r.body_type_html = 1;
    r.body = "<p>ok</p>";
    r.body_len = 9;
    r.hx[1] = "bad\x01val";
    print_wire("hxbadwire", &r);
}

typedef struct replay_ctx {
    int calls;
    char body[256];
} replay_ctx;

static int replay_dispatch(void *vctx, const bel_http_request *req,
                           bel_http_response *resp) {
    replay_ctx *c = (replay_ctx *)vctx;
    c->calls++;
    snprintf(c->body, sizeof c->body, "%.*s %.*s|%.*s",
             (int)req->method_len, req->method,
             (int)req->path_len, req->path,
             (int)req->body_len, req->body != NULL ? req->body : "");
    resp->status = 200;
    resp->body = c->body;
    resp->body_len = strlen(c->body);
    return 0;
}

static void mode_replay(const char *path) {
    static const char req0[] = "GET /a HTTP/1.1\r\nHost: x\r\n\r\n";
    static const char req1[] =
        "POST /b HTTP/1.1\r\nHost: x\r\nContent-Length: 3\r\n\r\nabc";
    bel_serve_replay_request trace[2];
    replay_ctx ctx;
    FILE *out;
    int rc;

    memset(&ctx, 0, sizeof ctx);
    trace[0].data = req0;
    trace[0].len = sizeof req0 - 1;
    trace[1].data = req1;
    trace[1].len = sizeof req1 - 1;

    out = fopen(path, "wb");
    if (out == NULL) {
        perror("fopen");
        exit(2);
    }
    rc = bel_rt_serve_replay(replay_dispatch, &ctx, trace, 2, out);
    if (fclose(out) != 0) {
        perror("fclose");
        exit(2);
    }
    printf("replay rc=%d calls=%d\n", rc, ctx.calls);
}

typedef struct sock_ctx {
    bel_serve_server *srv;
    int served;
    char body[256];
} sock_ctx;

static int socket_dispatch(void *vctx, const bel_http_request *req,
                           bel_http_response *resp) {
    sock_ctx *c = (sock_ctx *)vctx;
    c->served++;
    snprintf(c->body, sizeof c->body, "hello %.*s", (int)req->path_len,
             req->path);
    resp->status = 200;
    resp->body = c->body;
    resp->body_len = strlen(c->body);
    if (c->served >= 1) {
        bel_rt_serve_stop(c->srv);
    }
    return 0;
}

static int client_send_all(int fd, const char *p, size_t n) {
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

static void mode_socket(void) {
    sock_ctx ctx;
    bel_serve_server *srv;
    int port;
    pid_t pid;
    int rc;
    int status = 0;

    memset(&ctx, 0, sizeof ctx);
    srv = bel_rt_serve_open("127.0.0.1", 0, socket_dispatch, &ctx);
    if (srv == NULL) {
        printf("open=0 errno=%d\n", errno);
        return;
    }
    ctx.srv = srv;
    port = bel_rt_serve_port(srv);
    printf("port=%d\n", port);
    fflush(stdout);

    pid = fork();
    if (pid < 0) {
        perror("fork");
        exit(2);
    }
    if (pid == 0) {
        struct sockaddr_in a;
        int fd = socket(AF_INET, SOCK_STREAM, 0);
        static const char request[] =
            "GET /hello HTTP/1.1\r\nHost: x\r\nConnection: close\r\n\r\n";
        char buf[4096];
        size_t used = 0;
        ssize_t n;
        memset(&a, 0, sizeof a);
        a.sin_family = AF_INET;
        a.sin_port = htons((unsigned short)port);
        a.sin_addr.s_addr = htonl(INADDR_LOOPBACK);
        if (fd < 0 || connect(fd, (struct sockaddr *)&a, sizeof a) != 0) {
            perror("connect");
            _exit(2);
        }
        if (client_send_all(fd, request, sizeof request - 1) != 0) {
            perror("send");
            _exit(2);
        }
        while ((n = recv(fd, buf + used, sizeof buf - 1 - used, 0)) > 0) {
            used += (size_t)n;
        }
        buf[used] = '\0';
        printf("---client---\n");
        fwrite(buf, 1, used, stdout);
        printf("\n---end---\n");
        fflush(stdout);
        close(fd);
        _exit(0);
    }

    rc = bel_rt_serve_run(srv);
    (void)waitpid(pid, &status, 0);
    printf("run=%d served=%d child=%d\n", rc, ctx.served,
           WIFEXITED(status) ? WEXITSTATUS(status) : -1);
    bel_rt_serve_free(srv);
}

static int signal_dispatch(void *ctx, const bel_http_request *req,
                           bel_http_response *resp) {
    (void)ctx;
    (void)req;
    resp->status = 204;
    return 0;
}

static void mode_signal(void) {
    bel_serve_server *srv;
    int rc;

    bel_rt_serve_install_signal_handlers();
    srv = bel_rt_serve_open("127.0.0.1", 0, signal_dispatch, NULL);
    if (srv == NULL) {
        printf("open=0 errno=%d\n", errno);
        return;
    }
    printf("port=%d\n", bel_rt_serve_port(srv));
    fflush(stdout);
    rc = bel_rt_serve_run(srv);
    printf("run=%d\n", rc);
    bel_rt_serve_free(srv);
}

int main(int argc, char **argv) {
    if (argc < 2) {
        fprintf(stderr, "mode required\n");
        return 2;
    }
    if (strcmp(argv[1], "parse") == 0) {
        mode_parse();
    } else if (strcmp(argv[1], "respond") == 0) {
        mode_respond();
    } else if (strcmp(argv[1], "replay") == 0) {
        if (argc < 3) {
            fprintf(stderr, "replay needs an output path\n");
            return 2;
        }
        mode_replay(argv[2]);
    } else if (strcmp(argv[1], "socket") == 0) {
        mode_socket();
    } else if (strcmp(argv[1], "signal") == 0) {
        mode_signal();
    } else {
        fprintf(stderr, "unknown mode %s\n", argv[1]);
        return 2;
    }
    return 0;
}
`

// buildServeBinary compiles the C3-2 harness through the production runtime
// units. sanitize selects the ASan/UBSan shape; the ordinary shape is -O2 and
// mirrors Build's flags. The vendored TCB is included (serve.c is its first
// in-tree caller), so a pass here describes the shipped artifact.
func buildServeBinary(t *testing.T, harnessC, name string, sanitize bool) string {
	t.Helper()
	requireCC(t)
	cc, ok := FindCC()
	if !ok {
		t.Skip("no C compiler found (cc, gcc, clang); skipping serve harness")
	}

	dir := t.TempDir()
	files := []struct {
		name string
		data []byte
	}{
		{"belay_rt.h", runtimeHeader},
		{"runtime.c", runtimeSource},
		{"foreign.c", foreignSource},
		{"scheduler.c", schedulerSource},
		{"serve.c", serveSource},
		{"session.c", sessionSource},
		// The body-binder arc: the dispatcher's body binding lives in
		// body_bind.c, compiled beside serve.c exactly as Build does.
		{"body_bind.c", bodyBindSource},
		{"harness.c", []byte(harnessC)},
	}
	for _, f := range files {
		if err := os.WriteFile(filepath.Join(dir, f.name), f.data, 0o644); err != nil {
			t.Fatalf("write %s: %v", f.name, err)
		}
	}
	if err := os.MkdirAll(filepath.Join(dir, "vendor"), 0o755); err != nil {
		t.Fatalf("mkdir vendor: %v", err)
	}
	for _, f := range VendoredFiles() {
		if err := os.WriteFile(filepath.Join(dir, filepath.FromSlash(f.Name)), f.Data, 0o644); err != nil {
			t.Fatalf("write %s: %v", f.Name, err)
		}
	}

	bin := filepath.Join(dir, name)
	args := []string{"-std=c11", "-I", "vendor"}
	if sanitize {
		args = append(args, "-g", "-O1", "-fno-omit-frame-pointer",
			"-fsanitize=address,undefined")
	} else {
		args = append(args, "-O2")
	}
	args = append(args, "-o", bin,
		"harness.c", "runtime.c", "foreign.c", "scheduler.c", "serve.c",
		"session.c", "body_bind.c", "vendor/monocypher.c", "vendor/picohttpparser.c")
	cmd := exec.Command(cc, args...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("compile serve harness %s: %v\n%s", name, err, out)
	}
	return bin
}

// runServeProcess runs one harness mode with an explicit environment (nil means
// inherit) and returns stdout, stderr, and the exit code. A spawn failure is a
// test failure; a non-zero exit is returned as data.
func runServeProcess(t *testing.T, bin string, env []string, args ...string) (string, string, int) {
	t.Helper()
	cmd := exec.Command(bin, args...)
	cmd.Env = env
	var out, errb bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errb
	err := cmd.Run()
	code := 0
	if err != nil {
		var ee *exec.ExitError
		if !stdErrors.As(err, &ee) {
			t.Fatalf("run serve harness %v: %v", args, err)
		}
		code = ee.ExitCode()
	}
	return out.String(), errb.String(), code
}

func runServeBinary(t *testing.T, bin string, args ...string) (string, string, int) {
	t.Helper()
	return runServeProcess(t, bin, nil, args...)
}

// wireBlock extracts one print_wire section from the respond mode output.
func wireBlock(t *testing.T, out, label string) string {
	t.Helper()
	start := "===" + label + "===\n"
	end := "===end-" + label + "==="
	i := strings.Index(out, start)
	if i < 0 {
		t.Fatalf("respond output missing %q:\n%s", label, out)
	}
	rest := out[i+len(start):]
	j := strings.Index(rest, end)
	if j < 0 {
		t.Fatalf("respond output missing end marker for %q:\n%s", label, out)
	}
	return rest[:j]
}

// TestServeHarness is the C3-2 gate over the new C unit.
func TestServeHarness(t *testing.T) {
	bin := buildServeBinary(t, serveHarnessC, "serve_harness", false)

	t.Run("parse", func(t *testing.T) {
		stdout, stderr, code := runServeBinary(t, bin, "parse")
		if code != 0 {
			t.Fatalf("parse exit = %d\nstderr:\n%s", code, stderr)
		}
		for _, want := range []string{
			"main result=",
			"main method=POST",
			"path=/items?x=1",
			"minor=1",
			"headers=3",
			"body={\"a\":1}",
			"main ct=found",
			"main ctval=application/json",
			"main clval=7",
			"incomplete result=-2",
			"incompletebody result=-2",
			"malformed result=-1",
			"smuggling result=-1",
			"toolarge result=-3",
		} {
			if !strings.Contains(stdout, want) {
				t.Errorf("parse missing %q\nfull output:\n%s", want, stdout)
			}
		}
	})

	t.Run("respond", func(t *testing.T) {
		stdout, stderr, code := runServeBinary(t, bin, "respond")
		if code != 0 {
			t.Fatalf("respond exit = %d\nstderr:\n%s", code, stderr)
		}
		checks := []struct {
			label string
			want  []string
		}{
			{"text", []string{
				"HTTP/1.1 200 OK\r\n",
				"Connection: close\r\n",
				"Content-Length: 6\r\n",
				"Content-Type: text/plain; charset=utf-8\r\n",
				"X-Content-Type-Options: nosniff\r\n\r\nhello\n",
			}},
			{"json", []string{
				"HTTP/1.1 200 OK\r\n",
				"Content-Length: 12\r\n",
				"Content-Type: application/json\r\n",
				"{\"ok\":true}\n",
			}},
			{"bodytype", []string{
				"Content-Type: application/json\r\n",
				"42\n",
			}},
			{"nocontent", []string{
				"HTTP/1.1 204 No Content\r\n",
				"Connection: close\r\n",
				"X-Content-Type-Options: nosniff\r\n\r\n",
			}},
			{"created", []string{
				"HTTP/1.1 201 Created\r\n",
				"Content-Length: 9\r\n",
				"Content-Type: application/json\r\n",
				"Location: /items/9\r\n",
				"{\"id\":9}\n",
			}},
			{"badloc", []string{
				"HTTP/1.1 500 Internal Server Error\r\n",
				"{\"status\":500,\"error\":\"internal\"}\n",
			}},
			{"notfound", []string{
				"HTTP/1.1 404 Not Found\r\n",
				"Content-Type: application/json\r\n",
				"{\"status\":404,\"error\":\"LookupError.missing\"}\n",
			}},
			{"badrequest", []string{
				"HTTP/1.1 400 Bad Request\r\n",
				"{\"status\":400,\"error\":\"BadRequest\"}\n",
			}},
			{"hxwire", []string{
				"HTTP/1.1 200 OK\r\n",
				"Content-Length: 10\r\n",
				"Content-Type: text/html; charset=utf-8\r\n",
				"HX-Retarget: /r\r\n",
				"HX-Trigger: t\r\n",
				"X-Content-Type-Options: nosniff\r\n\r\n<p>ok</p>\n",
			}},
			{"hxbadwire", []string{
				"HTTP/1.1 500 Internal Server Error\r\n",
				"{\"status\":500,\"error\":\"internal\"}\n",
			}},
		}
		for _, c := range checks {
			block := wireBlock(t, stdout, c.label)
			for _, want := range c.want {
				if !strings.Contains(block, want) {
					t.Errorf("%s response missing %q:\n%s", c.label, want, block)
				}
			}
		}
		// 204 carries no body framing headers at all (RFC 9110), and an invalid
		// Location is refused rather than echoed.
		for _, bad := range []string{"Content-Type:", "Content-Length:"} {
			if strings.Contains(wireBlock(t, stdout, "nocontent"), bad) {
				t.Errorf("204 response wrongly carries %q:\n%s", bad,
					wireBlock(t, stdout, "nocontent"))
			}
		}
		if strings.Contains(wireBlock(t, stdout, "badloc"), "Location:") {
			t.Errorf("invalid 201 Location was echoed:\n%s", wireBlock(t, stdout, "badloc"))
		}
		// The Hx channel's render-seam discipline: the refusal drops both the
		// body and the channel, and the good wire carries no stray header.
		for _, bad := range []string{"HX-Redirect", "text/html", "<p>ok</p>"} {
			if strings.Contains(wireBlock(t, stdout, "hxbadwire"), bad) {
				t.Errorf("bad Hx value was not refused loud:\n%s",
					wireBlock(t, stdout, "hxbadwire"))
			}
		}
		hxw := wireBlock(t, stdout, "hxwire")
		if strings.Contains(hxw, "HX-Push-Url") || strings.Contains(hxw, "HX-Redirect") {
			t.Errorf("hxwire emitted the omitted slots:\n%s", hxw)
		}
	})

	t.Run("replay", func(t *testing.T) {
		dir := t.TempDir()
		first := filepath.Join(dir, "first.bin")
		second := filepath.Join(dir, "second.bin")

		stdout1, stderr1, code1 := runServeBinary(t, bin, "replay", first)
		if code1 != 0 || !strings.Contains(stdout1, "replay rc=0 calls=2") {
			t.Fatalf("replay 1 exit = %d, stdout = %q, stderr = %q", code1, stdout1, stderr1)
		}
		stdout2, stderr2, code2 := runServeBinary(t, bin, "replay", second)
		if code2 != 0 || !strings.Contains(stdout2, "replay rc=0 calls=2") {
			t.Fatalf("replay 2 exit = %d, stdout = %q, stderr = %q", code2, stdout2, stderr2)
		}

		wire1, err := os.ReadFile(first)
		if err != nil {
			t.Fatalf("read first replay: %v", err)
		}
		wire2, err := os.ReadFile(second)
		if err != nil {
			t.Fatalf("read second replay: %v", err)
		}
		if !bytes.Equal(wire1, wire2) {
			t.Fatalf("replay is not deterministic:\nfirst:\n%q\nsecond:\n%q", wire1, wire2)
		}

		frames := decodeServeFrames(t, wire1)
		if len(frames) != 2 {
			t.Fatalf("replay frames = %d, want 2", len(frames))
		}
		for _, want := range []string{
			"HTTP/1.1 200 OK\r\n",
			"GET /a|\n",
		} {
			if !strings.Contains(string(frames[0]), want) {
				t.Errorf("frame 0 missing %q:\n%s", want, frames[0])
			}
		}
		if !strings.Contains(string(frames[1]), "POST /b|abc\n") {
			t.Errorf("frame 1 missing the request body echo:\n%s", frames[1])
		}
	})

	t.Run("socket", func(t *testing.T) {
		stdout, stderr, code := runServeBinary(t, bin, "socket")
		if code != 0 {
			t.Fatalf("socket exit = %d\nstderr:\n%s", code, stderr)
		}
		for _, want := range []string{
			"port=",
			"---client---",
			"HTTP/1.1 200 OK\r\n",
			"Content-Length: 13\r\n",
			"Content-Type: text/plain; charset=utf-8\r\n",
			"X-Content-Type-Options: nosniff\r\n\r\nhello /hello\n",
			"run=0 served=1 child=0",
		} {
			if !strings.Contains(stdout, want) {
				t.Errorf("socket smoke missing %q\nfull output:\n%s", want, stdout)
			}
		}
	})

	t.Run("signal", func(t *testing.T) {
		cmd := exec.Command(bin, "signal")
		stdout, err := cmd.StdoutPipe()
		if err != nil {
			t.Fatalf("stdout pipe: %v", err)
		}
		var errb bytes.Buffer
		cmd.Stderr = &errb
		if err := cmd.Start(); err != nil {
			t.Fatalf("start signal harness: %v", err)
		}

		scanner := bufio.NewScanner(stdout)
		if !scanner.Scan() {
			t.Fatalf("signal harness produced no port line; stderr:\n%s", errb.String())
		}
		if line := scanner.Text(); !strings.HasPrefix(line, "port=") {
			t.Fatalf("first line = %q, want port=...", line)
		}
		if err := cmd.Process.Signal(os.Interrupt); err != nil {
			t.Fatalf("send SIGINT: %v", err)
		}

		done := make(chan error, 1)
		var rest strings.Builder
		go func() {
			for scanner.Scan() {
				rest.WriteString(scanner.Text())
				rest.WriteByte('\n')
			}
			done <- cmd.Wait()
		}()

		select {
		case err := <-done:
			if err != nil {
				t.Fatalf("signal shutdown exit: %v\nstderr:\n%s", err, errb.String())
			}
			if !strings.Contains(rest.String(), "run=0") {
				t.Fatalf("signal shutdown did not report run=0:\n%s", rest.String())
			}
		case <-time.After(3 * time.Second):
			_ = cmd.Process.Kill()
			t.Fatalf("signal shutdown did not exit within 3s; stderr:\n%s", errb.String())
		}
	})
}

// decodeServeFrames splits the replay file into its u32-big-endian length
// frames. A truncated or overlong frame is a test failure.
func decodeServeFrames(t *testing.T, b []byte) [][]byte {
	t.Helper()
	var out [][]byte
	for len(b) > 0 {
		if len(b) < 4 {
			t.Fatalf("truncated replay frame header: %d trailing bytes", len(b))
		}
		n := int(binary.BigEndian.Uint32(b[:4]))
		b = b[4:]
		if n < 0 || n > len(b) {
			t.Fatalf("replay frame length %d exceeds remaining %d", n, len(b))
		}
		out = append(out, b[:n])
		b = b[n:]
	}
	return out
}

// TestASanServeSurface is the sanitizer pass over the new perimeter surface: the
// parser (including its bounded failure paths), the response renderer (all
// branches), and the replay driver. The socket mode is included because the
// accept/read/write path is new memory-touching code; ASan's leak detection is
// off by the established C-1 policy (the runtime is deliberately
// malloc-never-free for long-lived values, while the serve buffers are freed).
func TestASanServeSurface(t *testing.T) {
	requireASan(t)
	bin := buildServeBinary(t, serveHarnessC, "serve_asan", true)

	t.Run("parse", func(t *testing.T) {
		stdout, stderr, code := runServeProcess(t, bin, asanRunEnv(), "parse")
		assertASanClean(t, "serve/parse", stderr)
		if code != 0 || !strings.Contains(stdout, "main method=POST") {
			t.Fatalf("parse exit = %d\nstdout:\n%s\nstderr:\n%s", code, stdout, stderr)
		}
	})

	t.Run("respond", func(t *testing.T) {
		stdout, stderr, code := runServeProcess(t, bin, asanRunEnv(), "respond")
		assertASanClean(t, "serve/respond", stderr)
		if code != 0 || !strings.Contains(stdout, "HTTP/1.1 201 Created") {
			t.Fatalf("respond exit = %d\nstdout:\n%s\nstderr:\n%s", code, stdout, stderr)
		}
	})

	t.Run("replay", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "asan.bin")
		stdout, stderr, code := runServeProcess(t, bin, asanRunEnv(), "replay", path)
		assertASanClean(t, "serve/replay", stderr)
		if code != 0 || !strings.Contains(stdout, "replay rc=0 calls=2") {
			t.Fatalf("replay exit = %d\nstdout:\n%s\nstderr:\n%s", code, stdout, stderr)
		}
	})

	t.Run("socket", func(t *testing.T) {
		stdout, stderr, code := runServeProcess(t, bin, asanRunEnv(), "socket")
		assertASanClean(t, "serve/socket", stderr)
		if code != 0 || !strings.Contains(stdout, "run=0 served=1 child=0") {
			t.Fatalf("socket exit = %d\nstdout:\n%s\nstderr:\n%s", code, stdout, stderr)
		}
	})
}
