package main

// The RT-1 deployment-side projector. This file is TEST-ONLY and deliberately
// lives outside the kernel: it is the deployment-owned projection generator
// described by the spine design's F2 (projection-by-refold). It reads the
// committed log and re-implements the spine transitions INDEPENDENTLY — it does
// not call interp.RunLoop or any kernel fold — so that the parity test proves
// an opinion over the log agrees with the language's truth. A divergence is
// repaired by discarding and regenerating, never by silently patching the
// report.

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"
	"testing"

	"github.com/belay-lang/belay/check"
	"github.com/belay-lang/belay/interp"
	"github.com/belay-lang/belay/tracepin"
	_ "modernc.org/sqlite"
)

// spineRow is the projector's independent row shape. It matches MasteryRow's
// meaningful fields; the report is denormalized for its consumer.
type spineRow struct {
	student    int64
	skill      int64
	itemCount  int64
	mastery    int64
	band       int64
	intervalMS int64
	dueAt      int64
	surfaced   bool
}

type spineState struct {
	rows          []spineRow
	queue         []spineRow
	surfacedCount int64
}

type reportProjection struct {
	rows        []spineRow
	eventCount  int
	finalDigest string
	finalRender string
}

// the spine's retention ladder, written independently as canonical millis.
var spineLadder = []int64{259200000, 604800000, 1814400000, 5443200000} // 3d, 1w, 3w, 9w

func projectSpineEvents(events []interp.RawLoopEvent) (reportProjection, error) {
	st := spineState{}
	for _, ev := range events {
		if ev.Variant == "Shutdown" {
			continue
		}
		switch ev.Variant {
		case "Judged":
			student := intField(ev.Fields, "student")
			skill := intField(ev.Fields, "skill")
			verdict := intField(ev.Fields, "verdict")
			judgedAt := intField(ev.Fields, "judged_at")
			delta, ok := verdictDelta(verdict)
			if !ok {
				return reportProjection{}, fmt.Errorf("bad verdict %d in the committed log", verdict)
			}
			prior := int64(0)
			exists := false
			for i := range st.rows {
				if st.rows[i].student == student && st.rows[i].skill == skill {
					prior = st.rows[i].mastery
					exists = true
					break
				}
			}
			mastery := clampMastery(prior + delta)
			band := bandFor(mastery)
			interval := spineLadder[band]
			due := judgedAt + interval
			fresh := spineRow{
				student: student, skill: skill, itemCount: 1,
				mastery: mastery, band: band, intervalMS: interval,
				dueAt: due, surfaced: false,
			}
			for i := range st.rows {
				if st.rows[i].student == student && st.rows[i].skill == skill {
					fresh.itemCount = st.rows[i].itemCount + 1
					st.rows[i] = fresh
				}
			}
			if !exists {
				fresh.itemCount = 1
				st.rows = append(st.rows, fresh)
			}
			inQueue := false
			for i := range st.queue {
				if st.queue[i].student == student && st.queue[i].skill == skill {
					inQueue = true
					st.queue[i] = fresh
				}
			}
			if !inQueue {
				if len(st.queue) >= 1024 {
					return reportProjection{}, fmt.Errorf("queue full in the committed log")
				}
				st.queue = append(st.queue, fresh)
			}
			// The row's item count is a report-only derivation; it is not part
			// of MasteryRow, but it is carried through the queue copy too.
			for i := range st.rows {
				if st.rows[i].student == student && st.rows[i].skill == skill {
					st.rows[i].itemCount = fresh.itemCount
				}
			}
			for i := range st.queue {
				if st.queue[i].student == student && st.queue[i].skill == skill {
					st.queue[i].itemCount = fresh.itemCount
				}
			}
		case "Timer":
			now := intField(ev.Fields, "now")
			due := 0
			for i := range st.queue {
				if st.queue[i].dueAt <= now {
					due++
				}
			}
			for i := range st.rows {
				if st.rows[i].dueAt <= now {
					st.rows[i].surfaced = true
				}
			}
			queueNext := make([]spineRow, 0, len(st.queue))
			for _, q := range st.queue {
				if q.dueAt > now {
					queueNext = append(queueNext, q)
				}
			}
			st.queue = queueNext
			st.surfacedCount += int64(due)
		default:
			return reportProjection{}, fmt.Errorf("unknown spine event %q", ev.Variant)
		}
	}

	rows := append([]spineRow(nil), st.rows...)
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].student != rows[j].student {
			return rows[i].student < rows[j].student
		}
		return rows[i].skill < rows[j].skill
	})
	render := renderSpineState(st)
	return reportProjection{
		rows:        rows,
		eventCount:  len(events),
		finalDigest: tracepin.StateDigest(render),
		finalRender: render,
	}, nil
}

