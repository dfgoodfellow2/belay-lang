package backend

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// identityHarnessC is a direct C harness over the runtime identity surface.
// It is compiled with the embedded runtime by the normal Build seam, so a
// compile failure here is a runtime compile failure. Modes are selected by
// argv[1]; the Go tests below drive each mode and assert on stdout/stderr and
// exit code.
//
// WHY a harness rather than emitted Belay: C1-1a is the runtime core. No
// program can emit a mint yet (the emitter lands in C1-1b), so the only honest
// way to exercise bel_rt_principal_mint/bind and the readers is to call them
// from C exactly as the emitted entry binder will.
const identityHarnessC = `#include "belay_rt.h"

#include <inttypes.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

static bel_gym G;

static bel_principal handle_of(bel_val v) {
    bel_principal p;
    p.idx = (uint32_t)v.i;
    return p;
}

static void mode_receipts(void) {
    /* Or canonical sequence: the entry binder's seeded role scan. Two runs of
     * this mode must print byte-identical receipts (no seed, no clock). */
    (void)bel_rt_principal_bind(&G, "Student", 0, 0, 0);
    (void)bel_rt_principal_bind(&G, "Teacher", 0, 0, 0);
    (void)bel_rt_principal_bind(&G, "Admin", 0, 0, 0);
}

static void mode_monotonic(void) {
    int i;
    for (i = 0; i < 1000; i++) {
        bel_principal p = bel_rt_principal_mint(&G, "Student", "s1", "", 0, 0);
        printf("idx=%" PRIu32 "\n", p.idx);
    }
}

static void mode_latch(void) {
    bel_principal p;
    p = bel_rt_principal_mint(&G, "Student", "s1", "", 0, 0);
    printf("first=%" PRIu32 "\n", p.idx);
    /* Poke the allocator to the last reachable handle. The next mint takes
     * UINT32_MAX-1; the one after would wrap, so it must latch instead. */
    G.principal_next = UINT32_MAX - 1;
    p = bel_rt_principal_mint(&G, "Student", "s1", "", 0, 0);
    printf("near=%" PRIu32 "\n", p.idx);
    p = bel_rt_principal_mint(&G, "Student", "s1", "", 0, 0);
    printf("zero=%" PRIu32 " exhausted=%d\n", p.idx, bel_rt_principal_exhausted(&G));
    p = bel_rt_principal_mint(&G, "Student", "s1", "", 0, 0);
    printf("again=%" PRIu32 " exhausted=%d\n", p.idx, bel_rt_principal_exhausted(&G));
}

static void mode_readers(void) {
    bel_val sv = bel_rt_principal_bind(&G, "Student", 0, 0, 0);
    bel_val tv = bel_rt_principal_bind(&G, "Teacher", 1, 0, 0);
    bel_val av = bel_rt_principal_bind(&G, "Admin", 1, 0, 0);
    bel_principal ps = handle_of(sv);
    bel_principal pt = handle_of(tv);
    bel_principal pa = handle_of(av);

    printf("student role=%s write=%d user=%s school=%s live=%d hasStudent=%d hasTeacher=%d\n",
           bel_rt_principal_role_name(&G, ps, 0, 0),
           bel_rt_principal_write(&G, ps, 0, 0),
           bel_rt_principal_user(&G, ps, 0, 0),
           bel_rt_principal_school(&G, ps, 0, 0),
           bel_rt_principal_live(&G, ps, 0, 0, 0),
           bel_rt_principal_has_role(&G, ps, "Student", 0, 0),
           bel_rt_principal_has_role(&G, ps, "Teacher", 0, 0));
    printf("teacher role=%s write=%d user=%s school=%s hasTeacher=%d hasStudent=%d\n",
           bel_rt_principal_role_name(&G, pt, 0, 0),
           bel_rt_principal_write(&G, pt, 0, 0),
           bel_rt_principal_user(&G, pt, 0, 0),
           bel_rt_principal_school(&G, pt, 0, 0),
           bel_rt_principal_has_role(&G, pt, "Teacher", 0, 0),
           bel_rt_principal_has_role(&G, pt, "Student", 0, 0));
    printf("admin role=%s write=%d user=%s school=%s\n",
           bel_rt_principal_role_name(&G, pa, 0, 0),
           bel_rt_principal_write(&G, pa, 0, 0),
           bel_rt_principal_user(&G, pa, 0, 0),
           bel_rt_principal_school(&G, pa, 0, 0));
    /* The bind scan picks the FIRST seeded user for the role (s1, t1, a1) and
     * the handles are monotonic in bind order. */
    printf("order=%" PRIu32 ",%" PRIu32 ",%" PRIu32 "\n", ps.idx, pt.idx, pa.idx);

    /* Expiry: expires_at == 0 is "no expiry", and a live read never consults a
     * wall clock. */
    {
        bel_principal e = bel_rt_principal_mint(&G, "Student", "s1", "", 0, 100);
        /* Sequence the reads: the last one kills the row, and C printf
         * argument evaluation order is unspecified, so they cannot share a
         * call. */
        int before = bel_rt_principal_live(&G, e, 50, 0, 0);
        int at = bel_rt_principal_live(&G, e, 100, 0, 0);
        int after = bel_rt_principal_live(&G, e, 101, 0, 0);
        printf("live_before=%d live_at=%d live_after=%d\n", before, at, after);
    }
}

static void use_zero(const char *op) {
    bel_principal z;
    z.idx = 0;
    if (strcmp(op, "live") == 0) {
        (void)bel_rt_principal_live(&G, z, 0, 0, 0);
    } else if (strcmp(op, "has_role") == 0) {
        (void)bel_rt_principal_has_role(&G, z, "Student", 0, 0);
    } else if (strcmp(op, "role_name") == 0) {
        (void)bel_rt_principal_role_name(&G, z, 0, 0);
    } else if (strcmp(op, "write") == 0) {
        (void)bel_rt_principal_write(&G, z, 0, 0);
    } else if (strcmp(op, "user") == 0) {
        (void)bel_rt_principal_user(&G, z, 0, 0);
    } else if (strcmp(op, "school") == 0) {
        (void)bel_rt_principal_school(&G, z, 0, 0);
    } else if (strcmp(op, "receipt") == 0) {
        free(bel_rt_principal_receipt(&G, z, 0, 0));
    } else {
        fprintf(stderr, "harness: unknown zero reader %s\n", op);
        exit(64);
    }
    printf("READER RETURNED\n");
}

static void use_oob(const char *op) {
    bel_principal p;
    p.idx = G.nprincipals + 1; /* one past the live table: never minted */
    printf("OOB IDX=%" PRIu32 "\n", p.idx);
    fflush(stdout);
    if (strcmp(op, "receipt") == 0) {
        free(bel_rt_principal_receipt(&G, p, 0, 0));
    } else {
        (void)bel_rt_principal_role_name(&G, p, 0, 0);
    }
    printf("READER RETURNED\n");
}

static void mode_dead(void) {
    bel_principal p = bel_rt_principal_mint(&G, "Student", "s1", "", 0, 100);
    /* Sequence the reads: the 101 read kills the row and printf argument order
     * is unspecified. */
    int at50 = bel_rt_principal_live(&G, p, 50, 0, 0);
    int at101 = bel_rt_principal_live(&G, p, 101, 0, 0);
    printf("live_at_50=%d live_at_101=%d\n", at50, at101);
    fflush(stdout);
    /* The row is dead now; every reader must reject the handle. */
    (void)bel_rt_principal_role_name(&G, p, 0, 0);
    printf("READER RETURNED\n");
}

static void mode_copyrender(void) {
    bel_val v = bel_rt_principal_bind(&G, "Teacher", 1, 0, 0);
    bel_val gc = bel_arena_copy(NULL, v); /* GC tier: trivially copyable */
    bel_arena *a = bel_arena_new(&G, 4096, 0, 0);
    bel_val ac = bel_arena_copy(a, v); /* arena tier: role string copied in */

    printf("orig=");
    bel_render_value(stdout, v);
    printf("\n");
    printf("gc=");
    bel_render_value(stdout, gc);
    printf("\n");
    printf("arena=");
    bel_render_value(stdout, ac);
    printf("\n");
    printf("copied idx=%" PRId64 " orig idx=%" PRId64 " tag=%d\n",
           ac.i, v.i, (int)ac.tag);
}

static void mode_typename(void) {
    bel_val v = bel_rt_principal_bind(&G, "Student", 0, 0, 0);
    /* bel_type_name is static; the not-callable diagnostic is the public seam
     * that prints it. A Principal is not callable, so this must name its type. */
    (void)bel_rt_not_callable(&G, v, 7, 9);
    printf("DIAG RETURNED\n");
}

int main(int argc, char **argv) {
    const char *mode;
    if (argc < 2) {
        fprintf(stderr, "harness: mode required\n");
        return 64;
    }
    bel_gym_init(&G, 1);
    mode = argv[1];
    if (strcmp(mode, "receipts") == 0) {
        mode_receipts();
    } else if (strcmp(mode, "monotonic") == 0) {
        mode_monotonic();
    } else if (strcmp(mode, "latch") == 0) {
        mode_latch();
    } else if (strcmp(mode, "readers") == 0) {
        mode_readers();
    } else if (strcmp(mode, "zero") == 0) {
        use_zero(argc > 2 ? argv[2] : "live");
    } else if (strcmp(mode, "oob") == 0) {
        use_oob(argc > 2 ? argv[2] : "role_name");
    } else if (strcmp(mode, "dead") == 0) {
        mode_dead();
    } else if (strcmp(mode, "copyrender") == 0) {
        mode_copyrender();
    } else if (strcmp(mode, "typename") == 0) {
        mode_typename();
    } else {
        fprintf(stderr, "harness: unknown mode %s\n", mode);
        return 64;
    }
    return 0;
}
`

