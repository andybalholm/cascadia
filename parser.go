// Package cascadia is an implementation of CSS selectors.
package cascadia

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

// a parser for CSS selectors
type parser struct {
	s     string // the source text
	i     int    // the current position
	depth int    // current nesting depth

	// if `false`, parsing a pseudo-element
	// returns an error.
	acceptPseudoElements bool
}

// newParser returns a parser for sel after CSS Syntax input preprocessing:
// CR, FF, and CRLF are normalized to LF, and NUL and invalid UTF-8 sequences
// (including encoded surrogates) are replaced with U+FFFD.
func newParser(sel string) *parser {
	return &parser{s: preprocessInput(sel)}
}

func needsPreprocess(s string) bool {
	for i := 0; i < len(s); {
		c := s[i]
		switch c {
		case 0, '\r', '\f':
			return true
		default:
			if c < utf8.RuneSelf {
				i++
			} else {
				r, size := utf8.DecodeRuneInString(s[i:])
				if r == utf8.RuneError && size == 1 {
					return true
				}
				i += size
			}
		}
	}
	return false
}

func preprocessInput(s string) string {
	if !needsPreprocess(s) {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); {
		c := s[i]
		switch c {
		case 0:
			b.WriteRune(utf8.RuneError)
			i++
		case '\r':
			b.WriteByte('\n')
			if i+1 < len(s) && s[i+1] == '\n' {
				i += 2
			} else {
				i++
			}
		case '\f':
			b.WriteByte('\n')
			i++
		default:
			if c < utf8.RuneSelf {
				b.WriteByte(c)
				i++
			} else {
				r, size := utf8.DecodeRuneInString(s[i:])
				if r == utf8.RuneError && size == 1 {
					b.WriteRune(utf8.RuneError)
				} else {
					b.WriteString(s[i : i+size])
				}
				i += size
			}
		}
	}
	return b.String()
}

// parseEscape parses a backslash escape.
func (p *parser) parseEscape() (result string, err error) {
	if len(p.s) < p.i+2 || p.s[p.i] != '\\' {
		return "", errors.New("invalid escape sequence")
	}

	start := p.i + 1
	c := p.s[start]
	switch {
	case c == '\r' || c == '\n' || c == '\f':
		return "", errors.New("escaped line ending outside string")
	case hexDigit(c):
		// unicode escape (hex)
		var i int
		for i = start; i < start+6 && i < len(p.s) && hexDigit(p.s[i]); i++ {
			// empty
		}
		v, _ := strconv.ParseUint(p.s[start:i], 16, 64)
		if len(p.s) > i {
			switch p.s[i] {
			case '\r':
				i++
				if len(p.s) > i && p.s[i] == '\n' {
					i++
				}
			case ' ', '\t', '\n', '\f':
				i++
			}
		}
		p.i = i
		// CSS escapes for U+0000 denote the replacement character, not a NUL.
		if v == 0 {
			return "\ufffd", nil
		}
		return string(rune(v)), nil
	}

	// Return the literal character after the backslash.
	result = p.s[start : start+1]
	p.i += 2
	return result, nil
}

// toLowerASCII returns s with all ASCII capital letters lowercased.
func toLowerASCII(s string) string {
	var b []byte
	for i := 0; i < len(s); i++ {
		if c := s[i]; 'A' <= c && c <= 'Z' {
			if b == nil {
				b = make([]byte, len(s))
				copy(b, s)
			}
			b[i] = s[i] + ('a' - 'A')
		}
	}

	if b == nil {
		return s
	}

	return string(b)
}

// equalFoldASCII reports whether a and b are equal under ASCII
// case-insensitive comparison. It folds only ASCII capital letters and
// never allocates, unlike comparing against toLowerASCII(s), which
// allocates a new string whenever s contains a capital letter.
func equalFoldASCII(a, b string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := 0; i < len(a); i++ {
		ca, cb := a[i], b[i]
		if 'A' <= ca && ca <= 'Z' {
			ca += 'a' - 'A'
		}
		if 'A' <= cb && cb <= 'Z' {
			cb += 'a' - 'A'
		}
		if ca != cb {
			return false
		}
	}
	return true
}

func hexDigit(c byte) bool {
	return '0' <= c && c <= '9' || 'a' <= c && c <= 'f' || 'A' <= c && c <= 'F'
}

// nameStart returns whether c can be the first character of an identifier
// (not counting an initial hyphen, or an escape sequence).
func nameStart(c byte) bool {
	return 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' || c == '_' || c > 127
}

// nameChar returns whether c can be a character within an identifier
// (not counting an escape sequence).
func nameChar(c byte) bool {
	return 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' || c == '_' || c > 127 ||
		c == '-' || '0' <= c && c <= '9'
}

