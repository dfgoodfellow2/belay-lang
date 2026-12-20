package main

import (
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/belay-lang/belay/migrate"
)

// runMigrate rewrites the retired if/else form into when/dispatch. By default
// it prints a unified diff to stdout; with -w it rewrites files in place.
// Proposed condition verbs are emitted as real `verb` declarations in the
// migrated file. Diagnostics and the per-file report go to stderr.
func runMigrate(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("migrate", flag.ContinueOnError)
	fs.SetOutput(stderr)
	write := fs.Bool("w", false, "rewrite files in place instead of printing a diff")
	fs.Usage = func() { fmt.Fprint(fs.Output(), "usage: belay migrate [-w] <file>...  (- names stdin)\n") }
	if err := fs.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}
	paths := fs.Args()
	if *write && len(paths) == 0 {
		fmt.Fprintln(stderr, "belay migrate: -w requires at least one file")
		return 2
	}
	if len(paths) == 0 {
		return noSource("migrate", stderr)
	}

	code := 0
	for _, path := range paths {
		if path == "-" {
			name, src, err := readInput("-", stdin)
			if err != nil {
				fmt.Fprintf(stderr, "belay migrate: read %s: %v\n", name, err)
				code = atLeast(code, 1)
				continue
			}
			code = atLeast(code, migrateOne(name, src, *write, stdout, stderr))
			continue
		}
		src, err := os.ReadFile(path)
		if err != nil {
			fmt.Fprintf(stderr, "belay migrate: %v\n", err)
			code = atLeast(code, 1)
			continue
		}
		code = atLeast(code, migrateOne(path, src, *write, stdout, stderr))
	}
	return code
}

// migrateOne migrates one source and either diffs or writes it.
func migrateOne(name string, src []byte, write bool, stdout, stderr io.Writer) int {
	res, err := migrate.Migrate(name, src)
	if err != nil {
		writeDiagnostics(stderr, err)
		return 2
	}
	if write {
		if name == "<stdin>" {
			fmt.Fprintln(stderr, "belay migrate: -w requires a file path, not stdin")
			return 2
		}
		if res.Changed {
			if err := writeFile(name, res.Source); err != nil {
				fmt.Fprintf(stderr, "belay migrate: %v\n", err)
				return 1
			}
		}
	} else {
		if diff := migrate.UnifiedDiff(name, src, res.Source); diff != "" {
			if _, err := io.WriteString(stdout, diff); err != nil {
				fmt.Fprintf(stderr, "belay migrate: write stdout: %v\n", err)
				return 1
			}
		}
	}
	fmt.Fprintf(stderr, "migrate: %s: %d if/else rewritten, %d dollar escape(s), %d proposed verb(s)\n",
		name, res.Migrated, res.Escapes, len(res.Proposals))
	return 0
}