var (
	identityBuildOnce sync.Once
	identityBin       string
	identityBuildErr  error
)

// identityHarness compiles the C harness once and returns the binary path.
// Build is the production seam: it compiles the embedded runtime with the
// same flags `belay build` uses, so this test is also the runtime compile gate.
func identityHarness(t *testing.T) string {
	t.Helper()
	requireCC(t)
	identityBuildOnce.Do(func() {
		dir, err := os.MkdirTemp("", "belay-identity-harness-*")
		if err != nil {
			identityBuildErr = err
			return
		}
		identityBin = filepath.Join(dir, "identity_harness")
		identityBuildErr = Build(identityHarnessC, identityBin)
	})
	if identityBuildErr != nil {
		t.Fatalf("build identity harness: %v", identityBuildErr)
	}
	return identityBin
}

// runIdentityHarness runs one harness mode and returns stdout, stderr, and the
// process exit code. A signal or spawn failure is a test failure.
func runIdentityHarness(t *testing.T, args ...string) (stdout, stderr string, code int) {
	t.Helper()
	cmd := exec.Command(identityHarness(t), args...)
	var out, errb strings.Builder
	cmd.Stdout = &out
	cmd.Stderr = &errb
	err := cmd.Run()
	if err != nil {
		exitErr, ok := err.(*exec.ExitError)
		if !ok {
			t.Fatalf("run harness %v: %v", args, err)
		}
		code = exitErr.ExitCode()
	}
	return out.String(), errb.String(), code
}

