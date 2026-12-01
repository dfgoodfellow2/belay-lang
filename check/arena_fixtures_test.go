package check_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/belay-lang/belay/check"
	belayerr "github.com/belay-lang/belay/errors"
)

// arenaExpectation is the sidecar format used by testdata/arena: the tool is
// always `check` today, and expect is "ok" or one E_REGION_* code.
type arenaExpectation struct {
	Tool   string `json:"tool"`
	Expect string `json:"expect"`
}

// TestArenaFixtures walks every committed testdata/arena fixture and pins its
// check verdict from the .belay.expect sidecar. The fixture is content plus an
// explicit expectation; nothing is inferred from the file name.
func TestArenaFixtures(t *testing.T) {
	paths, err := filepath.Glob(filepath.Join("..", "testdata", "arena", "*.belay"))
	if err != nil {
		t.Fatalf("glob arena fixtures: %v", err)
	}
	if len(paths) == 0 {
		t.Fatal("no testdata/arena fixtures found")
	}
	sort.Strings(paths)
	for _, path := range paths {
		path := path
		name := filepath.Base(path)
		t.Run(name, func(t *testing.T) {
			src, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("read %s: %v", name, err)
			}
			side, err := os.ReadFile(path + ".expect")
			if err != nil {
				t.Fatalf("read %s.expect: %v", name, err)
			}
			var exp arenaExpectation
			if err := json.Unmarshal(side, &exp); err != nil {
				t.Fatalf("parse %s.expect: %v", name, err)
			}
			if exp.Tool != "check" {
				t.Fatalf("%s: unsupported tool %q (fixtures are check verdicts)", name, exp.Tool)
			}
			p := check.LoadProject([]check.Source{{Name: name, Src: src}})
			errs := p.AllErrors()
			if exp.Expect == "ok" {
				if len(errs) != 0 {
					t.Fatalf("%s: want a clean check, got %s", name, errs.Error())
				}
				return
			}
			want := belayerr.Code(exp.Expect)
			for _, e := range errs {
				if e.Code == want {
					return
				}
			}
			var got []string
			for _, e := range errs {
				got = append(got, string(e.Code)+": "+e.Msg)
			}
			t.Fatalf("%s: want %s, got [%s]", name, want, strings.Join(got, "; "))
		})
	}
}