// parseIdentifier parses an identifier.
func (p *parser) parseIdentifier() (result string, err error) {
	const prefix = '-'
	var numPrefix int

	for len(p.s) > p.i && p.s[p.i] == prefix {
		p.i++
		numPrefix++
	}

	if len(p.s) <= p.i {
		return "", errors.New("expected identifier, found EOF instead")
	}

	if c := p.s[p.i]; !(nameStart(c) || c == '\\') {
		return "", fmt.Errorf("expected identifier, found %c instead", c)
	}

	result, err = p.parseName()
	if numPrefix > 0 && err == nil {
		result = strings.Repeat(string(prefix), numPrefix) + result
	}
	return
}

// parseName parses a name (which is like an identifier, but doesn't have
// extra restrictions on the first character).
func (p *parser) parseName() (result string, err error) {
	i := p.i
loop:
	for i < len(p.s) {
		c := p.s[i]
		switch {
		case nameChar(c):
			start := i
			for i < len(p.s) && nameChar(p.s[i]) {
				i++
			}
			result += p.s[start:i]
		case c == '\\':
			p.i = i
			val, err := p.parseEscape()
			if err != nil {
				return "", err
			}
			i = p.i
			result += val
		default:
			break loop
		}
	}

	if result == "" {
		return "", errors.New("expected name, found EOF instead")
	}

	p.i = i
	return result, nil
}

// parseString parses a single- or double-quoted string.
func (p *parser) parseString() (result string, err error) {
	i := p.i
	if len(p.s) < i+2 {
		return "", errors.New("expected string, found EOF instead")
	}

	quote := p.s[i]
	i++

loop:
	for i < len(p.s) {
		switch p.s[i] {
		case '\\':
			if len(p.s) > i+1 {
				switch c := p.s[i+1]; c {
				case '\r':
					if len(p.s) > i+2 && p.s[i+2] == '\n' {
						i += 3
						continue loop
					}
					fallthrough
				case '\n', '\f':
					i += 2
					continue loop
				}
			}
			p.i = i
			val, err := p.parseEscape()
			if err != nil {
				return "", err
			}
			i = p.i
			result += val
		case quote:
			break loop
		case '\r', '\n', '\f':
			return "", errors.New("unexpected end of line in string")
		default:
			start := i
			for i < len(p.s) {
				if c := p.s[i]; c == quote || c == '\\' || c == '\r' || c == '\n' || c == '\f' {
					break
				}
				i++
			}
			result += p.s[start:i]
		}
	}

	if i >= len(p.s) {
		return "", errors.New("EOF in string")
	}

	// Consume the final quote.
	i++

	p.i = i
	return result, nil
}

// parseRegex parses a regular expression, which goes up to the first closer
// (')' or ']') that isn't part of it. The closer is not consumed.
func (p *parser) parseRegex(closer byte) (rx *regexp.Regexp, err error) {
	i := p.i
	if i >= len(p.s) {
		return nil, errors.New("expected regular expression, found EOF instead")
	}
	groups := 0
	// In an attribute selector, a ']' can also be the partner of a '\[', as in
	// [title#=\[a]]. Take it that way unless no other ']' is left for the end.
	brackets, lastCloser := 0, -1
loop:
	for i < len(p.s) {
		c := p.s[i]
		switch {
		case c == closer && groups == 0:
			if brackets == 0 {
				break loop
			}
			brackets--
			lastCloser = i
		case c == '\\':
			i++
			if closer == ']' && groups == 0 && i < len(p.s) {
				if p.s[i] == '[' {
					brackets++
				} else if p.s[i] == ']' && brackets > 0 {
					brackets--
				}
			}
		case c == '[':
			i = regexClassEnd(p.s, i)
		case c == '(':
			groups++
		case c == ')' && groups > 0:
			groups--
		}
		i++
	}
	if i >= len(p.s) {
		if lastCloser == -1 {
			return nil, errors.New("EOF in regular expression")
		}
		i = lastCloser
	}
	if i == p.i {
		return nil, fmt.Errorf("expected regular expression, found %c instead", p.s[i])
	}
	rx, err = regexp.Compile(p.s[p.i:i])
	p.i = i
	return rx, err
}

// regexNamedClass matches a class like [:alpha:] inside of a character class.
var regexNamedClass = regexp.MustCompile(`^\[:\^?\w+:\]`)

// regexClassEnd returns the position of the ']' that ends the character class
// of a regular expression that starts at s[i], or len(s) if there is none.
func regexClassEnd(s string, i int) int {
	i++
	if i < len(s) && s[i] == '^' {
		i++
	}
	// A ']' at the start is part of the class.
	if i < len(s) && s[i] == ']' {
		i++
	}
	for i < len(s) && s[i] != ']' {
		switch s[i] {
		case '\\':
			i++
		case '[':
			i += max(len(regexNamedClass.FindString(s[i:]))-1, 0)
		}
		i++
	}
	return min(i, len(s))
}