var idxLine = regexp.MustCompile(`idx=(\d+)`)

// TestIdentityReceiptsDeterministic pins the receipt shape and its determinism:
// the same mint sequence prints byte-identical receipts on two separate runs.
// Nothing in the receipt is seed-derived, clock-derived, or secret.
func TestIdentityReceiptsDeterministic(t *testing.T) {
	want := strings.Join([]string{
		"mint: h=1 role=Student user=s1 school= write=0 exp=0",
		"mint: h=2 role=Teacher user=t1 school=sch1 write=0 exp=0",
		"mint: h=3 role=Admin user=a1 school= write=0 exp=0",
	}, "\n") + "\n"

	first, stderr, code := runIdentityHarness(t, "receipts")
	if code != 0 {
		t.Fatalf("receipts exit = %d, stderr: %s", code, stderr)
	}
	if first != want {
		t.Fatalf("receipts output:\n%q\nwant:\n%q", first, want)
	}
	second, stderr, code := runIdentityHarness(t, "receipts")
	if code != 0 {
		t.Fatalf("second receipts exit = %d, stderr: %s", code, stderr)
	}
	if second != first {
		t.Fatalf("receipts are not deterministic:\n--- first ---\n%s\n--- second ---\n%s", first, second)
	}
}

// TestIdentityMonotonicHandles pins 1000 mints to indices 1..1000: distinct,
// contiguous, never reused. The handle is a monotonically increasing index.
func TestIdentityMonotonicHandles(t *testing.T) {
	stdout, stderr, code := runIdentityHarness(t, "monotonic")
	if code != 0 {
		t.Fatalf("monotonic exit = %d, stderr: %s", code, stderr)
	}
	matches := idxLine.FindAllStringSubmatch(stdout, -1)
	if len(matches) != 1000 {
		t.Fatalf("minted %d handles, want 1000\n%s", len(matches), stdout)
	}
	seen := make(map[int64]bool, 1000)
	for i, m := range matches {
		n, err := strconv.ParseInt(m[1], 10, 64)
		if err != nil {
			t.Fatalf("parse idx %q: %v", m[1], err)
		}
		if n != int64(i+1) {
			t.Fatalf("mint #%d = idx %d, want %d (monotonic, never reused)", i+1, n, i+1)
		}
		if seen[n] {
			t.Fatalf("handle idx %d was minted twice; reuse is identity forgery", n)
		}
		seen[n] = true
	}
	if !seen[1] || !seen[1000] || seen[1001] {
		t.Fatalf("handle range = [1..1000] not observed: first=%v last=%v next=%v", seen[1], seen[1000], seen[1001])
	}
}

