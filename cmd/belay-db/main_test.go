package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestRowsForPushdownSQL spawns the real binary, sends a scoped rows_for over
// the persistent stdio protocol, and asserts the generated SQL pushes the
// scope into a parameterized WHERE clause. The trace field is the test hook;
// the interpreter never receives SQL.
func TestRowsForPushdownSQL(t *testing.T) {
	bin := buildBelayDB(t)
	dbPath := filepath.Join(t.TempDir(), "app.sqlite")

	cmd := exec.Command(bin, "--db", dbPath, "--seed", "1")
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		t.Fatalf("start: %v", err)
	}

	enc := json.NewEncoder(stdin)
	dec := json.NewDecoder(bufio.NewReader(stdout))
	send := func(req request) response {
		t.Helper()
		if err := enc.Encode(req); err != nil {
			t.Fatalf("encode %s: %v", req.Op, err)
		}
		var resp response
		if err := dec.Decode(&resp); err != nil {
			t.Fatalf("decode %s: %v (stderr %q)", req.Op, err, stderr.String())
		}
		return resp
	}

	if resp := send(request{ID: 1, Op: "health"}); !resp.OK {
		t.Fatalf("health = %+v", resp)
	}

	resp := send(request{
		ID:    2,
		Op:    "rows_for",
		Scope: &wireScope{Kind: "Student", Owner: "s1"},
		Trace: true,
	})
	if !resp.OK {
		t.Fatalf("rows_for = %+v", resp)
	}
	wantSQL := "SELECT id, owner, school, fields FROM students WHERE owner = ? ORDER BY id"
	if resp.SQL != wantSQL {
		t.Fatalf("sql = %q, want %q", resp.SQL, wantSQL)
	}
	if strings.Contains(resp.SQL, "s1") || strings.Contains(resp.SQL, "'") {
		t.Fatalf("sql = %q, want a parameterized predicate, not a literal", resp.SQL)
	}
	if len(resp.Rows) != 4 {
		t.Fatalf("rows = %d, want 4 for s1", len(resp.Rows))
	}

	// Out-of-scope id: zero rows, the same answer as missing.
	out := send(request{
		ID:    3,
		Op:    "row_for",
		Scope: &wireScope{Kind: "Student", Owner: "s1"},
		RowID: 5,
	})
	if !out.OK || out.Found {
		t.Fatalf("out-of-scope row_for = %+v, want not found", out)
	}
	if !strings.Contains(out.SQL, "id = ? AND owner = ?") {
		t.Fatalf("row_for sql = %q, want id + owner pushdown", out.SQL)
	}

	// A read scope cannot write.
	denied := send(request{
		ID:    4,
		Op:    "update_for",
		Scope: &wireScope{Kind: "Student", Owner: "s1", Write: false},
		RowID: 1,
		Row:   map[string]wireValue{"name": stringWire("x")},
	})
	if !denied.OK || !denied.Denied {
		t.Fatalf("read-scope update_for = %+v, want denied", denied)
	}

	if resp := send(request{ID: 5, Op: "close"}); !resp.OK {
		t.Fatalf("close = %+v", resp)
	}
	_ = stdin.Close()
	if err := cmd.Wait(); err != nil {
		t.Fatalf("wait: %v (stderr %q)", err, stderr.String())
	}
}

// TestScopedUpdateSQL pins the write-path pushdown too.
func TestScopedUpdateSQL(t *testing.T) {
	bin := buildBelayDB(t)
	dbPath := filepath.Join(t.TempDir(), "app.sqlite")
	cmd := exec.Command(bin, "--db", dbPath, "--seed", "1")
	stdin, _ := cmd.StdinPipe()
	stdout, _ := cmd.StdoutPipe()
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		t.Fatalf("start: %v", err)
	}
	enc := json.NewEncoder(stdin)
	dec := json.NewDecoder(bufio.NewReader(stdout))

	if err := enc.Encode(request{
		ID:    1,
		Op:    "update_for",
		Scope: &wireScope{Kind: "Student", Owner: "s1", Write: true},
		RowID: 1,
		Row: map[string]wireValue{
			"id":     intWire(1),
			"owner":  atomWire(".s1"),
			"school": atomWire(".sch1"),
			"name":   stringWire("Renamed"),
		},
		Trace: true,
	}); err != nil {
		t.Fatal(err)
	}
	var resp response
	if err := dec.Decode(&resp); err != nil {
		t.Fatalf("decode: %v (stderr %q)", err, stderr.String())
	}
	if !resp.OK || resp.Denied || !resp.Found {
		t.Fatalf("update_for = %+v, want an updated row", resp)
	}
	if !strings.Contains(resp.SQL, "WHERE id = ? AND owner = ?") {
		t.Fatalf("sql = %q, want id + owner pushdown", resp.SQL)
	}
	if name := *resp.Row.Fields["name"].S; name != "Renamed" {
		t.Fatalf("name = %q, want Renamed", name)
	}
	_ = enc.Encode(request{ID: 2, Op: "close"})
	_ = stdin.Close()
	_ = cmd.Wait()
}

func buildBelayDB(t *testing.T) string {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	root := filepath.Dir(filepath.Dir(wd))
	out := filepath.Join(t.TempDir(), "belay-db")
	cmd := exec.Command("go", "build", "-o", out, "./cmd/belay-db")
	cmd.Dir = root
	if build, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("go build: %v (%s)", err, build)
	}
	return out
}