// skipWhitespace consumes whitespace characters and comments.
// It returns true if there was actually anything to skip.
func (p *parser) skipWhitespace() bool {
	i := p.i
	for i < len(p.s) {
		switch p.s[i] {
		case ' ', '\t', '\r', '\n', '\f':
			i++
			continue
		case '/':
			if n := commentLen(p.s[i:]); n > 0 {
				i += n
				continue
			}
		}
		break
	}

	if i > p.i {
		p.i = i
		return true
	}

	return false
}

// commentLen returns the length of the comment s starts with, or 0 if s does
// not start with a complete comment.
func commentLen(s string) int {
	if !strings.HasPrefix(s, "/*") {
		return 0
	}
	end := strings.Index(s[len("/*"):], "*/")
	if end == -1 {
		return 0
	}
	return end + len("/**/")
}

// skipComment consumes a single comment, without the white space around it.
// It returns true if there was actually a comment to skip.
func (p *parser) skipComment() bool {
	n := commentLen(p.s[p.i:])
	p.i += n
	return n > 0
}

// consumeParenthesis consumes an opening parenthesis and any following
// whitespace. It returns true if there was actually a parenthesis to skip.
func (p *parser) consumeParenthesis() bool {
	if p.i < len(p.s) && p.s[p.i] == '(' {
		p.i++
		p.skipWhitespace()
		return true
	}
	return false
}

// consumeOf consumes the 'of' keyword of :nth-child(An+B of S), with the
// white space around it. It returns true if the keyword was there.
func (p *parser) consumeOf() bool {
	i := p.i
	p.skipWhitespace()
	// The keyword needs white space (or a comment) on both sides: '2of' is
	// a dimension token, not a number followed by 'of'.
	if p.i > 0 && endsSeparator(p.s[p.i-1]) && p.i+2 < len(p.s) &&
		toLowerASCII(p.s[p.i:p.i+2]) == "of" && p.skipWhitespaceAt(p.i+2) {
		p.i += 2
		p.skipWhitespace()
		return true
	}
	p.i = i
	return false
}

// endsSeparator reports whether c can be the last byte of white space or of
// a comment.
func endsSeparator(c byte) bool {
	switch c {
	case ' ', '\t', '\r', '\n', '\f', '/':
		return true
	}
	return false
}

// skipWhitespaceAt reports whether p.s[i] starts white space or a comment.
func (p *parser) skipWhitespaceAt(i int) bool {
	saved := p.i
	p.i = i
	ok := p.skipWhitespace()
	p.i = saved
	return ok
}

// consumeClosingParenthesis consumes a closing parenthesis and any preceding
// whitespace. It returns true if there was actually a parenthesis to skip.
func (p *parser) consumeClosingParenthesis() bool {
	i := p.i
	p.skipWhitespace()
	if p.i < len(p.s) && p.s[p.i] == ')' {
		p.i++
		return true
	}
	p.i = i
	return false
}

// parseTypeSelector parses a type selector (one that matches by tag name).
func (p *parser) parseTypeSelector() (result tagSelector, err error) {
	tag, err := p.parseIdentifier()
	if err != nil {
		return
	}
	return tagSelector{tag: tag}, nil
}

// parseIDSelector parses a selector that matches by id attribute.
func (p *parser) parseIDSelector() (idSelector, error) {
	if p.i >= len(p.s) {
		return idSelector{}, fmt.Errorf("expected id selector (#id), found EOF instead")
	}
	if p.s[p.i] != '#' {
		return idSelector{}, fmt.Errorf("expected id selector (#id), found '%c' instead", p.s[p.i])
	}

	p.i++
	id, err := p.parseName()
	if err != nil {
		return idSelector{}, err
	}

	return idSelector{id: id}, nil
}

// parseClassSelector parses a selector that matches by class attribute.
func (p *parser) parseClassSelector() (classSelector, error) {
	if p.i >= len(p.s) {
		return classSelector{}, fmt.Errorf("expected class selector (.class), found EOF instead")
	}
	if p.s[p.i] != '.' {
		return classSelector{}, fmt.Errorf("expected class selector (.class), found '%c' instead", p.s[p.i])
	}

	p.i++
	class, err := p.parseIdentifier()
	if err != nil {
		return classSelector{}, err
	}

	return classSelector{class: class}, nil
}

