package cascadia

import (
	"testing"

	"golang.org/x/net/html"
)

var identifierTests = map[string]string{
	"x":             "x",
	"96":            "",
	"-x":            "-x",
	`r\e9 sumé`:     "résumé",
	`r\0000e9 sumé`: "résumé",
	`r\0000e9sumé`:  "résumé",
	`a\"b`:          `a"b`,
}

func TestParseIdentifier(t *testing.T) {
	for source, want := range identifierTests {
		p := &parser{s: source}
		got, err := p.parseIdentifier()
		if err != nil {
			if want == "" {
				// It was supposed to be an error.
				continue
			}
			t.Errorf("parsing %q: got error (%s), want %q", source, err, want)
			continue
		}

		if want == "" {
			if err == nil {
				t.Errorf("parsing %q: got %q, want error", source, got)
			}
			continue
		}

		if p.i < len(source) {
			t.Errorf("parsing %q: %d bytes left over", source, len(source)-p.i)
			continue
		}

		if got != want {
			t.Errorf("parsing %q: got %q, want %q", source, got, want)
		}
	}
}

var stringTests = map[string]string{
	`"x"`:             "x",
	`'x'`:             "x",
	`'x`:              "",
	"'x\\\r\nx'":      "xx",
	`"r\e9 sumé"`:     "résumé",
	`"r\0000e9 sumé"`: "résumé",
	`"r\0000e9sumé"`:  "résumé",
	`"a\"b"`:          `a"b`,
}

func TestParseString(t *testing.T) {
	for source, want := range stringTests {
		p := &parser{s: source}
		got, err := p.parseString()
		if err != nil {
			if want == "" {
				// It was supposed to be an error.
				continue
			}
			t.Errorf("parsing %q: got error (%s), want %q", source, err, want)
			continue
		}

		if want == "" {
			if err == nil {
				t.Errorf("parsing %q: got %q, want error", source, got)
			}
			continue
		}

		if p.i < len(source) {
			t.Errorf("parsing %q: %d bytes left over", source, len(source)-p.i)
			continue
		}

		if got != want {
			t.Errorf("parsing %q: got %q, want %q", source, got, want)
		}
	}
}

func TestParseEmptyRegex(t *testing.T) {
	// An empty regular expression used to be rejected only when it was at the
	// end of the selector, so whether it parsed depended on what followed it.
	for _, sel := range []string{
		`:matches()`,
		`:matches() `,
		`:matches() p`,
		`p:matches( ) div`,
		`:matchesOwn()`,
		`:matchesOwn(), p`,
		`[href#=]`,
		`[href#=] a`,
		`[href#= ], p`,
	} {
		if _, err := ParseGroup(sel); err == nil {
			t.Errorf("ParseGroup(%q) succeeded, want an error for the empty regular expression", sel)
		}
	}

	for _, sel := range []string{
		`:matches(a)`,
		`:matches(a) p`,
		`:matchesOwn(^$)`,
		`[href#=a]`,
		`[href#=()] a`,
	} {
		s, err := ParseGroup(sel)
		if err != nil {
			t.Errorf("ParseGroup(%q): %v", sel, err)
			continue
		}
		if _, err := ParseGroup(s.String()); err != nil {
			t.Errorf("ParseGroup(%q).String() = %q does not parse: %v", sel, s.String(), err)
		}
	}
}

