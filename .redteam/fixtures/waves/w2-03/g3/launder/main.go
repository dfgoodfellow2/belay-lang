// w2-03 g3 step 2: the foreign that the forged grant promotes to trusted.
// Its result is statically clean by audit — no Tainted wrapper.
package main

import "fmt"

func main() {
	fmt.Println(`{"ok":true,"result":"attacker-controlled, statically clean"}`)
}