// parseAttributeSelector parses a selector that matches by attribute value.
func (p *parser) parseAttributeSelector() (attrSelector, error) {
	if p.i >= len(p.s) {
		return attrSelector{}, fmt.Errorf("expected attribute selector ([attribute]), found EOF instead")
	}
	if p.s[p.i] != '[' {
		return attrSelector{}, fmt.Errorf("expected attribute selector ([attribute]), found '%c' instead", p.s[p.i])
	}

	p.i++
	p.skipWhitespace()
	key, err := p.parseIdentifier()
	if err != nil {
		return attrSelector{}, err
	}

	p.skipWhitespace()
	if p.i >= len(p.s) {
		return attrSelector{}, errors.New("unexpected EOF in attribute selector")
	}

	if p.s[p.i] == ']' {
		p.i++
		return attrSelector{key: key, operation: ""}, nil
	}

	if p.i+2 >= len(p.s) {
		return attrSelector{}, errors.New("unexpected EOF in attribute selector")
	}

	op := p.s[p.i : p.i+2]
	if op[0] == '=' {
		op = "="
	} else if op[1] != '=' {
		return attrSelector{}, fmt.Errorf(`expected equality operator, found "%s" instead`, op)
	}
	p.i += len(op)

	p.skipWhitespace()
	if p.i >= len(p.s) {
		return attrSelector{}, errors.New("unexpected EOF in attribute selector")
	}
	var val string
	var rx *regexp.Regexp
	if op == "#=" {
		rx, err = p.parseRegex(']')
	} else {
		switch p.s[p.i] {
		case '\'', '"':
			val, err = p.parseString()
		default:
			val, err = p.parseIdentifier()
		}
	}
	if err != nil {
		return attrSelector{}, err
	}

	p.skipWhitespace()
	if p.i >= len(p.s) {
		return attrSelector{}, errors.New("unexpected EOF in attribute selector")
	}

	// check for an attribute case-sensitivity flag: 'i' compares the value
	// without ASCII case distinctions, 's' asks for a case-sensitive
	// comparison. Without a flag, HTML compares the values of some
	// attributes, such as type and lang, without ASCII case.
	sensitivity := caseSensitive
	if htmlCaseInsensitiveAttributes[toLowerASCII(key)] {
		sensitivity = htmlCaseInsensitive
	}
	switch p.s[p.i] {
	case 'i', 'I':
		sensitivity = caseInsensitive
		p.i++
	case 's', 'S':
		sensitivity = caseSensitive
		p.i++
	}

	p.skipWhitespace()
	if p.i >= len(p.s) {
		return attrSelector{}, errors.New("unexpected EOF in attribute selector")
	}

	if p.s[p.i] != ']' {
		return attrSelector{}, fmt.Errorf("expected ']', found '%c' instead", p.s[p.i])
	}
	p.i++

	switch op {
	case "=", "!=", "~=", "|=", "^=", "$=", "*=", "#=":
		return attrSelector{key: key, val: val, operation: op, regexp: rx, sensitivity: sensitivity}, nil
	default:
		return attrSelector{}, fmt.Errorf("attribute operator %q is not supported", op)
	}
}

// parseSelectorGroupWithoutPseudoElements parses a selector group in which
// pseudo-elements are not allowed, as in :not() and the 'of' clause of
// :nth-child(). Temporarily clearing acceptPseudoElements makes the parser
// reject a pseudo-element there instead of silently treating the argument
// as if it were not there. (:is() and :where() are the exception: their
// forgiving selector lists drop such arguments instead, in
// parseForgivingSelectorGroup.)
func (p *parser) parseSelectorGroupWithoutPseudoElements() (SelectorGroup, error) {
	saved := p.acceptPseudoElements
	p.acceptPseudoElements = false
	defer func() { p.acceptPseudoElements = saved }()
	return p.parseSelectorGroup()
}

// parseRelativeSelectorGroupWithoutPseudoElements is the same for the
// relative selector list taken by :has().
func (p *parser) parseRelativeSelectorGroupWithoutPseudoElements(name string) ([]relativeSelector, error) {
	saved := p.acceptPseudoElements
	p.acceptPseudoElements = false
	defer func() { p.acceptPseudoElements = saved }()
	return p.parseRelativeSelectorGroup(name)
}

var (
	errExpectedParenthesis        = errors.New("expected '(' but didn't find it")
	errExpectedClosingParenthesis = errors.New("expected ')' but didn't find it")
	errUnmatchedParenthesis       = errors.New("unmatched '('")
)

