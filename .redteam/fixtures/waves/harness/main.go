// rt05 harness: run the belay checker/CLI paths against spec-review fixtures
// without editing the target. Prints results to stdout.
package main

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/belay-lang/belay/check"
	"github.com/belay-lang/belay/syntax"
)

func run(name string, src string) {
	fmt.Printf("=== %s\n", name)
	f, perr := syntax.Parse(name, []byte(src))
	if perr != nil {
		fmt.Printf("PARSE ERROR: %v\n", perr)
		return
	}
	res := check.Check([]byte(src), f)
	if len(res.Errors) == 0 {
		fmt.Println("OK (no errors)")
		return
	}
	for _, e := range res.Errors {
		fmt.Printf("ERROR %v\n", e.Msg)
		for _, h := range e.Hints {
			fmt.Printf("  hint: %s\n", h)
		}
	}
}

func main() {
	if len(os.Args) < 2 {
		fmt.Println("usage: harness <case>")
		os.Exit(2)
	}
	base := filepath.Dir(os.Args[2])
	_ = base
	switch os.Args[1] {
	case "file":
		b, err := os.ReadFile(os.Args[2])
		if err != nil {
			fmt.Println("read:", err)
			os.Exit(1)
		}
		run(filepath.Base(os.Args[2]), string(b))
	default:
		fmt.Println("unknown case")
		os.Exit(2)
	}
}
