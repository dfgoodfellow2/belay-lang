package backend

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	belayerr "github.com/belay-lang/belay/errors"
)

// ErrNoCC reports that no C compiler is available. It is an environment
// failure, not a program error: callers degrade cleanly (the CLI exits 1, tests
// skip) instead of pretending the program is wrong.
var ErrNoCC = errors.New("no C compiler found (looked for cc, gcc, clang)")

// CCCandidates is the probe order. `cc` is the portable spelling; the explicit
// names follow so a system with an unusual `cc` still builds.
var CCCandidates = []string{"cc", "gcc", "clang"}

// FindCC returns the first C compiler on PATH. ok is false when none is found.
func FindCC() (path string, ok bool) {
	for _, name := range CCCandidates {
		if p, err := exec.LookPath(name); err == nil {
			return p, true
		}
	}
	return "", false
}

// Build compiles one emitted translation unit together with the embedded
// runtime into outPath. The C source and runtime are written to a temporary
// directory that is removed afterwards.
//
// A compiler failure becomes E_BUILD with the compiler's stderr attached as a
// hint, so the diagnostic is actionable JSON rather than a bare exit code. A
// missing compiler returns ErrNoCC before any files are written.
func Build(cSource, outPath string) error {
	cc, ok := FindCC()
	if !ok {
		return ErrNoCC
	}
	absOut, err := filepath.Abs(outPath)
	if err != nil {
		return err
	}
	dir, err := os.MkdirTemp("", "belay-build-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)

	if err := os.WriteFile(filepath.Join(dir, "main.c"), []byte(cSource), 0o644); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, "belay_rt.h"), runtimeHeader, 0o644); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, "runtime.c"), runtimeSource, 0o644); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, "foreign.c"), foreignSource, 0o644); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, "scheduler.c"), schedulerSource, 0o644); err != nil {
		return err
	}
	// C3-2: the serve perimeter. The emitted program does not route into it yet
	// (C3-3 adds the route table), but compiling it in every build makes the
	// shipped binary and the C3-2 harness the same C, so a harness pass is
	// evidence about the artifact rather than a parallel build.
	if err := os.WriteFile(filepath.Join(dir, "serve.c"), serveSource, 0o644); err != nil {
		return err
	}
	// C3-3: the session store (the opaque-token revocation table). Separated
	// from serve.c so the entropy/hash/table substrate has its own audit
	// surface; it is linked into every build for the same reason serve.c is.
	if err := os.WriteFile(filepath.Join(dir, "session.c"), sessionSource, 0o644); err != nil {
		return err
	}
	// The body-binder arc: the schema-directed JSON body parser, compiled
	// beside serve.c into every build — the route dispatcher's body binding
	// calls it, so a build without it would not link.
	if err := os.WriteFile(filepath.Join(dir, "body_bind.c"), bodyBindSource, 0o644); err != nil {
		return err
	}
	// The vendored TCB (C3-1): verbatim upstream sources, compiled as their own
	// translation units with the vendor directory on the include path. C3-2's
	// serve.c is the first in-tree caller: picohttpparser is the request parser
	// (docs/VENDORED.md records the call sites). Linking them here is what makes
	// the pin a build fact rather than a document claim.
	if err := os.MkdirAll(filepath.Join(dir, "vendor"), 0o755); err != nil {
		return err
	}
	for _, f := range VendoredFiles() {
		if err := os.WriteFile(filepath.Join(dir, filepath.FromSlash(f.Name)), f.Data, 0o644); err != nil {
			return err
		}
	}

	cmd := exec.Command(cc, "-std=c11", "-O2", "-I", "vendor", "-o", absOut,
		"main.c", "runtime.c", "foreign.c", "scheduler.c", "serve.c", "session.c",
		"body_bind.c", "vendor/monocypher.c", "vendor/picohttpparser.c")
	cmd.Dir = dir
	var output bytes.Buffer
	cmd.Stdout = &output
	cmd.Stderr = &output
	if err := cmd.Run(); err != nil {
		stderr := strings.TrimSpace(output.String())
		hints := []string{
			"the C backend emits the checked Belay body fragment; this is a backend bug or a C toolchain failure",
		}
		if stderr != "" {
			hints = append(hints, "compiler stderr:\n"+stderr)
		}
		return belayerr.Build(1, 1,
			fmt.Sprintf("C compiler failed: %v", err), hints...)
	}
	return nil
}