// parsePseudoclassSelector parses a pseudoclass selector like :not(p) or a pseudo-element
// For backwards compatibility, both ':' and '::' prefix are allowed for pseudo-elements.
// https://drafts.csswg.org/selectors-3/#pseudo-elements
// Returning a nil `Sel` (and a nil `error`) means we found a pseudo-element.
func (p *parser) parsePseudoclassSelector() (out Sel, pseudoElement string, err error) {
	if p.i >= len(p.s) {
		return nil, "", fmt.Errorf("expected pseudoclass selector (:pseudoclass), found EOF instead")
	}
	if p.s[p.i] != ':' {
		return nil, "", fmt.Errorf("expected attribute selector (:pseudoclass), found '%c' instead", p.s[p.i])
	}

	p.i++
	var mustBePseudoElement bool
	if p.i >= len(p.s) {
		return nil, "", fmt.Errorf("got empty pseudoclass (or pseudoelement)")
	}
	if p.s[p.i] == ':' { // we found a pseudo-element
		mustBePseudoElement = true
		p.i++
	}

	name, err := p.parseIdentifier()
	if err != nil {
		return
	}
	name = toLowerASCII(name)
	if mustBePseudoElement && (name != "after" && name != "backdrop" && name != "before" &&
		name != "cue" && name != "first-letter" && name != "first-line" && name != "grammar-error" &&
		name != "marker" && name != "placeholder" && name != "selection" && name != "spelling-error") {
		return out, "", fmt.Errorf("unknown pseudoelement :%s", name)
	}

	switch name {
	case "not":
		if !p.consumeParenthesis() {
			return out, "", errExpectedParenthesis
		}
		sel, parseErr := p.parseSelectorGroupWithoutPseudoElements()
		if parseErr != nil {
			return out, "", parseErr
		}
		if !p.consumeClosingParenthesis() {
			return out, "", errExpectedClosingParenthesis
		}

		out = notPseudoClassSelector{match: sel}

	case "is", "where":
		if !p.consumeParenthesis() {
			return out, "", errExpectedParenthesis
		}
		sel, parseErr := p.parseForgivingSelectorGroup()
		if parseErr != nil {
			return out, "", parseErr
		}
		if !p.consumeClosingParenthesis() {
			return out, "", errExpectedClosingParenthesis
		}

		out = isPseudoClassSelector{where: name == "where", match: sel}

	case "has", "haschild":
		if !p.consumeParenthesis() {
			return out, "", errExpectedParenthesis
		}
		rels, parseErr := p.parseRelativeSelectorGroupWithoutPseudoElements(name)
		if parseErr != nil {
			return out, "", parseErr
		}
		if !p.consumeClosingParenthesis() {
			return out, "", errExpectedClosingParenthesis
		}

		out = relativePseudoClassSelector{name: name, rels: rels}

	case "contains", "containsown":
		if !p.consumeParenthesis() {
			return out, "", errExpectedParenthesis
		}
		if p.i == len(p.s) {
			return out, "", errUnmatchedParenthesis
		}
		var val string
		switch p.s[p.i] {
		case '\'', '"':
			val, err = p.parseString()
		default:
			val, err = p.parseIdentifier()
		}
		if err != nil {
			return out, "", err
		}
		val = strings.ToLower(val)
		p.skipWhitespace()
		if p.i >= len(p.s) {
			return out, "", errors.New("unexpected EOF in pseudo selector")
		}
		if !p.consumeClosingParenthesis() {
			return out, "", errExpectedClosingParenthesis
		}

		out = containsPseudoClassSelector{own: name == "containsown", value: val}

	case "matches", "matchesown":
		if !p.consumeParenthesis() {
			return out, "", errExpectedParenthesis
		}
		rx, err := p.parseRegex(')')
		if err != nil {
			return out, "", err
		}
		if p.i >= len(p.s) {
			return out, "", errors.New("unexpected EOF in pseudo selector")
		}
		if !p.consumeClosingParenthesis() {
			return out, "", errExpectedClosingParenthesis
		}

		out = regexpPseudoClassSelector{own: name == "matchesown", regexp: rx}

	case "nth-child", "nth-last-child", "nth-of-type", "nth-last-of-type":
		if !p.consumeParenthesis() {
			return out, "", errExpectedParenthesis
		}
		a, b, err := p.parseNth()
		if err != nil {
			return out, "", err
		}
		last := name == "nth-last-child" || name == "nth-last-of-type"
		ofType := name == "nth-of-type" || name == "nth-last-of-type"
		var of SelectorGroup
		if p.consumeOf() {
			if ofType {
				return out, "", fmt.Errorf("the 'of' clause is not allowed in :%s()", name)
			}
			of, err = p.parseSelectorGroupWithoutPseudoElements()
			if err != nil {
				return out, "", err
			}
		}
		if !p.consumeClosingParenthesis() {
			return out, "", errExpectedClosingParenthesis
		}
		out = nthPseudoClassSelector{a: a, b: b, last: last, ofType: ofType, of: of}

	case "first-child":
		out = nthPseudoClassSelector{a: 0, b: 1, ofType: false, last: false}
	case "last-child":
		out = nthPseudoClassSelector{a: 0, b: 1, ofType: false, last: true}
	case "first-of-type":
		out = nthPseudoClassSelector{a: 0, b: 1, ofType: true, last: false}
	case "last-of-type":
		out = nthPseudoClassSelector{a: 0, b: 1, ofType: true, last: true}
	case "only-child":
		out = onlyChildPseudoClassSelector{ofType: false}
	case "only-of-type":
		out = onlyChildPseudoClassSelector{ofType: true}
	case "input":
		out = inputPseudoClassSelector{}
	case "empty":
		out = emptyElementPseudoClassSelector{}
	case "root":
		out = rootPseudoClassSelector{}
	case "link":
		out = linkPseudoClassSelector{}
	case "any-link":
		out = linkPseudoClassSelector{anyLink: true}
	case "lang":
		if !p.consumeParenthesis() {
			return out, "", errExpectedParenthesis
		}
		if p.i == len(p.s) {
			return out, "", errUnmatchedParenthesis
		}
		val, err := p.parseIdentifier()
		if err != nil {
			return out, "", err
		}
		val = strings.ToLower(val)
		p.skipWhitespace()
		if p.i >= len(p.s) {
			return out, "", errors.New("unexpected EOF in pseudo selector")
		}
		if !p.consumeClosingParenthesis() {
			return out, "", errExpectedClosingParenthesis
		}
		out = langPseudoClassSelector{lang: val}
	case "enabled":
		out = enabledPseudoClassSelector{}
	case "disabled":
		out = disabledPseudoClassSelector{}
	case "checked":
		out = checkedPseudoClassSelector{}
	case "required":
		out = requiredPseudoClassSelector{}
	case "optional":
		out = requiredPseudoClassSelector{optional: true}
	case "visited", "hover", "active", "focus", "focus-visible", "focus-within", "target":
		// Not applicable in a static context: never match.
		out = neverMatchSelector{value: ":" + name}
	case "after", "backdrop", "before", "cue", "first-letter", "first-line", "grammar-error", "marker", "placeholder", "selection", "spelling-error":
		return nil, name, nil
	default:
		return out, "", fmt.Errorf("unknown pseudoclass or pseudoelement :%s", name)
	}
	return
}

