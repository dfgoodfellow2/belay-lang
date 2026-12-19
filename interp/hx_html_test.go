package interp

import (
	"strings"
	"testing"
)

// TestHTMLEscape pins the escape verb's byte operation: the five metacharacters
// are entity-escaped in one pass, idempotence is visible (already-escaped text
// escapes again), and every other byte passes through verbatim.
func TestHTMLEscape(t *testing.T) {
	tests := []struct{ in, want string }{
		{"<b>", "&lt;b&gt;"},
		{"a&b", "a&amp;b"},
		{`a"b`, "a&#34;b"},
		{"a'b", "a&#39;b"},
		{"&amp;", "&amp;amp;"},
		{"<&>\"'", "&lt;&amp;&gt;&#34;&#39;"},
		{"", ""},
		{"héllo", "héllo"}, // UTF-8 passes through byte-verbatim
	}
	for _, tt := range tests {
		if got := htmlEscape(tt.in); got != tt.want {
			t.Errorf("htmlEscape(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

// TestRunHTMLMethod pins the interpreter dispatch end to end: `.html()` on a
// String receiver escapes through callBuiltin's String.html arm.
func TestRunHTMLMethod(t *testing.T) {
	src := `fn main(out: PrintCapability) -> String
{
  let _ = out.print("<b>".html())
  let _ = out.print("a&b".html())
  let _ = out.print("&amp;".html())
  let _ = out.print("a\"b".html())
  "<b>".html()
}`
	res := runSource(t, src, 1, Options{})
	if res.err != nil {
		t.Fatalf("run: %v", res.err)
	}
	want := strings.Join([]string{
		"&lt;b&gt;",
		"a&amp;b",
		"&amp;amp;",
		"a&#34;b",
	}, "\n") + "\n"
	if res.out != want {
		t.Fatalf("stdout =\n%q\nwant\n%q", res.out, want)
	}
	if s, ok := res.val.(StringValue); !ok || string(s) != "&lt;b&gt;" {
		t.Fatalf("value = %s, want &lt;b&gt;", Render(res.val))
	}
}
