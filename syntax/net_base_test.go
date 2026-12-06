package syntax

import "testing"

// NET-1 layer (a) sub-step (iii): the base surface — the Net interface, the
// sealed NetHost/Response types, and the NetError enum.
func TestNetBaseSurface(t *testing.T) {
	if !IsBaseType("NetHost") {
		t.Fatal("NetHost is not a reserved Base type (the sealed client)")
	}
	if !IsBaseType("Response") {
		t.Fatal("Response is not a reserved Base type")
	}

	var netIface *InterfaceDecl
	for _, d := range BaseInterfaces() {
		if d.Name == "Net" {
			netIface = d
		}
	}
	if netIface == nil {
		t.Fatal("Base has no `Net` interface")
	}
	found := false
	for _, m := range netIface.Methods {
		if m.Name == "host" {
			found = true
			if m.Return == nil || m.Return.Name != "NetHost" {
				t.Fatalf("Net.host return = %v, want NetHost", m.Return)
			}
		}
	}
	if !found {
		t.Fatal("Net interface has no `host` method")
	}

	capOK := false
	for _, c := range BaseCapabilityDecls() {
		if c.Name == "NetCapability" {
			capOK = len(c.Interfaces) == 1 && c.Interfaces[0] == "Net"
		}
	}
	if !capOK {
		t.Fatal("Base NetCapability does not carry the `Net` interface")
	}

	var netErr *EnumDecl
	for _, e := range BaseEnums() {
		if e.Name == "NetError" {
			netErr = e
		}
	}
	if netErr == nil {
		t.Fatal("Base has no NetError enum")
	}
	want := map[string]bool{"status": true, "timeout": true, "refused": true, "disabled": true}
	if len(netErr.Cases) != len(want) {
		t.Fatalf("NetError cases = %v, want %v", netErr.Cases, want)
	}
	for _, c := range netErr.Cases {
		if !want[c.Name] {
			t.Fatalf("unexpected NetError case %q", c.Name)
		}
	}
}
