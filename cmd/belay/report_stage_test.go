package main

// RT-3 end-to-end: log -> fold -> projection -> typed read -> report. The
// generated report sqlite is read through the unchanged go.sqlite foreign and
// the db verbs; the route maps the opaque Row to the typed StudentReport. This
// is the lessons-list acceptance #5: the projection is consumed with NO kernel
// change, and the identity boundary is the live principal plus an explicit role
// check (a receipt is not a boundary).

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/belay-lang/belay/check"
	"github.com/belay-lang/belay/interp"
)

func TestReportStageReadsGeneratedProjection(t *testing.T) {
	tracePath := fixture("apsis_spine.trace.jsonl")
	spineSource := fixture("apsis_spine.belay")
	proj, _ := loadSpineTruth(t, tracePath, spineSource)

	src, err := os.ReadFile(fixture(filepath.Join("redteam", "report_stage", "src", "report_stage.belay")))
	if err != nil {
		t.Fatalf("read report_stage fixture: %v", err)
	}
	program, root := writeDBRepo(t, "report_stage.belay", string(src), "--as")
	dbPath := filepath.Join(t.TempDir(), "report.sqlite")
	if err := writeReportSQLite(dbPath, proj); err != nil {
		t.Fatalf("write projection sqlite: %v", err)
	}
	bin := belayDBBinary(t)
	// Sealed-at-rest I6: the mapped child seals its fields blob by default,
	// so the harness unlocks the store headlessly (--secrets-key-file); the
	// seal key `db.key` auto-generates into the EMPTY store on this first
	// sealed use (§9.2.1, the postgres.dsn pattern).
	keyFile := dbSealStore(t, root)

	runStage := func(as string, id string) (int, string, string) {
		return runCLI(t, "",
			"run", "--as", as,
			"--foreign", "go.sqlite="+bin,
			"--db-path", dbPath,
			"--secrets-key-file", keyFile,
			"--route", "GET /report/:id", "--param", "id="+id,
			program)
	}

	// Student s1 reads its own projected row. Every value is the fold's value.
	code, stdout, stderr := runStage("student", "1")
	if code != 0 {
		t.Fatalf("student report exit = %d, want 0 (stdout %q stderr %q)", code, stdout, stderr)
	}
	want := "StudentReport{student: 1, skill: 1, item_count: 8, mastery: 96, band: 3, interval_ms: 5443200000, due_at: 5443207000, surfaced: true}"
	if !strings.Contains(stdout, want) {
		t.Fatalf("student report = %q, want the projected row %q", stdout, want)
	}
	row := proj.rows[0]
	if row.student != 1 || row.mastery != 96 || row.band != 3 || row.dueAt != 5443207000 || !row.surfaced {
		t.Fatalf("projector row = %+v, want the fold's student-1 row", row)
	}

	// Teacher t1 reads the same row through the org scope.
	code, stdout, stderr = runStage("teacher", "1")
	if code != 0 {
		t.Fatalf("teacher report exit = %d, want 0 (stdout %q stderr %q)", code, stdout, stderr)
	}
	if !strings.Contains(stdout, want) {
		t.Fatalf("teacher report = %q, want the projected row", stdout)
	}

	// Admin is outside the route's allowed roles: the explicit check refuses
	// before any db read (a receipt is not a boundary). The CLI's non-Reply
	// error mapping would turn a typed err into a 500, so the route verdict is
	// asserted at the interpreter boundary where the value is exact.
	sourcePath := fixture(filepath.Join("redteam", "report_stage", "src", "report_stage.belay"))
	project := check.LoadProjectWithOptions([]check.Source{{Name: sourcePath, Src: mustRead(t, sourcePath)}},
		check.ProjectOptions{AuditAnchor: sourcePath})
	if errs := project.AllErrors(); len(errs) > 0 {
		t.Fatalf("report_stage check: %v", errs)
	}
	prog, lerr := interp.LoadProgram(project.Program)
	if lerr != nil {
		t.Fatalf("report_stage load: %v", lerr)
	}
	gym := interp.NewGym(1, io.Discard)
	gym.SetAsRole("Admin", "a1")
	in := interp.New(prog, gym, interp.Options{})
	v, rerr := in.RunRouteAuthJSON("GET", "/report/:id", map[string]string{"id": "1"}, nil, nil)
	if rerr != nil {
		t.Fatalf("admin route: %v", rerr)
	}
	if got := interp.Render(v); got != "Result.err(ReportError.Forbidden)" {
		t.Fatalf("admin route verdict = %q, want the explicit Forbidden", got)
	}
}

func mustRead(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return data
}
