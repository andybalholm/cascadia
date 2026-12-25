package cascadia

import (
	"testing"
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

// A functional pseudo-class with no closing parenthesis must be a parse error. The
// parser reports "expected ')' but didn't find it" when consumeClosingParenthesis
// finds nothing, and this pins that: without it, returning true instead of false
// there makes the whole suite pass while :not(a, :has(a and :nth-child(2n+1 parse.
func TestUnterminatedFunctionalPseudoClass(t *testing.T) {
	const want = "expected ')' but didn't find it"

	for _, source := range []string{":not(a", ":has(a", ":nth-child(2n+1"} {
		_, err := ParseGroup(source)
		if err == nil {
			t.Errorf("parsing %q: got no error, want %q", source, want)
			continue
		}
		if err.Error() != want {
			t.Errorf("parsing %q: got error %q, want %q", source, err, want)
		}
	}

	// The closed forms parse, so the pin is the missing parenthesis.
	for _, source := range []string{":not(a)", ":has(a)", ":nth-child(2n+1)"} {
		if _, err := ParseGroup(source); err != nil {
			t.Errorf("parsing %q: unexpected error %s", source, err)
		}
	}
}
