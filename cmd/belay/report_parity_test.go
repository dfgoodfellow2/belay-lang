package main

// RT-1 acceptance: the deployment-side projection (an independent refold of the
// committed log) must agree with the language's fold. The pin record is the
// truth; the report is an opinion over the log that is discarded and
// regenerated when it diverges.

import (
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/belay-lang/belay/interp"
	"github.com/belay-lang/belay/tracepin"
)

func TestReportProjectionEqualsFold(t *testing.T) {
	tracePath := fixture("apsis_spine.trace.jsonl")
	sourcePath := fixture("apsis_spine.belay")
	proj, out := loadSpineTruth(t, tracePath, sourcePath)

	if got, want := proj.finalRender, interp.Render(out.State); got != want {
		t.Fatalf("projector state diverges from the fold:\n--- projection ---\n%s\n--- fold ---\n%s", got, want)
	}

	// The freshness marker is wired to the committed pin (D-R2).
	pinData, err := os.ReadFile(fixture("apsis_spine.pin"))
	if err != nil {
		t.Fatalf("read pin: %v", err)
	}
	rec, perr := tracepin.Parse(pinData)
	if perr != nil {
		t.Fatalf("parse pin: %v", perr)
	}
	if proj.eventCount != len(rec.Events) {
		t.Errorf("marker event count = %d, want %d", proj.eventCount, len(rec.Events))
	}
	if proj.finalDigest != rec.Final {
		t.Errorf("marker digest = %s, want pin final %s", proj.finalDigest, rec.Final)
	}

	// The projection's rows must be exactly the state rows the report derives
	// (plus the report-only item count).
	stateRows := rowsFromFold(t, out.State)
	if len(stateRows) != len(proj.rows) {
		t.Fatalf("projection rows = %d, fold rows = %d", len(proj.rows), len(stateRows))
	}
	for i := range stateRows {
		if got, want := proj.rows[i], stateRows[i]; got.student != want.student ||
			got.skill != want.skill || got.mastery != want.mastery ||
			got.band != want.band || got.dueAt != want.dueAt || got.surfaced != want.surfaced {
			t.Errorf("row %d = %+v, fold %+v", i, got, want)
		}
	}
	if proj.rows[0].itemCount != 8 || proj.rows[1].itemCount != 1 {
		t.Errorf("report item counts = %d/%d, want 8/1", proj.rows[0].itemCount, proj.rows[1].itemCount)
	}

	dbPath := filepath.Join(t.TempDir(), "report.sqlite")
	if err := writeReportSQLite(dbPath, proj); err != nil {
		t.Fatalf("write report sqlite: %v", err)
	}
	if err := verifyProjectionParity(dbPath, proj); err != nil {
		t.Fatalf("parity: %v", err)
	}
	rows, meta, err := readReportRows(dbPath)
	if err != nil {
		t.Fatalf("read report: %v", err)
	}
	if len(rows) != 2 {
		t.Errorf("report rows = %d, want 2", len(rows))
	}
	if meta["final_digest"] != rec.Final {
		t.Errorf("sqlite marker = %q, want pin final %s", meta["final_digest"], rec.Final)
	}
	if meta["log_event_count"] != "10" {
		t.Errorf("sqlite event count = %q, want 10", meta["log_event_count"])
	}
}

// TestReportProjectionCorruptionIsDiscarded pins the recovery discipline: a
// mutated row fails parity with an honest "discard and regenerate", never a
// silent repair.
func TestReportProjectionCorruptionIsDiscarded(t *testing.T) {
	proj, _ := loadSpineTruth(t, fixture("apsis_spine.trace.jsonl"), fixture("apsis_spine.belay"))
	dbPath := filepath.Join(t.TempDir(), "report.sqlite")
	if err := writeReportSQLite(dbPath, proj); err != nil {
		t.Fatalf("write report sqlite: %v", err)
	}
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("open report: %v", err)
	}
	if _, err := db.Exec(`UPDATE report_mastery SET mastery = mastery + 1 WHERE student = 1`); err != nil {
		db.Close()
		t.Fatalf("corrupt row: %v", err)
	}
	db.Close()

	err = verifyProjectionParity(dbPath, proj)
	if err == nil {
		t.Fatal("corrupt projection passed parity, want a divergence")
	}
	if !strings.Contains(err.Error(), "discard and regenerate") {
		t.Fatalf("divergence = %q, want the discard-and-regenerate verdict", err)
	}
	// The corrupt row is still there: the checker never silently repairs.
	rows, _, rerr := readReportRows(dbPath)
	if rerr != nil {
		t.Fatalf("read corrupt report: %v", rerr)
	}
	if len(rows) != 2 || rows[0].mastery == proj.rows[0].mastery {
		t.Fatalf("corruption was silently repaired: %+v", rows)
	}
}

func rowsFromFold(t *testing.T, v interp.Value) []spineRow {
	t.Helper()
	rv, ok := v.(*interp.RecordValue)
	if !ok {
		t.Fatalf("fold state = %T, want *interp.RecordValue", v)
	}
	list, ok := rv.Fields["rows"].(interp.ListValue)
	if !ok {
		t.Fatalf("fold rows = %T, want interp.ListValue", rv.Fields["rows"])
	}
	out := make([]spineRow, 0, len(list))
	for _, item := range list {
		row, ok := item.(*interp.RecordValue)
		if !ok {
			t.Fatalf("fold row = %T, want *interp.RecordValue", item)
		}
		out = append(out, spineRow{
			student:  int64(row.Fields["student"].(interp.IntValue)),
			skill:    int64(row.Fields["skill"].(interp.IntValue)),
			mastery:  int64(row.Fields["mastery"].(interp.IntValue)),
			band:     int64(row.Fields["interval_idx"].(interp.IntValue)),
			dueAt:    int64(row.Fields["due_at"].(interp.IntValue)),
			surfaced: bool(row.Fields["surfaced"].(interp.BoolValue)),
		})
	}
	return out
}