// TestIdentityLatchRejectsWrap pins the 2^32-1 latch: the mint that would wrap
// returns the zero handle and sets the latched flag, and every later mint stays
// refused. There is no wraparound path.
func TestIdentityLatchRejectsWrap(t *testing.T) {
	stdout, stderr, code := runIdentityHarness(t, "latch")
	if code != 0 {
		t.Fatalf("latch exit = %d, stderr: %s", code, stderr)
	}
	lines := strings.Split(strings.TrimSpace(stdout), "\n")
	// The mint prints receipts too; keep only the latch summary lines.
	var got []string
	for _, line := range lines {
		if strings.HasPrefix(line, "first=") || strings.HasPrefix(line, "near=") ||
			strings.HasPrefix(line, "zero=") || strings.HasPrefix(line, "again=") {
			got = append(got, line)
		}
	}
	want := []string{
		"first=1",
		"near=4294967294",
		"zero=0 exhausted=1",
		"again=0 exhausted=1",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("latch summary:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// TestIdentityReadersRoundTrip pins role/write/user/school on minted handles,
// the first-seeded-user bind scan, monotonic bind order, and expiry semantics.
func TestIdentityReadersRoundTrip(t *testing.T) {
	stdout, stderr, code := runIdentityHarness(t, "readers")
	if code != 0 {
		t.Fatalf("readers exit = %d, stderr: %s", code, stderr)
	}
	for _, want := range []string{
		"student role=Student write=0 user=s1 school= live=1 hasStudent=1 hasTeacher=0",
		"teacher role=Teacher write=1 user=t1 school=sch1 hasTeacher=1 hasStudent=0",
		"admin role=Admin write=1 user=a1 school=",
		"order=1,2,3",
		"live_before=1 live_at=1 live_after=0",
	} {
		if !strings.Contains(stdout, want) {
			t.Errorf("readers output missing %q:\n%s", want, stdout)
		}
	}
}

// TestIdentityZeroHandleRefused pins handle 0 (Guest) as unusable: every reader
// dies with E_IDENTITY_INVALID. There is no reader that treats 0 as a live row.
func TestIdentityZeroHandleRefused(t *testing.T) {
	ops := []string{"live", "has_role", "role_name", "write", "user", "school", "receipt"}
	for _, op := range ops {
		t.Run(op, func(t *testing.T) {
			stdout, stderr, code := runIdentityHarness(t, "zero", op)
			if code != 4 {
				t.Fatalf("zero/%s exit = %d, want 4\nstdout: %s\nstderr: %s", op, code, stdout, stderr)
			}
			if !strings.Contains(stderr, `"code":"E_IDENTITY_INVALID"`) {
				t.Errorf("zero/%s stderr missing E_IDENTITY_INVALID:\n%s", op, stderr)
			}
			if strings.Contains(stdout, "READER RETURNED") {
				t.Errorf("zero/%s returned a value; the reader accepted Guest", op)
			}
		})
	}
}

// TestIdentityOutOfRangeRefused pins a guessed index past the live table to
// E_IDENTITY_INVALID: a handle is earned, never assumed.
func TestIdentityOutOfRangeRefused(t *testing.T) {
	stdout, stderr, code := runIdentityHarness(t, "oob", "role_name")
	if code != 4 {
		t.Fatalf("oob exit = %d, want 4\nstdout: %s\nstderr: %s", code, stdout, stderr)
	}
	if !strings.Contains(stderr, `"code":"E_IDENTITY_INVALID"`) {
		t.Errorf("oob stderr missing E_IDENTITY_INVALID:\n%s", stderr)
	}
	if strings.Contains(stdout, "READER RETURNED") {
		t.Error("oob reader returned a value; the runtime accepted a guessed index")
	}
}

// TestIdentityDeadRowRefused pins expiry as death: after live() observes the
// expiry, the row is killed and every reader rejects the handle. There is no
// rebinding of a dead handle to fresh authority.
func TestIdentityDeadRowRefused(t *testing.T) {
	stdout, stderr, code := runIdentityHarness(t, "dead")
	if code != 4 {
		t.Fatalf("dead exit = %d, want 4\nstdout: %s\nstderr: %s", code, stdout, stderr)
	}
	if !strings.Contains(stdout, "live_at_50=1 live_at_101=0") {
		t.Errorf("dead output missing expiry observation:\n%s", stdout)
	}
	if !strings.Contains(stderr, `"code":"E_IDENTITY_INVALID"`) {
		t.Errorf("dead stderr missing E_IDENTITY_INVALID:\n%s", stderr)
	}
}

// TestIdentityCopyAndRender pins the value-model seam: a Principal copies in
// both tiers (trivial in GC, role-string-deep in an arena) and renders as
// `<principal Role>` with the handle index preserved.
func TestIdentityCopyAndRender(t *testing.T) {
	stdout, stderr, code := runIdentityHarness(t, "copyrender")
	if code != 0 {
		t.Fatalf("copyrender exit = %d, stderr: %s", code, stderr)
	}
	for _, want := range []string{
		"orig=<principal Teacher>",
		"gc=<principal Teacher>",
		"arena=<principal Teacher>",
		"copied idx=1 orig idx=1 tag=13",
	} {
		if !strings.Contains(stdout, want) {
			t.Errorf("copyrender output missing %q:\n%s", want, stdout)
		}
	}
}

// TestIdentityTypeName pins the BEL_PRINCIPAL case in the type-name table via
// the public diagnostic that prints it.
func TestIdentityTypeName(t *testing.T) {
	stdout, stderr, code := runIdentityHarness(t, "typename")
	if code != 4 {
		t.Fatalf("typename exit = %d, want 4\nstdout: %s\nstderr: %s", code, stdout, stderr)
	}
	if !strings.Contains(stderr, "value of type Principal is not callable") {
		t.Errorf("typename stderr missing Principal type name:\n%s", stderr)
	}
	if strings.Contains(stdout, "DIAG RETURNED") {
		t.Error("not-callable diagnostic returned; Principal was treated as callable")
	}
}