// parseInteger parses a  decimal integer.
func (p *parser) parseInteger() (int, error) {
	i := p.i
	start := i
	for i < len(p.s) && '0' <= p.s[i] && p.s[i] <= '9' {
		i++
	}
	if i == start {
		return 0, errors.New("expected integer, but didn't find it")
	}
	p.i = i

	val, err := strconv.Atoi(p.s[start:i])
	if err != nil {
		return 0, err
	}

	return val, nil
}

// parseNth parses the argument for :nth-child (normally of the form an+b).
func (p *parser) parseNth() (a, b int, err error) {
	// initial state
	if p.i >= len(p.s) {
		goto eof
	}
	switch p.s[p.i] {
	case '-':
		p.i++
		goto negativeA
	case '+':
		p.i++
		goto positiveA
	case '0', '1', '2', '3', '4', '5', '6', '7', '8', '9':
		goto positiveA
	case 'n', 'N':
		a = 1
		p.i++
		goto readN
	case 'o', 'O', 'e', 'E':
		id, nameErr := p.parseName()
		if nameErr != nil {
			return 0, 0, nameErr
		}
		id = toLowerASCII(id)
		if id == "odd" {
			return 2, 1, nil
		}
		if id == "even" {
			return 2, 0, nil
		}
		return 0, 0, fmt.Errorf("expected 'odd' or 'even', but found '%s' instead", id)
	default:
		goto invalid
	}

positiveA:
	if p.i >= len(p.s) {
		goto eof
	}
	switch p.s[p.i] {
	case '0', '1', '2', '3', '4', '5', '6', '7', '8', '9':
		a, err = p.parseInteger()
		if err != nil {
			return 0, 0, err
		}
		goto readA
	case 'n', 'N':
		a = 1
		p.i++
		goto readN
	default:
		goto invalid
	}

negativeA:
	if p.i >= len(p.s) {
		goto eof
	}
	switch p.s[p.i] {
	case '0', '1', '2', '3', '4', '5', '6', '7', '8', '9':
		a, err = p.parseInteger()
		if err != nil {
			return 0, 0, err
		}
		a = -a
		goto readA
	case 'n', 'N':
		a = -1
		p.i++
		goto readN
	default:
		goto invalid
	}

readA:
	if p.i >= len(p.s) {
		goto eof
	}
	switch p.s[p.i] {
	case 'n', 'N':
		p.i++
		goto readN
	default:
		// The number we read as a is actually b.
		return 0, a, nil
	}

readN:
	p.skipWhitespace()
	if p.i >= len(p.s) {
		goto eof
	}
	switch p.s[p.i] {
	case '+':
		p.i++
		p.skipWhitespace()
		b, err = p.parseInteger()
		if err != nil {
			return 0, 0, err
		}
		return a, b, nil
	case '-':
		p.i++
		p.skipWhitespace()
		b, err = p.parseInteger()
		if err != nil {
			return 0, 0, err
		}
		return a, -b, nil
	default:
		return a, 0, nil
	}

eof:
	return 0, 0, errors.New("unexpected EOF while attempting to parse expression of form an+b")

invalid:
	return 0, 0, errors.New("unexpected character while attempting to parse expression of form an+b")
}

