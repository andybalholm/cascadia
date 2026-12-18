package cascadia

import (
	"strings"
	"testing"

	"golang.org/x/net/html"
)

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