func intField(fields map[string]any, name string) int64 {
	switch v := fields[name].(type) {
	case float64:
		return int64(v)
	case int:
		return int64(v)
	case int64:
		return v
	case json.Number:
		n, _ := v.Int64()
		return n
	}
	return 0
}

func verdictDelta(code int64) (int64, bool) {
	switch code {
	case 0:
		return 12, true
	case 1:
		return 6, true
	case 2:
		return 0, true
	}
	return 0, false
}

func clampMastery(n int64) int64 {
	if n < 0 {
		return 0
	}
	if n > 100 {
		return 100
	}
	return n
}

func bandFor(mastery int64) int64 {
	switch {
	case mastery >= 90:
		return 3
	case mastery >= 70:
		return 2
	case mastery >= 40:
		return 1
	default:
		return 0
	}
}

// renderSpineState mirrors the canonical rendering both language tiers use. The
// digest marker is computed over this rendering, so a rendering drift is a
// visible parity failure, not a silent mismatch.
func renderSpineState(st spineState) string {
	return fmt.Sprintf("MasteryState{rows: %s, queue: %s, surfaced_count: %d}",
		renderSpineRows(st.rows), renderSpineRows(st.queue), st.surfacedCount)
}

func renderSpineRows(rows []spineRow) string {
	if len(rows) == 0 {
		return "[]"
	}
	parts := make([]string, len(rows))
	for i, r := range rows {
		parts[i] = fmt.Sprintf("MasteryRow{student: %d, skill: %d, mastery: %d, interval_idx: %d, due_at: %d, surfaced: %t}",
			r.student, r.skill, r.mastery, r.band, r.dueAt, r.surfaced)
	}
	return "[" + strings.Join(parts, ", ") + "]"
}