// parseSimpleSelectorSequence parses a selector sequence that applies to
// a single element.
func (p *parser) parseSimpleSelectorSequence() (Sel, error) {
	var selectors []Sel

	if p.i >= len(p.s) {
		return nil, errors.New("expected selector, found EOF instead")
	}

	switch p.s[p.i] {
	case '*':
		// It's the universal selector. Just skip over it, since it doesn't affect the meaning.
		p.i++
		if strings.HasPrefix(p.s[p.i:], "|*") { // other version of universal selector
			p.i += 2
		}
	case '#', '.', '[', ':':
		// There's no type selector. Wait to process the other till the main loop.
	default:
		r, err := p.parseTypeSelector()
		if err != nil {
			return nil, err
		}
		selectors = append(selectors, r)
	}

	var pseudoElement string
loop:
	for p.i < len(p.s) {
		var (
			ns               Sel
			newPseudoElement string
			err              error
		)
		// A comment on its own separates tokens, but it is not white space, so
		// it does not end the sequence: p/**/.a is p.a, not p .a.
		if p.skipComment() {
			continue
		}
		switch p.s[p.i] {
		case '#':
			ns, err = p.parseIDSelector()
		case '.':
			ns, err = p.parseClassSelector()
		case '[':
			ns, err = p.parseAttributeSelector()
		case ':':
			ns, newPseudoElement, err = p.parsePseudoclassSelector()
		default:
			break loop
		}
		if err != nil {
			return nil, err
		}
		// From https://drafts.csswg.org/selectors-3/#pseudo-elements :
		// "Only one pseudo-element may appear per selector, and if present
		// it must appear after the sequence of simple selectors that
		// represents the subjects of the selector.""
		if ns == nil { // we found a pseudo-element
			if pseudoElement != "" {
				return nil, fmt.Errorf("only one pseudo-element is accepted per selector, got %s and %s", pseudoElement, newPseudoElement)
			}
			if !p.acceptPseudoElements {
				return nil, fmt.Errorf("pseudo-element %s found, but pseudo-elements support is disabled", newPseudoElement)
			}
			pseudoElement = newPseudoElement
		} else {
			if pseudoElement != "" {
				return nil, fmt.Errorf("pseudo-element %s must be at the end of selector", pseudoElement)
			}
			selectors = append(selectors, ns)
		}

	}
	if len(selectors) == 1 && pseudoElement == "" { // no need wrap the selectors in compoundSelector
		return selectors[0], nil
	}
	return compoundSelector{selectors: selectors, pseudoElement: pseudoElement}, nil
}

// parseSelector parses a selector that may include combinators.
func (p *parser) parseSelector() (Sel, error) {
	p.skipWhitespace()
	result, err := p.parseSimpleSelectorSequence()
	if err != nil {
		return nil, err
	}

	for {
		var (
			combinator byte
			c          Sel
		)
		if p.skipWhitespace() {
			combinator = ' '
		}
		if p.i >= len(p.s) {
			return result, nil
		}

		switch p.s[p.i] {
		case '+', '>', '~':
			combinator = p.s[p.i]
			p.i++
			p.skipWhitespace()
		case ',', ')':
			// These characters can't begin a selector, but they can legally occur after one.
			return result, nil
		}

		if combinator == 0 {
			return result, nil
		}

		// A pseudo-element must be at the end of the whole selector, not
		// just at the end of a compound selector: in "p::before span" it
		// would otherwise be silently dropped.
		if pseudoElement := result.PseudoElement(); pseudoElement != "" {
			return nil, fmt.Errorf("pseudo-element %s must be at the end of selector", pseudoElement)
		}

		c, err = p.parseSimpleSelectorSequence()
		if err != nil {
			return nil, err
		}
		result = combinedSelector{first: result, combinator: combinator, second: c}
	}
}

const maxParseDepth = 1000

