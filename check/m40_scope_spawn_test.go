package check_test

import (
	"strings"
	"testing"

	belayerr "github.com/belay-lang/belay/errors"
)

// TestR6ScopeSpawnEscapeIsRejected is the M40/F1 checker regression: a
// `DbScope` may not be a spawn argument. Spawning copies the value into a
// concurrent lifetime that can outlive the request; the type-level doors
// already refuse returns and record fields, and spawn must refuse too. The
// task parameter being the same scope is irrelevant -- sameness is not
// lifetime safety.
func TestR6ScopeSpawnEscapeIsRejected(t *testing.T) {
	src := `role Student
scope Student(id: Int) for Student

fn worker(s: DbScope<Student>) -> Int
{
  s.count()
}

fn main(p: Principal<Student>, db: DbRead, spawner: SpawnCapability) -> TaskStatus
{
  let s = db.scoped(p)
  let t: task = spawner.spawn("worker", s)
  spawner.poll(t)
}
`
	res := checkSource(t, src)
	errs := errorsWithCode(res.Errors, belayerr.EScope)
	if len(errs) != 1 {
		t.Fatalf("spawn-escape E_SCOPE = %d, want 1: %v", len(errs), res.Errors)
	}
	joined := errs[0].Msg + "\n" + strings.Join(errs[0].Hints, "\n")
	for _, want := range []string{"spawn argument", "R6 rule 5", "Principal", "db.scoped(p)"} {
		if !strings.Contains(joined, want) {
			t.Errorf("diagnostic missing %q:\n%s", want, joined)
		}
	}
}

// TestR6ScopeSpawnPrincipalIsClean is the F1 positive control: the task takes
// the Principal and the raw capability, and derives `db.scoped(p)` inside its
// own body. That is the legal shape the reject diagnostic prescribes, so the
// gate must not over-reject it.
func TestR6ScopeSpawnPrincipalIsClean(t *testing.T) {
	src := `role Student
scope Student(id: Int) for Student

fn worker(p: Principal<Student>, db: DbRead) -> Int
{
  let s = db.scoped(p)
  s.count()
}

fn main(p: Principal<Student>, db: DbRead, spawner: SpawnCapability) -> TaskStatus
{
  let t: task = spawner.spawn("worker", p, db)
  spawner.poll(t)
}
`
	if res := checkSource(t, src); len(res.Errors) != 0 {
		t.Fatalf("compliant spawn shape errors = %v, want none", res.Errors)
	}
}
