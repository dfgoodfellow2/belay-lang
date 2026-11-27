package syntax_test

import (
	"strings"
	"testing"

	belayfmt "github.com/belay-lang/belay/fmt"
	"github.com/belay-lang/belay/syntax"
)

// TestChanTypeParses pins the M27 applied type `chan<T>`. It follows the
// List/Result shape exactly: the type grammar already accepts any ident
// applied to angle or bracket arguments, so `chan[Int]` canonicalizes to
// `chan<Int>` and the head is preserved.
func TestChanTypeParses(t *testing.T) {
	src := `fn relay(ch: chan<Int>, other: chan[String]) -> chan<Int> {
  ch
}
`
	f, err := syntax.Parse("chan.belay", []byte(src))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	fn, ok := f.Decls[0].(*syntax.FnDecl)
	if !ok {
		t.Fatalf("declaration is %T, want *FnDecl", f.Decls[0])
	}
	if got := fn.Params[0].Type.Name; got != "chan" {
		t.Errorf("parameter head = %q, want chan", got)
	}
	if len(fn.Params[0].Type.Args) != 1 || fn.Params[0].Type.Args[0].Name != "Int" {
		t.Errorf("chan arguments = %+v, want [Int]", fn.Params[0].Type.Args)
	}
	if got := fn.Params[0].Type.String(); got != "chan<Int>" {
		t.Errorf("parameter rendering = %q, want chan<Int>", got)
	}
	// The bracket form is the same type; the canonical rendering is angle.
	if got := fn.Params[1].Type.String(); got != "chan<String>" {
		t.Errorf("bracket form rendering = %q, want chan<String>", got)
	}

	out, err := belayfmt.FormatSource("chan.belay", []byte(src))
	if err != nil {
		t.Fatalf("format: %v", err)
	}
	got := string(out)
	if !strings.Contains(got, "fn relay(ch: chan<Int>, other: chan<String>) -> chan<Int>") {
		t.Errorf("canonical form lost the channel type:\n%s", got)
	}
}

// TestChanBareTypeParses pins the element-unresolved form: `chan` with no
// argument is a type expression the parser accepts. The checker requires an
// annotation to fix the element type before the channel is used.
func TestChanBareTypeParses(t *testing.T) {
	f, err := syntax.Parse("chan.belay", []byte(`fn f(ch: chan) -> chan
{
  ch
}
`))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	fn := f.Decls[0].(*syntax.FnDecl)
	if got := fn.Params[0].Type.String(); got != "chan" {
		t.Errorf("bare parameter type = %q, want chan", got)
	}
	if got := fn.Return.String(); got != "chan" {
		t.Errorf("bare return type = %q, want chan", got)
	}
}

// TestBaseChanSurface pins the Batch-1 Base declarations: the `chan` head and
// `ChanError` are reserved Base types, the four channel interfaces ship, the
// ChanCapability declaration binds them, and the demo world provides it.
func TestBaseChanSurface(t *testing.T) {
	for _, name := range []string{"chan", "ChanError"} {
		if !syntax.IsBaseType(name) {
			t.Errorf("%s is not a reserved Base type", name)
		}
	}

	var chanErr *syntax.EnumDecl
	for _, d := range syntax.BaseEnums() {
		if d.Name == "ChanError" {
			chanErr = d
		}
	}
	if chanErr == nil {
		t.Fatal("BaseEnums does not include ChanError")
	}
	wantCases := []string{"closed", "full", "empty"}
	if len(chanErr.Cases) != len(wantCases) {
		t.Fatalf("ChanError cases = %+v, want %v", chanErr.Cases, wantCases)
	}
	for i, c := range chanErr.Cases {
		if c.Name != wantCases[i] {
			t.Errorf("ChanError case %d = %q, want %q", i, c.Name, wantCases[i])
		}
		if c.Payload != nil {
			t.Errorf("ChanError case %q has a payload; channel errors are nullary", c.Name)
		}
	}

	interfaces := make(map[string]*syntax.InterfaceDecl)
	for _, d := range syntax.BaseInterfaces() {
		interfaces[d.Name] = d
	}
	wantMethods := map[string]string{
		"ChanMake":  "new",
		"ChanSend":  "send",
		"ChanRecv":  "recv",
		"ChanClose": "close",
	}
	for iface, method := range wantMethods {
		d := interfaces[iface]
		if d == nil {
			t.Errorf("Base interfaces do not include %s", iface)
			continue
		}
		if len(d.Methods) != 1 || d.Methods[0].Name != method {
			t.Errorf("%s methods = %+v, want one `%s`", iface, d.Methods, method)
		}
		if !syntax.IsBaseName(iface) {
			t.Errorf("%s is not reserved as a Base name", iface)
		}
	}

	var chanCap *syntax.CapabilityDecl
	for _, d := range syntax.BaseCapabilityDecls() {
		if d.Name == "ChanCapability" {
			chanCap = d
		}
	}
	if chanCap == nil {
		t.Fatal("Base capability declarations do not include ChanCapability")
	}
	wantIfaces := []string{"ChanMake", "ChanSend", "ChanRecv", "ChanClose"}
	if strings.Join(chanCap.Interfaces, ",") != strings.Join(wantIfaces, ",") {
		t.Errorf("ChanCapability interfaces = %v, want %v", chanCap.Interfaces, wantIfaces)
	}

	provided := false
	for _, w := range syntax.BaseWorlds() {
		if w.Name != "demo" {
			continue
		}
		for _, c := range w.Capabilities {
			if c.Name == "ChanCapability" {
				provided = true
			}
		}
	}
	if !provided {
		t.Error("the demo world does not provide ChanCapability")
	}
}