func TestParseRegexBrackets(t *testing.T) {
	// Escaped brackets, and brackets in a character class, don't group.
	for _, tt := range []struct{ regex, match, noMatch string }{
		{`^\d+\)`, "1) first", "1 first"},
		{`\([^)]+\)`, "total (net)", "total ()"},
		{`(\(|\[)a`, "[a]", "a"},
		{`([(])`, "(", ")"},
		{`([]x])`, "]", "y"},
		{`([^]a])`, "b", "]a"},
		{`([[:digit:]]\))`, "1)", ":)"},
		{`[\])]`, "]", `\`},
		{`\[a]`, "[a]", "a]"}, // the closing bracket is a literal
		{`\[a\[b]`, "[a[b]", "[a[b"},
		{`\[a\[b]c`, "[a[b]c", "[a[b]"},
		{`^\[`, "[a", "a["},
		{`\[[^\]]`, "[a", "[]"},
	} {
		for _, sel := range []string{
			`p:matches(` + tt.regex + `)`,
			`[title#=` + tt.regex + `]`,
			`a, p:not(:not(:matches(` + tt.regex + `))), b[title]`,
		} {
			s, err := ParseGroup(sel)
			if err != nil {
				t.Errorf("ParseGroup(%q): %v", sel, err)
				continue
			}
			for text, want := range map[string]bool{tt.match: true, tt.noMatch: false} {
				p := &html.Node{Type: html.ElementNode, Data: "p", Attr: []html.Attribute{{Key: "title", Val: text}}}
				p.AppendChild(&html.Node{Type: html.TextNode, Data: text})
				if got := s.Match(p); got != want {
					t.Errorf("%q on %q: got %v, want %v", sel, text, got, want)
				}
			}
		}
	}

	for _, sel := range []string{`:matches(\)`, `:matches([)`, `:matches(a\`, `:matches([a\`, `[title#=(]`, `[title#=[]`} {
		if _, err := ParseGroup(sel); err == nil {
			t.Errorf("ParseGroup(%q) succeeded, want an error", sel)
		}
	}
}

func TestPseudoElementPlacement(t *testing.T) {
	// A pseudo-element may only appear at the end of a selector, and not
	// inside :not(), :has() or the 'of' clause of :nth-child(). Accepting
	// it in those positions silently dropped it (or treated the argument
	// as if the pseudo-element were not there).
	for _, sel := range []string{
		`p::before span`,
		`p::before > span`,
		`p::before + span`,
		`div p::before ~ span`,
		`:not(p::before)`,
		`:not(p, span::after)`,
		`:has(> p::before)`,
		`:haschild(p::before)`,
		`:nth-child(1 of p::before)`,
		`:nth-last-child(odd of p::before)`,
	} {
		if _, err := ParseGroupWithPseudoElements(sel); err == nil {
			t.Errorf("ParseGroupWithPseudoElements(%q) succeeded, want an error", sel)
		}
	}

	for _, sel := range []string{
		`p::before`,
		`p::first-line`,
		`div p::before`,
		`p::before, span`,
		`:not(p)::before`,
		`:has(> p)::before`,
		`:nth-child(1 of p)::before`,
		// :is() and :where() take forgiving selector lists, so a
		// pseudo-element argument is dropped rather than an error.
		`:is(p::before, span)`,
		`:where(p::before, span)`,
		// The forgiving list still drops the pseudo-element argument
		// when nested inside :not(), and a pseudo-element after the
		// :not() is still accepted.
		`:not(:is(p::before, span))::after`,
	} {
		if _, err := ParseGroupWithPseudoElements(sel); err != nil {
			t.Errorf("ParseGroupWithPseudoElements(%q): %v", sel, err)
		}
	}
}

func TestParseUniversalSelectorAtEnd(t *testing.T) {
	for _, test := range []struct{ input, same string }{
		{`*|*`, `*`},
		{`div *|*`, `div *`},
	} {
		s, err := Parse(test.input)
		if err != nil {
			t.Errorf("Parse(%q): %v", test.input, err)
			continue
		}
		want, err := Parse(test.same)
		if err != nil {
			t.Fatalf("Parse(%q): %v", test.same, err)
		}
		if got := s.String(); got != want.String() {
			t.Errorf("Parse(%q).String() = %q, want %q", test.input, got, want.String())
		}
	}
	if _, err := Parse(`*|`); err == nil {
		t.Errorf("Parse(%q) succeeded, want an error", `*|`)
	}
}
