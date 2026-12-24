package cascadia

import (
	"strings"
	"testing"

	"golang.org/x/net/html"
)

func TestCommentIsNotCombinator(t *testing.T) {
	doc, err := html.Parse(strings.NewReader(
		`<div id="d1" class="a"><p id="p1" class="a"><span id="s1" class="a"></span></p><p id="p2"></p></div>`))
	if err != nil {
		t.Fatal(err)
	}

	for _, test := range []struct{ selector, want string }{
		// A comment without white space does not separate compound selectors.
		{"p/**/.a", "p1"},
		{"p/* c */#p2", "p2"},
		{"p/**//**/[class]", "p1"},
		{".a/**/:first-child", "d1 p1 s1"},
		{"*/**/.a", "d1 p1 s1"},
		{"p.a/**/", "p1"},
		{":is(p/**/.a)", "p1"},
		{":not(/**/p/**/.a/**/)#p1", ""},
		// With white space or a combinator it still does.
		{"p /**/.a", "s1"},
		{"p/**/ .a", "s1"},
		{"p /**/ .a", "s1"},
		{"div/**/>/**/p", "p1 p2"},
	} {
		sel, err := ParseGroup(test.selector)
		if err != nil {
			t.Errorf("%q: %s", test.selector, err)
			continue
		}
		var ids []string
		for _, n := range QueryAll(doc, sel) {
			ids = append(ids, n.Attr[0].Val)
		}
		if got := strings.Join(ids, " "); got != test.want {
			t.Errorf("%q: got %q, want %q", test.selector, got, test.want)
		}
	}

	// A type selector has to come first in a compound selector.
	for _, selector := range []string{"p/**/b", ".a/**/b", "p/**/*"} {
		if _, err := ParseGroup(selector); err == nil {
			t.Errorf("%q: expected an error", selector)
		}
	}
}
