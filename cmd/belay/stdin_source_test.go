package main

import (
	"io"
	"strings"
	"testing"
)

// The stdin-wait pins. The old convention — read standard input when no file
// arguments follow the flags — froze a terminal with no prompt: `belay run
// --events X --route Y` with no source waits forever on a TTY reader that
// never delivers, and the operator sees a silent hang. The first public user
// hit that frozen screen twice before the diagnosis. These tests pin the
// replacement contract: a missing source is refused loudly (exit 2, the verb
// named, the usage shape named, no stdin read), and stdin remains a source
// only when named deliberately with `-`.

// blockedStream is a stdin that never delivers and never closes. Any verb
// that still falls through to an implicit stdin read blocks on it, so a
// regression here is a test timeout, not a silent pass.
type blockedStream struct{}

func (blockedStream) Read([]byte) (int, error) {
	<-make(chan struct{}) // blocks forever; the refusal must never reach it
	return 0, io.EOF
}

// sourceVerbs are the doors whose positional arguments are Belay sources and
// whose empty-argument invocation used to read stdin. `test` is deliberately
// absent: with no sources it runs the default red-team corpus (the CI gate),
// and it never falls through to stdin.
var sourceVerbs = []string{
	"fmt", "parse", "check", "proof", "run",
	"pin", "serve", "build", "migrate",
}

func TestNoSourceIsRefusedLoudly(t *testing.T) {
	for _, verb := range sourceVerbs {
		verb := verb
		t.Run(verb, func(t *testing.T) {
			// The flags the doors require besides the source; serve needs
			// --listen and pin needs --update before the source check.
			args := map[string][]string{
				"serve": {"serve", "--listen", "127.0.0.1:0"},
				"pin":   {"pin", "--update"},
				"build": {"build", "-o", t.TempDir() + "/out"},
			}[verb]
			if args == nil {
				args = []string{verb}
			}
			// A blocked stdin proves no implicit read: the refusal must be
			// decided from the argument list alone.
			var stdout, stderr strings.Builder
			code := run(args, blockedStream{}, &stdout, &stderr)
			if code != 2 {
				t.Errorf("exit = %d, want 2 (a missing source is a usage error)", code)
			}
			errText := stderr.String()
			if !strings.Contains(errText, "belay "+verb+": no source file") {
				t.Errorf("stderr = %q, want the honest refusal naming the verb", errText)
			}
			if !strings.Contains(errText, "usage: belay "+verb) {
				t.Errorf("stderr = %q, want the usage shape", errText)
			}
			if !strings.Contains(errText, "stdin is a source only when named") {
				t.Errorf("stderr = %q, want the stdin convention named", errText)
			}
			if stdout.Len() != 0 {
				t.Errorf("stdout = %q, want empty (a refusal is not output)", stdout.String())
			}
		})
	}
}

func TestStdinIsReadOnlyWhenNamedWithDash(t *testing.T) {
	// `-` is the deliberate stdin source: the parse door summarizes it and
	// names it `<stdin>` in the record.
	code, stdout, stderr := runCLI(t, "fn f() -> T {}\n", "parse", "-")
	if code != 0 {
		t.Fatalf("exit = %d, want 0 (stderr %q)", code, stderr)
	}
	s := decodeSummary(t, strings.TrimSpace(stdout))
	if s.File != "<stdin>" || s.Decls != 1 || !s.OK {
		t.Errorf("summary = %#v, want the <stdin> record", s)
	}
}

func TestWithSourceRunsNormally(t *testing.T) {
	// The same doors with a real source behave exactly as before: no refusal,
	// the normal exit code. fmt is the cheapest full round trip.
	src := writeTemp(t, "refused.belay", "fn f() -> T { 1 }\n")
	code, stdout, stderr := runCLI(t, "", "fmt", src)
	if code != 0 {
		t.Fatalf("exit = %d, want 0 (stderr %q)", code, stderr)
	}
	if !strings.Contains(stdout, "fn f() -> T") {
		t.Errorf("stdout = %q, want the formatted source", stdout)
	}
}

func TestTestWithNoSourceStillRunsTheCorpus(t *testing.T) {
	// `belay test` with no sources is the corpus gate, not a stdin wait: it
	// must keep running (and report the empty --corpus refusal honestly here,
	// which also proves the door was reached without reading stdin).
	code, _, stderr := runCLI(t, "", "test", "--corpus", "")
	if code != 1 {
		t.Errorf("exit = %d, want 1 (the empty-corpus record is a failing test)", code)
	}
	if strings.Contains(stderr, "no source file") {
		t.Errorf("stderr = %q, want no missing-source refusal: bare `belay test` runs the corpus", stderr)
	}
}
