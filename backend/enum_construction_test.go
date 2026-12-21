package backend

// C-parity increment 3a: the enumConstruction fix. Before it, the compiled
// emitter's enumConstruction handled exactly ONE positional argument — the
// named-argument spelling (`Reply.created(value: v, location: "/made/1")`)
// and every multi-payload positional spelling lowered payloadless, so
// Reply.created answered the coarse 500 where the interpreter answers
// 201 + Location. These pins cover both halves:
//
//   - created: the named-arg Reply.created route lowers both payloads and the
//     compiled serve door answers 201 + Location with the JSON body — the
//     wire the parity harness's reply-created cell diffs;
//   - multipay: positional and named multi-payload constructions, their
//     canonical render, equality, and payload-by-index dispatch binding are
//     byte-identical with the interpreter (runInterpreted/runCompiled).

import (
	"strings"
	"testing"
)

// enumCreatedProgram is the named-argument Reply.created shape: both payloads
// spelled by declared name, exactly the spelling that dropped to payloadless
// before the fix.
const enumCreatedProgram = `module enum_created exposing ()

enum ParityErr {
  bad
}

type Health {
  status: String
}

route GET /created public () -> Reply<Health, ParityErr>
{
  Reply.created(value: Health(status: "made"), location: "/made/1")
}
`

// TestEnumConstructionNamedArgCreatedServes drives the named-arg Reply.created
// route through the compiled serve door and pins the wire: 201, the Location
// header, the JSON body, the nosniff belt. The body bytes match the
// interpreter's writeRouteResult 201 shape (RenderJSON + the Fprintln
// newline).
func TestEnumConstructionNamedArgCreatedServes(t *testing.T) {
	requireCC(t)
	csrc, err := emitRouteOnly(t, enumCreatedProgram)
	if err != nil {
		t.Fatalf("emit created route: %v", err)
	}
	addr, stderr := startParityCompiledServe(t, csrc, "enum_created_serve", t.TempDir())
	if !strings.Contains(stderr.String(), "serve: listening on http://") {
		t.Fatalf("compiled door announced no listening line:\n%s", stderr.String())
	}
	raw := parityExchange(t, addr, parityRequest("/created", ""))
	wire := string(raw)
	for _, want := range []string{
		"HTTP/1.1 201 Created\r\n",
		"Location: /made/1\r\n",
		"Content-Type: application/json\r\n",
		"X-Content-Type-Options: nosniff\r\n",
		`{"status":"made"}` + "\n",
	} {
		if !strings.Contains(wire, want) {
			t.Fatalf("compiled 201 wire missing %q:\n%s", want, wire)
		}
	}
	// The payloadless bug answered the coarse 500; its error shape must not
	// appear.
	if strings.Contains(wire, `"status":500`) || strings.Contains(wire, "HTTP/1.1 500") {
		t.Fatalf("compiled door answered the coarse 500 for a named-arg Reply.created:\n%s", wire)
	}
}

// enumMultiPayloadProgram is the multi-payload differential: positional and
// named constructions, canonical render (both payloads), equality (both
// payloads), and dispatch binding each payload by index. Interpreted and
// compiled output must be byte-identical.
const enumMultiPayloadProgram = `module multipay exposing ()

enum Receipt {
  made(value: Int, tag: String)
}

fn main(out: PrintCapability) -> Int
{
  let pos = Receipt.made(7, "pos")
  let named = Receipt.made(value: 9, tag: "named")
  let _ = out.print(pos)
  let _ = out.print(named)
  let _ = out.print(pos == Receipt.made(7, "pos"))
  let _ = out.print(pos == named)
  let _ = out.print(pos == Receipt.made(7, "other"))
  dispatch pos on Receipt {
    when made(v, t) {
      let _ = out.print(v)
      let _ = out.print(t)
    }
  }
  dispatch named on Receipt {
    when made(v, t) {
      let _ = out.print(v + v)
      let _ = out.print(t)
    }
  }
  0
}
`

// TestEnumConstructionMultiPayloadDifferential pins the whole multi-payload
// surface through both doors: construction (positional and named), canonical
// render with every payload, equality over every payload, and dispatch
// binding payloads by index — byte-identical.
func TestEnumConstructionMultiPayloadDifferential(t *testing.T) {
	requireCC(t)
	for _, seed := range []int64{1, 42} {
		want := runInterpreted(t, enumMultiPayloadProgram, seed)
		got := runCompiled(t, enumMultiPayloadProgram, seed)
		if got != want {
			t.Fatalf("multi-payload output diverged (seed %d):\n--- interpreted ---\n%s\n--- compiled ---\n%s", seed, want, got)
		}
		for _, want := range []string{
			`Receipt.made(7, "pos")` + "\n",
			`Receipt.made(9, "named")` + "\n",
			"true\n",
			"false\n",
			"18\n",
		} {
			if !strings.Contains(got, want) {
				t.Errorf("multi-payload output missing %q:\n%s", want, got)
			}
		}
	}
}
