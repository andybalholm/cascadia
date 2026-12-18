package cascadia

import (
	"strings"
	"testing"

	"golang.org/x/net/html"
)

func TestPreprocessInput(t *testing.T) {
	for _, tc := range []struct {
		name string
		in   string
		want string
	}{
		{"plain ascii", "div > p.foo", "div > p.foo"},
		{"valid utf8", "div.résumé\uFFFD", "div.résumé\uFFFD"},
		{"nul", "a\x00b", "a\uFFFDb"},
		{"cr", "a\rb", "a\nb"},
		{"crlf", "a\r\nb", "a\nb"},
		{"cr crlf", "a\r\r\nb", "a\n\nb"},
		{"ff", "a\fb", "a\nb"},
		{"lf cr", "a\n\rb", "a\n\nb"},
		{"valid utf8 before cr", "résumé\r\n", "résumé\n"},
		{"valid utf8 before nul", "résumé\x00", "résumé\uFFFD"},
		{"invalid utf8 byte", "a\xffb", "a\uFFFDb"},
		{"encoded surrogate", "a\xed\xa0\x80b", "a\uFFFD\uFFFD\uFFFDb"},
		{"mixed", "\x00\r\n\f\r\xff", "\uFFFD\n\n\n\uFFFD"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := preprocessInput(tc.in); got != tc.want {
				t.Errorf("preprocessInput(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

// CSS Syntax preprocessing replaces every U+0000 in the input with U+FFFD,
// so a selector containing a literal NUL must behave like the same selector
// written with U+FFFD.
func TestLiteralNullIsReplacementCharacter(t *testing.T) {
	document, err := html.Parse(strings.NewReader("<p id=\"\uFFFD\" class=\"\uFFFD\" data-v=\"\uFFFD\">\uFFFD</p>"))
	if err != nil {
		t.Fatal(err)
	}
	for _, input := range []string{
		"\x00", "a\x00", "#\x00", ".\x00", "[id=\x00]", "[id=\"\x00\"]",
		"a\\\x00", "\\\x00", "#\\\x00", "a\\\x00b", "[id=\"\\\x00\"]",
		":contains(\x00)", ":contains(\"\x00\")", "[data-v=\"\x00\" i]",
	} {
		t.Run(input, func(t *testing.T) {
			sel, err := ParseGroup(input)
			if err != nil {
				t.Fatalf("ParseGroup(%q): %v", input, err)
			}
			want, err := ParseGroup(strings.ReplaceAll(input, "\x00", "\uFFFD"))
			if err != nil {
				t.Fatalf("reference parse: %v", err)
			}
			if got, w := sel.String(), want.String(); got != w {
				t.Errorf("String() = %q, want %q", got, w)
			}
			again, err := ParseGroup(sel.String())
			if err != nil {
				t.Fatalf("serialized selector %q does not reparse: %v", sel.String(), err)
			}
			if again.String() != sel.String() {
				t.Errorf("unstable serialization: %q -> %q", sel.String(), again.String())
			}
			if a, b := len(QueryAll(document, sel)), len(QueryAll(document, want)); a != b {
				t.Errorf("matched %d nodes, want %d", a, b)
			}
		})
	}
}

func TestInputPreprocessingSelectors(t *testing.T) {
	document, err := html.Parse(strings.NewReader("<div id=\"a\"><p class=\"b\">hi</p></div>"))
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		in   string
		want string
	}{
		{"#a\r\n.b", "#a\n.b"},
		{"#a\r.b", "#a\n.b"},
		{"#a\f.b", "#a\n.b"},
		{"[id=\"a\\\r\n\"]", "[id=\"a\\\n\"]"},
		{"[id=\"a\\\r\"]", "[id=\"a\\\n\"]"},
		{"[id=\"a\\\f\"]", "[id=\"a\\\n\"]"},
		{"#\\61\r\n.b", "#\\61\n.b"},
		{"#\\61\f.b", "#\\61\n.b"},
		{"[id=\"\xff\"]", "[id=\"\uFFFD\"]"},
		{"[id=\"\xed\xa0\x80\"]", "[id=\"\uFFFD\uFFFD\uFFFD\"]"},
	} {
		t.Run(tc.in, func(t *testing.T) {
			sel, err := ParseGroup(tc.in)
			if err != nil {
				t.Fatalf("ParseGroup(%q): %v", tc.in, err)
			}
			want, err := ParseGroup(tc.want)
			if err != nil {
				t.Fatalf("ParseGroup(%q): %v", tc.want, err)
			}
			if sel.String() != want.String() {
				t.Errorf("String() = %q, want %q", sel.String(), want.String())
			}
			if len(QueryAll(document, sel)) != len(QueryAll(document, want)) {
				t.Errorf("QueryAll mismatch for %q vs %q", tc.in, tc.want)
			}
		})
	}
	// Unescaped CR, CRLF, and FF inside strings become LF and are rejected.
	for _, bad := range []string{"[id=\"a\rb\"]", "[id=\"a\r\nb\"]", "[id=\"a\fb\"]"} {
		if _, err := ParseGroup(bad); err == nil {
			t.Errorf("ParseGroup(%q) succeeded, want error", bad)
		}
	}
}
