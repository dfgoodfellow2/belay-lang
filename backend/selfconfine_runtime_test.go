package backend

// C3-4c: the Landlock self-confinement pin. The compiled serve restricts
// ITSELF, so the test must observe both halves of the claim in one process:
//
//   - the socket bound BEFORE confinement still accepts and answers after it
//     (the listener already exists when the ruleset lands; C-P2-1 adds the
//     BIND_TCP pin for FUTURE binds, scoped to the resolved port), and
//   - a path outside the granted scratch root is refused after confinement
//     while a path inside it remains readable.
//
// Landlock is irreversible and process-wide, so the probe cannot run inside the
// Go test process. A small C driver (compiled exactly as Build compiles the
// shipped runtime) binds, confines, probes, then serves one real loopback
// request from a fork. Its printed sequence is also the observable ordering
// evidence: bind before confine before accept.

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// selfConfineHarnessC is the C3-4c probe. It uses only the public header, so it
// drives the shipped bel_rt_self_confine surface rather than a private one.
const selfConfineHarnessC = `#include "belay_rt.h"

#include <errno.h>
#include <fcntl.h>
#include <netinet/in.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/socket.h>
#include <sys/types.h>
#include <sys/wait.h>
#include <unistd.h>

typedef struct confine_ctx {
    bel_serve_server *srv;
    int served;
} confine_ctx;

static int confine_dispatch(void *vctx, const bel_http_request *req,
                            bel_http_response *resp) {
    confine_ctx *c = (confine_ctx *)vctx;
    (void)req;
    c->served++;
    resp->status = 200;
    resp->body = "confined";
    resp->body_len = 8;
    bel_rt_serve_stop(c->srv);
    return 0;
}

static int connect_and_get(int port) {
    struct sockaddr_in a;
    static const char request[] =
        "GET /health HTTP/1.1\r\nHost: x\r\nConnection: close\r\n\r\n";
    char buf[4096];
    size_t used = 0;
    ssize_t n;
    int fd = socket(AF_INET, SOCK_STREAM, 0);

    if (fd < 0) {
        return -1;
    }
    memset(&a, 0, sizeof a);
    a.sin_family = AF_INET;
    a.sin_port = htons((unsigned short)port);
    a.sin_addr.s_addr = htonl(INADDR_LOOPBACK);
    if (connect(fd, (struct sockaddr *)&a, sizeof a) != 0) {
        close(fd);
        return -1;
    }
    if (send(fd, request, sizeof request - 1, 0) < 0) {
        close(fd);
        return -1;
    }
    while ((n = recv(fd, buf + used, sizeof buf - 1 - used, 0)) > 0) {
        used += (size_t)n;
    }
    close(fd);
    buf[used] = '\0';
    return strstr(buf, "200") != NULL && strstr(buf, "confined") != NULL ? 0
                                                                         : -1;
}

int main(int argc, char **argv) {
    confine_ctx ctx;
    bel_serve_server *srv;
    int port;
    int fd;
    int rc;
    int status = 0;
    pid_t pid;

    if (argc < 4) {
        fprintf(stderr, "need <scratch> <outside-file> <inside-file>\n");
        return 2;
    }
    memset(&ctx, 0, sizeof ctx);
    srv = bel_rt_serve_open("127.0.0.1", 0, confine_dispatch, &ctx);
    if (srv == NULL) {
        printf("stage=bind ok=0 errno=%d\n", errno);
        return 3;
    }
    ctx.srv = srv;
    port = bel_rt_serve_port(srv);
    printf("stage=bind ok=1 port=%d\n", port);
    fflush(stdout);

    rc = bel_rt_self_confine(argv[1], argv[0], 0);
    printf("stage=confine rc=%d note=%s\n", rc, bel_rt_self_confine_note());
    fflush(stdout);
    if (rc != 0) {
        bel_rt_serve_free(srv);
        return 4;
    }

    fd = open(argv[3], O_RDONLY);
    printf("check=inside ok=%d errno=%d\n", fd >= 0 ? 1 : 0,
           fd >= 0 ? 0 : errno);
    if (fd >= 0) {
        close(fd);
    }

    fd = open(argv[2], O_RDONLY);
    printf("check=outside ok=%d errno=%d\n", fd >= 0 ? 1 : 0,
           fd >= 0 ? 0 : errno);
    if (fd >= 0) {
        close(fd);
    }

    printf("stage=accept\n");
    fflush(stdout);
    pid = fork();
    if (pid < 0) {
        perror("fork");
        bel_rt_serve_free(srv);
        return 5;
    }
    if (pid == 0) {
        _exit(connect_and_get(port) == 0 ? 0 : 6);
    }
    rc = bel_rt_serve_run(srv);
    (void)waitpid(pid, &status, 0);
    printf("stage=done run=%d served=%d client=%d\n", rc, ctx.served,
           WIFEXITED(status) ? WEXITSTATUS(status) : -1);
    bel_rt_serve_free(srv);
    return 0;
}
`

// TestSelfConfineRuntime is the C3-4c behavioral gate. It fails when the
// compiled runtime cannot confine itself, when confinement breaks an
// already-bound listener, or when the confinement grants are wrong in either
// direction.
func TestSelfConfineRuntime(t *testing.T) {
	bin := buildServeBinary(t, selfConfineHarnessC, "selfconfine_harness", false)

	scratch := t.TempDir()
	inside := filepath.Join(scratch, "inside.txt")
	if err := os.WriteFile(inside, []byte("inside\n"), 0o644); err != nil {
		t.Fatalf("write inside marker: %v", err)
	}
	outside := filepath.Join(t.TempDir(), "outside.txt")
	if err := os.WriteFile(outside, []byte("outside\n"), 0o644); err != nil {
		t.Fatalf("write outside marker: %v", err)
	}

	cmd := exec.Command(bin, scratch, outside, inside)
	var out, errb bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errb
	err := cmd.Run()
	stdout := out.String()
	if err != nil {
		t.Fatalf("self-confine probe failed: %v\nstdout:\n%s\nstderr:\n%s",
			err, stdout, errb.String())
	}

	// A kernel without Landlock degrades rather than confining; mirror the
	// interpreter's test and skip instead of claiming coverage that never ran.
	if strings.Contains(stdout, "landlock is unavailable") {
		t.Skipf("Landlock unavailable on this kernel: %s", stdout)
	}
	for _, want := range []string{
		"stage=bind ok=1",
		"stage=confine rc=0",
		"check=inside ok=1",
		"check=outside ok=0",
		"stage=done run=0 served=1 client=0",
	} {
		if !strings.Contains(stdout, want) {
			t.Errorf("probe output missing %q:\n%s", want, stdout)
		}
	}

	// The observable startup order: bind first, confine second, accept last.
	iBind := strings.Index(stdout, "stage=bind")
	iConfine := strings.Index(stdout, "stage=confine")
	iAccept := strings.Index(stdout, "stage=accept")
	iDone := strings.Index(stdout, "stage=done")
	if iBind < 0 || iConfine < 0 || iAccept < 0 || iDone < 0 ||
		!(iBind < iConfine && iConfine < iAccept && iAccept < iDone) {
		t.Errorf("startup order is not bind < confine < accept < done (bind=%d confine=%d accept=%d done=%d):\n%s",
			iBind, iConfine, iAccept, iDone, stdout)
	}
}
