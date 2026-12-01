package backend

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/belay-lang/belay/interp"
)

var updateGolden = flag.Bool("update", false, "rewrite golden C emission files")

// differentialFixtures are the programs compared against the interpreter.
// M36a: identity-bound programs (any Db capability without a Principal) are
// interpreter-only; the C backend refuses them with E_BUILD. The db fixtures
// are exercised by `belay run` and the refusal test instead of this matrix.
var differentialFixtures = []string{
	"unit_and_audit.belay",
	"branches_statements.belay",
	"dispatch_partition.belay",
	"dispatch_expr.belay",
	"strings.belay",
	"strings_order.belay",
	"generics.belay",
	"divmod.belay",
	"records.belay",
	"records_runtime_check.belay",
	"collections.belay",
	"result.belay",
	"arena_copy.belay",
	"arena_alloc.belay",
	"arena_preamble.belay",
	"arena_containers.belay",
}

// TestDifferential is the headline M5b promise: for each fixture and seed,
// `belay run` and the compiled C binary produce byte-identical stdout.
func TestDifferential(t *testing.T) {
	requireCC(t)
	seeds := []int64{1, 42}
	for _, name := range differentialFixtures {
		srcBytes, err := os.ReadFile(filepath.Join("testdata", "differential", name))
		if err != nil {
			t.Fatalf("read fixture %s: %v", name, err)
		}
		src := string(srcBytes)
		for _, seed := range seeds {
			t.Run(fmt.Sprintf("%s/seed=%d", strings.TrimSuffix(name, ".belay"), seed), func(t *testing.T) {
				want := runInterpreted(t, src, seed)
				got := runCompiled(t, src, seed)
				if got != want {
					t.Fatalf("output diverged:\n--- interpreted ---\n%s\n--- compiled ---\n%s", want, got)
				}
			})
		}
	}
}

// TestScratchDBParity checks the row generator directly: the Go ScratchDb and
// the compiled binary's splitmix64 rows are identical for the same seed.
func TestScratchDBParity(t *testing.T) {
	t.Skip("identity-bound programs are interpreter-only at M36a (the C backend refuses a Principal)")
	requireCC(t)
	src := `fn main(db: DbCapability, out: PrintCapability) -> Int
{
  let rows = db.rows()
  let _ = out.print(rows)
  db.count()
}
`
	for _, seed := range []int64{1, 7, 42, -3} {
		db := interp.NewScratchDB(seed)
		rows := make(interp.ListValue, 0, db.Count())
		for id := int64(1); id <= db.Count(); id++ {
			row, ok := db.Row(id)
			if !ok {
				t.Fatalf("seed %d: row %d missing", seed, id)
			}
			rows = append(rows, row)
		}
		want := fmt.Sprintf("%s\n%d\n", interp.Render(rows), db.Count())
		got := runCompiled(t, src, seed)
		if got != want {
			t.Fatalf("seed %d: ScratchDb rows diverged:\nwant:\n%s\ngot:\n%s", seed, want, got)
		}
	}
}

// goldenCases are small programs with byte-exact expected C output. The C is
// intentionally readable: it is the audit surface for the lowering.
var goldenCases = []string{"hello", "fields", "arithmetic", "strings", "interp"}

func TestGoldenC(t *testing.T) {
	for _, name := range goldenCases {
		t.Run(name, func(t *testing.T) {
			src, err := os.ReadFile(filepath.Join("testdata", "golden", name+".belay"))
			if err != nil {
				t.Fatalf("read source: %v", err)
			}
			got := emitProgram(t, string(src), 5)
			golden := filepath.Join("testdata", "golden", name+".c")
			if *updateGolden {
				if err := os.WriteFile(golden, []byte(got), 0o644); err != nil {
					t.Fatalf("write golden: %v", err)
				}
				return
			}
			want, err := os.ReadFile(golden)
			if err != nil {
				t.Fatalf("read golden (run with -update to create): %v", err)
			}
			if got != string(want) {
				t.Fatalf("emitted C differs from golden %s:\n--- got ---\n%s\n--- want ---\n%s", golden, got, want)
			}
		})
	}
}

// TestBuildNoCCDegrades exercises the missing-compiler path by emptying PATH:
// Build must report ErrNoCC, never a fabricated program error.
func TestBuildNoCCDegrades(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	if _, ok := FindCC(); ok {
		t.Fatal("FindCC found a compiler on an empty PATH")
	}
	err := Build("int main(void){return 0;}", filepath.Join(t.TempDir(), "x"))
	if err != ErrNoCC {
		t.Fatalf("Build without a compiler = %v, want ErrNoCC", err)
	}
}