// writeReportSQLite creates the deployment-owned report database. The report is
// purpose-driven and denormalized: one row per (student, skill) for the report
// consumer, plus the RT-2 marker metadata (log event count + final digest).
func writeReportSQLite(path string, proj reportProjection) error {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return err
	}
	defer db.Close()
	if _, err := db.Exec(`
CREATE TABLE report_mastery (
  student INTEGER NOT NULL,
  skill INTEGER NOT NULL,
  item_count INTEGER NOT NULL,
  mastery INTEGER NOT NULL,
  band INTEGER NOT NULL,
  interval_ms INTEGER NOT NULL,
  due_at INTEGER NOT NULL,
  surfaced INTEGER NOT NULL,
  PRIMARY KEY (student, skill)
);
CREATE TABLE report_meta (
  key TEXT PRIMARY KEY,
  value TEXT NOT NULL
);
CREATE TABLE students (
  id INTEGER PRIMARY KEY,
  owner TEXT NOT NULL,
  school TEXT NOT NULL,
  fields TEXT NOT NULL
);`); err != nil {
		return err
	}
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	for _, r := range proj.rows {
		if _, err := tx.Exec(`INSERT INTO report_mastery
(student, skill, item_count, mastery, band, interval_ms, due_at, surfaced)
VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
			r.student, r.skill, r.itemCount, r.mastery, r.band, r.intervalMS, r.dueAt, boolInt(r.surfaced)); err != nil {
			tx.Rollback()
			return err
		}
		fields, _ := json.Marshal(map[string]any{
			"student":     map[string]any{"i": r.student},
			"skill":       map[string]any{"i": r.skill},
			"item_count":  map[string]any{"i": r.itemCount},
			"mastery":     map[string]any{"i": r.mastery},
			"band":        map[string]any{"i": r.band},
			"interval_ms": map[string]any{"i": r.intervalMS},
			"due_at":      map[string]any{"i": r.dueAt},
			"surfaced":    map[string]any{"b": r.surfaced},
		})
		// The adapter table is the deployment-side mapping the existing
		// go.sqlite foreign already reads (id, owner, school, fields JSON). It
		// carries the report columns under the field names the fixture maps;
		// no kernel change is needed to read it.
		if _, err := tx.Exec(`INSERT INTO students (id, owner, school, fields) VALUES (?, ?, ?, ?)`,
			r.student, fmt.Sprintf("s%d", r.student), "sch1", string(fields)); err != nil {
			tx.Rollback()
			return err
		}
	}
	for k, v := range map[string]string{
		"log_event_count": fmt.Sprintf("%d", proj.eventCount),
		"final_digest":    proj.finalDigest,
		"source":          "apsis_spine.trace.jsonl",
	} {
		if _, err := tx.Exec(`INSERT INTO report_meta (key, value) VALUES (?, ?)`, k, v); err != nil {
			tx.Rollback()
			return err
		}
	}
	return tx.Commit()
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func readReportRows(path string) ([]spineRow, map[string]string, error) {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, nil, err
	}
	defer db.Close()
	rows, err := db.Query(`SELECT student, skill, item_count, mastery, band, interval_ms, due_at, surfaced
FROM report_mastery ORDER BY student, skill`)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	var out []spineRow
	for rows.Next() {
		var r spineRow
		var surfaced int
		if err := rows.Scan(&r.student, &r.skill, &r.itemCount, &r.mastery, &r.band, &r.intervalMS, &r.dueAt, &surfaced); err != nil {
			return nil, nil, err
		}
		r.surfaced = surfaced != 0
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	meta := map[string]string{}
	mrows, err := db.Query(`SELECT key, value FROM report_meta`)
	if err != nil {
		return nil, nil, err
	}
	defer mrows.Close()
	for mrows.Next() {
		var k, v string
		if err := mrows.Scan(&k, &v); err != nil {
			return nil, nil, err
		}
		meta[k] = v
	}
	return out, meta, mrows.Err()
}

// verifyProjectionParity is the acceptance check. It compares the persisted
// report rows against the projector's own fold and returns the first difference
// with the honest recovery ("discard and regenerate"). It never repairs.
func verifyProjectionParity(path string, proj reportProjection) error {
	rows, meta, err := readReportRows(path)
	if err != nil {
		return err
	}
	if len(rows) != len(proj.rows) {
		return fmt.Errorf("projection has %d rows, fold has %d; discard and regenerate the report", len(rows), len(proj.rows))
	}
	for i := range rows {
		if rows[i] != proj.rows[i] {
			return fmt.Errorf("projection row %d diverges: report %+v, fold %+v; discard and regenerate the report",
				i, rows[i], proj.rows[i])
		}
	}
	if meta["log_event_count"] != fmt.Sprintf("%d", proj.eventCount) {
		return fmt.Errorf("freshness marker count = %q, want %d; discard and regenerate the report",
			meta["log_event_count"], proj.eventCount)
	}
	if meta["final_digest"] != proj.finalDigest {
		return fmt.Errorf("freshness marker digest = %q, want %q; discard and regenerate the report",
			meta["final_digest"], proj.finalDigest)
	}
	return nil
}

// loadSpineTruth runs the language's own fold over the committed log. It is
// used only on the test's truth side; the projector above never calls it.
func loadSpineTruth(t *testing.T, tracePath, sourcePath string) (reportProjection, interp.LoopOutcome) {
	t.Helper()
	src, err := os.ReadFile(sourcePath)
	if err != nil {
		t.Fatalf("read spine source: %v", err)
	}
	project := check.LoadProject([]check.Source{{Name: sourcePath, Src: src}})
	if errs := project.AllErrors(); len(errs) > 0 {
		t.Fatalf("spine check: %v", errs)
	}
	prog, lerr := interp.LoadProgram(project.Program)
	if lerr != nil {
		t.Fatalf("spine load: %v", lerr)
	}
	if len(prog.Runloops) != 1 {
		t.Fatalf("spine runloops = %d, want 1", len(prog.Runloops))
	}
	events, eerr := readRunloopEvents(tracePath, prog.Runloops[0])
	if eerr != nil {
		t.Fatalf("spine trace: %v", eerr)
	}
	in := interp.New(prog, interp.NewGym(1, os.Stdout), interp.Options{})
	out, rerr := in.RunLoop(prog, prog.Runloops[0], events)
	if rerr != nil {
		t.Fatalf("spine fold: %v", rerr)
	}
	appEvents := make([]interp.RawLoopEvent, 0, len(events))
	for _, ev := range events {
		if ev.Variant != "Shutdown" {
			appEvents = append(appEvents, ev)
		}
	}
	proj, perr := projectSpineEvents(appEvents)
	if perr != nil {
		t.Fatalf("project: %v", perr)
	}
	return proj, out
}
