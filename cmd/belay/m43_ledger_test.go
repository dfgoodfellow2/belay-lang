package main

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

// TestM43RetractionLedgerIsStructurallyPinned pins the P3 soundness-retraction
// ledger in docs/GRAMMAR.md by STRUCTURE, not by prose (D2). Prose churns and
// broke the old golden-text pinning; this test instead requires, for every
// entry, an id (M<n>), the retracted claim, the replacement rule, why the old
// green was unsound, and its pins — and asserts the exact set of entry ids.
//
// APPEND-ONLY / P3 EVENT: the pinned id set in `want` NEVER SHRINKS. The set
// below is the current ledger. Adding a retraction means adding its id here;
// REMOVING an entry means editing this list, and that edit is itself a P3
// event — a retraction of the ledger — which must ship with its own entry in
// the ledger (and therefore with its own id here). The ledger is load-bearing:
// the corpus considers it on every `belay test`.
func TestM43RetractionLedgerIsStructurallyPinned(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "docs", "GRAMMAR.md"))
	if err != nil {
		t.Fatalf("read docs/GRAMMAR.md: %v", err)
	}
	entries := parseRetractionLedger(t, string(data))
	if len(entries) == 0 {
		t.Fatal("no retraction entries parsed; the ledger section moved or lost its shape")
	}

	got := make([]string, 0, len(entries))
	for _, e := range entries {
		if e.ID == "" {
			t.Errorf("entry %q has no M-number id", e.Title)
		}
		for _, field := range []struct {
			name string
			text string
		}{
			{"retracted claim", e.Retracted},
			{"replacement rule", e.Replacement},
			{"why the old green was unsound", e.WhyUnsound},
			{"pins", e.Pins},
		} {
			if strings.TrimSpace(field.text) == "" {
				t.Errorf("%s (%s) has no %s", e.ID, e.Title, field.name)
			}
		}
		got = append(got, e.ID)
	}

	want := []string{"M22", "M26", "M34"}
	sort.Strings(got)
	sortedWant := append([]string(nil), want...)
	sort.Strings(sortedWant)
	if strings.Join(got, ",") != strings.Join(sortedWant, ",") {
		t.Fatalf("ledger entry ids = %v, want exactly %v\n"+
			"the ledger is append-only: add a new id to the pinned set; "+
			"removing one is a P3 event that needs its own entry", got, sortedWant)
	}
}

// retractionEntry is one structurally parsed ledger entry. Only the fields the
// pin requires are carried; the prose in them is free to change.
type retractionEntry struct {
	ID          string
	Title       string
	Retracted   string
	Replacement string
	WhyUnsound  string
	Pins        string
}

// parseRetractionLedger extracts the entries under "### Soundness retractions
// (P3)" up to the next heading. An entry starts at `**M<n> — <title>.**`; its
// labeled fields are `*Retracted:*`, `*Replacement:*`,
// `*Why the old green was unsound:*`, and `*Pins:*`. Missing fields are left
// empty for the caller to report.
func parseRetractionLedger(t *testing.T, doc string) []retractionEntry {
	t.Helper()
	lines := strings.Split(doc, "\n")
	start := -1
	for i, line := range lines {
		if strings.TrimSpace(line) == "### Soundness retractions (P3)" {
			start = i
			break
		}
	}
	if start < 0 {
		t.Fatal(`docs/GRAMMAR.md has no "### Soundness retractions (P3)" section`)
	}
	end := len(lines)
	for i := start + 1; i < len(lines); i++ {
		if strings.HasPrefix(lines[i], "## ") || strings.HasPrefix(lines[i], "### ") {
			end = i
			break
		}
	}

	header := regexp.MustCompile(`^\*\*(M[0-9]+) — (.*)\*\*$`)
	field := regexp.MustCompile(`(?m)^\*([^*\n]+):\*`)

	type block struct {
		id    string
		title string
		body  strings.Builder
	}
	var blocks []*block
	for _, line := range lines[start:end] {
		if m := header.FindStringSubmatch(line); m != nil {
			blocks = append(blocks, &block{id: m[1], title: strings.TrimSpace(m[2])})
			continue
		}
		if len(blocks) > 0 {
			blocks[len(blocks)-1].body.WriteString(line)
			blocks[len(blocks)-1].body.WriteByte('\n')
		}
	}

	entries := make([]retractionEntry, 0, len(blocks))
	for _, b := range blocks {
		text := b.body.String()
		locs := field.FindAllStringSubmatchIndex(text, -1)
		fields := make(map[string]string, len(locs))
		for i, loc := range locs {
			label := text[loc[2]:loc[3]]
			bodyStart := loc[1]
			bodyEnd := len(text)
			if i+1 < len(locs) {
				bodyEnd = locs[i+1][0]
			}
			fields[label] = strings.TrimSpace(text[bodyStart:bodyEnd])
		}
		entries = append(entries, retractionEntry{
			ID:          b.id,
			Title:       b.title,
			Retracted:   fields["Retracted"],
			Replacement: fields["Replacement"],
			WhyUnsound:  fields["Why the old green was unsound"],
			Pins:        fields["Pins"],
		})
	}
	return entries
}