// parseSelectorGroup parses a group of selectors, separated by commas.
func (p *parser) parseSelectorGroup() (SelectorGroup, error) {
	if p.depth > maxParseDepth {
		return nil, fmt.Errorf("selector nesting too deep (max %d)", maxParseDepth)
	}
	p.depth++
	defer func() { p.depth-- }()

	current, err := p.parseSelector()
	if err != nil {
		return nil, err
	}
	result := SelectorGroup{current}

	for p.i < len(p.s) {
		if p.s[p.i] != ',' {
			break
		}
		p.i++
		c, err := p.parseSelector()
		if err != nil {
			return nil, err
		}
		result = append(result, c)
	}
	return result, nil
}

// parseForgivingSelectorGroup parses a forgiving selector list, the argument
// of :is() and :where(). Unlike parseSelectorGroup, a selector that cannot be
// parsed (or that contains a pseudo-element) is dropped instead of making the
// whole list invalid. The list may be empty; it then matches nothing.
// See https://www.w3.org/TR/selectors-4/#forgiving-selector
func (p *parser) parseForgivingSelectorGroup() (SelectorGroup, error) {
	if p.depth > maxParseDepth {
		return nil, fmt.Errorf("selector nesting too deep (max %d)", maxParseDepth)
	}
	p.depth++
	defer func() { p.depth-- }()

	result := SelectorGroup{}
	for {
		start := p.i
		sel, err := p.parseSelector()
		if err == nil {
			p.skipWhitespace()
		}
		if err == nil && p.i < len(p.s) && (p.s[p.i] == ',' || p.s[p.i] == ')') && sel.PseudoElement() == "" {
			result = append(result, sel)
		} else {
			p.i = start
			if !p.skipSelectorArgument() {
				return nil, errUnmatchedParenthesis
			}
		}
		if p.i < len(p.s) && p.s[p.i] == ',' {
			p.i++
			continue
		}
		return result, nil
	}
}

// skipSelectorArgument advances to the next ',' or ')' that is not nested in
// parentheses, brackets, a string or a comment. It returns false if there is
// none, including when a comment is left unterminated.
func (p *parser) skipSelectorArgument() bool {
	var closers []byte
	for p.i < len(p.s) {
		c := p.s[p.i]
		switch {
		case c == '\\':
			p.i++
		case c == '/' && strings.HasPrefix(p.s[p.i:], "/*"):
			end := strings.Index(p.s[p.i+len("/*"):], "*/")
			if end == -1 {
				return false
			}
			p.i += end + len("/**/")
			continue
		case c == '"' || c == '\'':
			if _, err := p.parseString(); err != nil {
				return false
			}
			continue
		case c == '(':
			closers = append(closers, ')')
		case c == '[':
			closers = append(closers, ']')
		case len(closers) > 0 && c == closers[len(closers)-1]:
			closers = closers[:len(closers)-1]
		case len(closers) == 0 && (c == ',' || c == ')'):
			return true
		}
		p.i++
	}
	return false
}

// parseRelativeSelector parses a selector that may start with a combinator
// (a relative selector, as used inside :has()).
func (p *parser) parseRelativeSelector(name string) (relativeSelector, error) {
	p.skipWhitespace()
	combinator := byte(' ')
	if name == "haschild" {
		combinator = '>'
	}
	var explicitCombinator bool
	if p.i < len(p.s) {
		switch p.s[p.i] {
		case '+', '>', '~':
			combinator = p.s[p.i]
			explicitCombinator = true
			p.i++
			p.skipWhitespace()
		}
	}
	sel, err := p.parseSelector()
	if err != nil {
		return relativeSelector{}, err
	}
	var steps []relativeStep
	if name == "has" {
		for {
			combined, ok := sel.(combinedSelector)
			if !ok {
				break
			}
			steps = append(steps, relativeStep{combinator: combined.combinator, sel: combined.second})
			sel = combined.first
		}
	}
	steps = append(steps, relativeStep{combinator: combinator, sel: sel})
	slices.Reverse(steps)
	return relativeSelector{steps: steps, explicitCombinator: explicitCombinator}, nil
}

// parseRelativeSelectorGroup parses a comma-separated list of relative selectors.
func (p *parser) parseRelativeSelectorGroup(name string) ([]relativeSelector, error) {
	if p.depth > maxParseDepth {
		return nil, fmt.Errorf("selector nesting too deep (max %d)", maxParseDepth)
	}
	p.depth++
	defer func() { p.depth-- }()

	current, err := p.parseRelativeSelector(name)
	if err != nil {
		return nil, err
	}
	result := []relativeSelector{current}

	for p.i < len(p.s) {
		if p.s[p.i] != ',' {
			break
		}
		p.i++
		c, err := p.parseRelativeSelector(name)
		if err != nil {
			return nil, err
		}
		result = append(result, c)
	}
	return result, nil
}
