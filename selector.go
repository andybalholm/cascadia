package cascadia

import (
	"fmt"
	"iter"
	"regexp"
	"strings"

	"golang.org/x/net/html"
)

// Matcher is the interface for basic selector functionality.
// Match returns whether a selector matches n.
type Matcher interface {
	Match(n *html.Node) bool
}

// Sel is the interface for all the functionality provided by selectors.
type Sel interface {
	Matcher
	Specificity() Specificity

	// Returns a CSS input compiling to this selector.
	String() string

	// Returns a pseudo-element, or an empty string.
	PseudoElement() string
}

// Parse parses a selector. Use `ParseWithPseudoElement`
// if you need support for pseudo-elements.
func Parse(sel string) (Sel, error) {
	p := newParser(sel)
	compiled, err := p.parseSelector()
	if err != nil {
		return nil, err
	}

	if p.i < len(p.s) {
		return nil, fmt.Errorf("parsing %q: %d bytes left over", sel, len(p.s)-p.i)
	}

	return compiled, nil
}

// ParseWithPseudoElement parses a single selector,
// with support for pseudo-element.
func ParseWithPseudoElement(sel string) (Sel, error) {
	p := newParser(sel)
	p.acceptPseudoElements = true
	compiled, err := p.parseSelector()
	if err != nil {
		return nil, err
	}

	if p.i < len(p.s) {
		return nil, fmt.Errorf("parsing %q: %d bytes left over", sel, len(p.s)-p.i)
	}

	return compiled, nil
}

// ParseGroup parses a selector, or a group of selectors separated by commas.
// Use `ParseGroupWithPseudoElements`
// if you need support for pseudo-elements.
func ParseGroup(sel string) (SelectorGroup, error) {
	p := newParser(sel)
	compiled, err := p.parseSelectorGroup()
	if err != nil {
		return nil, err
	}

	if p.i < len(p.s) {
		return nil, fmt.Errorf("parsing %q: %d bytes left over", sel, len(p.s)-p.i)
	}

	return compiled, nil
}

// ParseGroupWithPseudoElements parses a selector, or a group of selectors separated by commas.
// It supports pseudo-elements.
func ParseGroupWithPseudoElements(sel string) (SelectorGroup, error) {
	p := newParser(sel)
	p.acceptPseudoElements = true
	compiled, err := p.parseSelectorGroup()
	if err != nil {
		return nil, err
	}

	if p.i < len(p.s) {
		return nil, fmt.Errorf("parsing %q: %d bytes left over", sel, len(p.s)-p.i)
	}

	return compiled, nil
}

// A Selector is a function which tells whether a node matches or not.
//
// This type is maintained for compatibility; I recommend using the newer and
// more idiomatic interfaces Sel and Matcher.
type Selector func(*html.Node) bool

// Compile parses a selector and returns, if successful, a Selector object
// that can be used to match against html.Node objects.
func Compile(sel string) (Selector, error) {
	compiled, err := ParseGroup(sel)
	if err != nil {
		return nil, err
	}

	return Selector(compiled.Match), nil
}

// MustCompile is like Compile, but panics instead of returning an error.
func MustCompile(sel string) Selector {
	compiled, err := Compile(sel)
	if err != nil {
		panic(err)
	}
	return compiled
}

// MatchAll returns a slice of the nodes that match the selector,
// from n and its children.
func (s Selector) MatchAll(n *html.Node) []*html.Node {
	return s.matchAllInto(n, nil)
}

func (s Selector) matchAllInto(n *html.Node, storage []*html.Node) []*html.Node {
	if s(n) {
		storage = append(storage, n)
	}

	for child := n.FirstChild; child != nil; child = child.NextSibling {
		storage = s.matchAllInto(child, storage)
	}

	return storage
}

func queryInto(n *html.Node, m Matcher, storage []*html.Node) []*html.Node {
	for child := n.FirstChild; child != nil; child = child.NextSibling {
		if m.Match(child) {
			storage = append(storage, child)
		}
		storage = queryInto(child, m, storage)
	}

	return storage
}

// QueryAll returns a slice of all the nodes that match m, from the descendants
// of n.
func QueryAll(n *html.Node, m Matcher) []*html.Node {
	return queryInto(n, m, nil)
}

// Match returns true if the node matches the selector.
func (s Selector) Match(n *html.Node) bool {
	return s(n)
}

// MatchFirst returns the first node that matches s, from n and its children.
func (s Selector) MatchFirst(n *html.Node) *html.Node {
	if s.Match(n) {
		return n
	}

	for c := n.FirstChild; c != nil; c = c.NextSibling {
		m := s.MatchFirst(c)
		if m != nil {
			return m
		}
	}
	return nil
}

// Query returns the first node that matches m, from the descendants of n.
// If none matches, it returns nil.
func Query(n *html.Node, m Matcher) *html.Node {
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if m.Match(c) {
			return c
		}
		if matched := Query(c, m); matched != nil {
			return matched
		}
	}

	return nil
}

// Filter returns the nodes in nodes that match the selector.
func (s Selector) Filter(nodes []*html.Node) (result []*html.Node) {
	for _, n := range nodes {
		if s(n) {
			result = append(result, n)
		}
	}
	return result
}

// Filter returns the nodes that match m.
func Filter(nodes []*html.Node, m Matcher) (result []*html.Node) {
	for _, n := range nodes {
		if m.Match(n) {
			result = append(result, n)
		}
	}
	return result
}

type tagSelector struct {
	tag string
}

// Matches elements with a given tag name.
func (t tagSelector) Match(n *html.Node) bool {
	if n.Type != html.ElementNode {
		return false
	}
	if n.Namespace == "" {
		return equalFoldASCII(n.Data, t.tag)
	}
	return n.Data == t.tag
}

func (c tagSelector) Specificity() Specificity {
	return Specificity{0, 0, 1}
}

func (c tagSelector) PseudoElement() string {
	return ""
}

type classSelector struct {
	class string
}

// Matches elements by class attribute.
func (t classSelector) Match(n *html.Node) bool {
	return matchAttribute(n, "class", func(s string) bool {
		return matchInclude(t.class, s, false)
	})
}

func (c classSelector) Specificity() Specificity {
	return Specificity{0, 1, 0}
}

func (c classSelector) PseudoElement() string {
	return ""
}

type idSelector struct {
	id string
}

// Matches elements by id attribute.
func (t idSelector) Match(n *html.Node) bool {
	return matchAttribute(n, "id", func(s string) bool {
		return s == t.id
	})
}

func (c idSelector) Specificity() Specificity {
	return Specificity{1, 0, 0}
}

func (c idSelector) PseudoElement() string {
	return ""
}

// attrSensitivity is how an attribute selector compares the attribute value.
type attrSensitivity int

const (
	// caseSensitive is the CSS default and what the 's' flag asks for.
	caseSensitive attrSensitivity = iota
	// caseInsensitive is what the 'i' flag asks for.
	caseInsensitive
	// htmlCaseInsensitive is what HTML asks for on the attributes in
	// htmlCaseInsensitiveAttributes, and only on HTML elements.
	htmlCaseInsensitive
)

type attrSelector struct {
	key, val, operation string
	regexp              *regexp.Regexp
	sensitivity         attrSensitivity
}

// htmlCaseInsensitiveAttributes lists the attributes whose values attribute
// selectors compare ASCII case-insensitively on HTML elements, unless the
// selector has the 's' flag. The parser uses it to set attrSelector.sensitivity. See
// https://html.spec.whatwg.org/multipage/semantics-other.html#case-sensitivity-of-selectors
var htmlCaseInsensitiveAttributes = map[string]bool{
	"accept": true, "accept-charset": true, "align": true, "alink": true,
	"axis": true, "bgcolor": true, "charset": true, "checked": true,
	"clear": true, "codetype": true, "color": true, "compact": true,
	"declare": true, "defer": true, "dir": true, "direction": true,
	"disabled": true, "enctype": true, "face": true, "frame": true,
	"hreflang": true, "http-equiv": true, "lang": true, "language": true,
	"link": true, "media": true, "method": true, "multiple": true,
	"nohref": true, "noresize": true, "noshade": true, "nowrap": true,
	"readonly": true, "rel": true, "rev": true, "rules": true,
	"scope": true, "scrolling": true, "selected": true, "shape": true,
	"target": true, "text": true, "type": true, "valign": true,
	"valuetype": true, "vlink": true,
}

// ignoreCase reports whether the value comparison for n ignores ASCII case.
// The HTML default only applies to HTML elements: on elements in other
// namespaces, such as SVG, attribute values are compared case-sensitively.
func (t attrSelector) ignoreCase(n *html.Node) bool {
	switch t.sensitivity {
	case caseInsensitive:
		return true
	case htmlCaseInsensitive:
		return n.Namespace == ""
	}
	return false
}

// Matches elements by attribute value.
func (t attrSelector) Match(n *html.Node) bool {
	switch t.operation {
	case "":
		return matchAttribute(n, t.key, func(string) bool { return true })
	case "=":
		return matchAttribute(n, t.key, func(s string) bool { return matchInsensitiveValue(s, t.val, t.ignoreCase(n)) })
	case "!=":
		return attributeNotEqualMatch(t.key, t.val, n, t.ignoreCase(n))
	case "~=":
		// matches elements where the attribute named key is a whitespace-separated list that includes val.
		return matchAttribute(n, t.key, func(s string) bool { return matchInclude(t.val, s, t.ignoreCase(n)) })
	case "|=":
		return attributeDashMatch(t.key, t.val, n, t.ignoreCase(n))
	case "^=":
		return attributePrefixMatch(t.key, t.val, n, t.ignoreCase(n))
	case "$=":
		return attributeSuffixMatch(t.key, t.val, n, t.ignoreCase(n))
	case "*=":
		return attributeSubstringMatch(t.key, t.val, n, t.ignoreCase(n))
	case "#=":
		return attributeRegexMatch(t.key, t.regexp, n)
	default:
		panic(fmt.Sprintf("unsuported operation : %s", t.operation))
	}
}

// matches elements where we ignore (or not) the case of the attribute value
// the user attribute is the value set by the user to match elements
// the real attribute is the attribute value found in the code parsed
func matchInsensitiveValue(userAttr string, realAttr string, ignoreCase bool) bool {
	if ignoreCase {
		return toLowerASCII(userAttr) == toLowerASCII(realAttr)
	}
	return userAttr == realAttr

}

// Unqualified attribute selectors only match attributes in no namespace.
// https://www.w3.org/TR/selectors-4/#attrnmsp
func matchAttribute(n *html.Node, key string, f func(string) bool) bool {
	if n.Type != html.ElementNode {
		return false
	}
	for _, a := range n.Attr {
		if a.Namespace == "" && matchAttrKey(n, a, key) && f(a.Val) {
			return true
		}
	}
	return false
}

// Pseudo-classes such as :link and :lang also inspect xlink:href and xml:lang.
func matchAttributeInAnyNamespace(n *html.Node, key string, f func(string) bool) bool {
	if n.Type != html.ElementNode {
		return false
	}
	for _, a := range n.Attr {
		if matchAttrKey(n, a, key) && f(a.Val) {
			return true
		}
	}
	return false
}

// matchAttrKey reports whether a's name matches the selector key: on HTML
// elements the name compares lowercased, on other elements in original case.
func matchAttrKey(n *html.Node, a html.Attribute, key string) bool {
	if n.Namespace == "" {
		return equalFoldASCII(a.Key, key)
	}
	return a.Key == key
}

// attributeNotEqualMatch matches elements where
// the attribute named key does not have the value val.
func attributeNotEqualMatch(key, val string, n *html.Node, ignoreCase bool) bool {
	return n.Type == html.ElementNode && !matchAttribute(n, key, func(s string) bool {
		return matchInsensitiveValue(s, val, ignoreCase)
	})
}

// returns true if s is a whitespace-separated list that includes val.
func matchInclude(val string, s string, ignoreCase bool) bool {
	if val == "" {
		return false
	}
	start := 0
	for i := 0; i < len(s); i++ {
		if isClassSpace[s[i]] {
			if matchInsensitiveValue(s[start:i], val, ignoreCase) {
				return true
			}
			start = i + 1
		}
	}
	return matchInsensitiveValue(s[start:], val, ignoreCase)
}

// isClassSpace marks the whitespace that separates the words of a class list.
var isClassSpace = [256]bool{' ': true, '\t': true, '\r': true, '\n': true, '\f': true}

// matches elements where the attribute named key equals val or starts with val plus a hyphen.
func attributeDashMatch(key, val string, n *html.Node, ignoreCase bool) bool {
	return matchAttribute(n, key,
		func(s string) bool {
			if matchInsensitiveValue(s, val, ignoreCase) {
				return true
			}
			if len(s) <= len(val) {
				return false
			}
			if matchInsensitiveValue(s[:len(val)], val, ignoreCase) && s[len(val)] == '-' {
				return true
			}
			return false
		})
}

// attributePrefixMatch returns a Selector that matches elements where
// the attribute named key starts with val.
func attributePrefixMatch(key, val string, n *html.Node, ignoreCase bool) bool {
	if val == "" {
		return false
	}
	return matchAttribute(n, key,
		func(s string) bool {
			if ignoreCase {
				return strings.HasPrefix(toLowerASCII(s), toLowerASCII(val))
			}
			return strings.HasPrefix(s, val)
		})
}

// attributeSuffixMatch matches elements where
// the attribute named key ends with val.
func attributeSuffixMatch(key, val string, n *html.Node, ignoreCase bool) bool {
	if val == "" {
		return false
	}
	return matchAttribute(n, key,
		func(s string) bool {
			if ignoreCase {
				return strings.HasSuffix(toLowerASCII(s), toLowerASCII(val))
			}
			return strings.HasSuffix(s, val)
		})
}

// attributeSubstringMatch matches nodes where
// the attribute named key contains val.
func attributeSubstringMatch(key, val string, n *html.Node, ignoreCase bool) bool {
	if val == "" {
		return false
	}
	return matchAttribute(n, key,
		func(s string) bool {
			if ignoreCase {
				return strings.Contains(toLowerASCII(s), toLowerASCII(val))
			}
			return strings.Contains(s, val)
		})
}

// attributeRegexMatch  matches nodes where
// the attribute named key matches the regular expression rx
func attributeRegexMatch(key string, rx *regexp.Regexp, n *html.Node) bool {
	return matchAttribute(n, key,
		func(s string) bool {
			return rx.MatchString(s)
		})
}

func (c attrSelector) Specificity() Specificity {
	return Specificity{0, 1, 0}
}

func (c attrSelector) PseudoElement() string {
	return ""
}

// see pseudo_classes.go for pseudo classes selectors

// on a static context, some selectors can't match anything
type neverMatchSelector struct {
	value string
}

func (s neverMatchSelector) Match(n *html.Node) bool {
	return false
}

// Specificity returns the specificity of the pseudo-class. A selector that
// cannot match in a static document still counts as a pseudo-class, so it
// contributes one to the second column, like :hover or :visited do in the
// specificity rules of CSS Selectors Level 4.
func (s neverMatchSelector) Specificity() Specificity {
	return Specificity{0, 1, 0}
}

func (c neverMatchSelector) PseudoElement() string {
	return ""
}

type compoundSelector struct {
	selectors     []Sel
	pseudoElement string
}

// Matches elements if each sub-selectors matches.
func (t compoundSelector) Match(n *html.Node) bool {
	if len(t.selectors) == 0 {
		return n.Type == html.ElementNode
	}

	for _, sel := range t.selectors {
		if !sel.Match(n) {
			return false
		}
	}
	return true
}

func (s compoundSelector) Specificity() Specificity {
	var out Specificity
	for _, sel := range s.selectors {
		out = out.Add(sel.Specificity())
	}
	if s.pseudoElement != "" {
		// https://drafts.csswg.org/selectors-3/#specificity
		out = out.Add(Specificity{0, 0, 1})
	}
	return out
}

func (c compoundSelector) PseudoElement() string {
	return c.pseudoElement
}

type combinedSelector struct {
	first      Sel
	combinator byte
	second     Sel
}

func (t combinedSelector) Match(n *html.Node) bool {
	if !t.second.Match(n) {
		return false
	}

	// Chains of combinedSelectors can blow up to exponential time, so we
	// nned to give them special treatment.
	_, firstIsCombined := t.first.(combinedSelector)

	switch t.combinator {
	case ' ':
		if !firstIsCombined {
			for ancestor := range ancestorElements(n) {
				if t.first.Match(ancestor) {
					return true
				}
			}
			return false
		}
	case '>':
		return n.Parent != nil && t.first.Match(n.Parent)
	case '+':
		sibling := previousSiblingElement(n)
		return sibling != nil && t.first.Match(sibling)
	case '~':
		if !firstIsCombined {
			for sibling := range precedingSiblingElements(n) {
				if t.first.Match(sibling) {
					return true
				}
			}
			return false
		}
	default:
		panic("unknown combinator")
	}

	// If we get here, we have the kind of chain of selectors that could have
	// an exponential blowup of backtracking. So we use an algorithm based
	// on building sets of elements, instead of checking individual elements
	// and backtracking.
	elements := map[*html.Node]bool{
		n: true,
	}
	currentStep := t
	for {
		// Build a set of possible elements based on the combinator.
		contextElements := make(map[*html.Node]bool)
		for e := range elements {
			switch currentStep.combinator {
			case ' ':
				for ancestor := range ancestorElements(e) {
					contextElements[ancestor] = true
				}
			case '>':
				if e.Parent != nil && e.Parent.Type == html.ElementNode {
					contextElements[e.Parent] = true
				}
			case '+':
				sibling := previousSiblingElement(e)
				if sibling != nil {
					contextElements[sibling] = true
				}
			case '~':
				for sibling := range precedingSiblingElements(e) {
					contextElements[sibling] = true
				}
			default:
				panic("unknown combinator")
			}
		}

		if len(contextElements) == 0 {
			return false
		}

		switch nextStep := currentStep.first.(type) {
		case combinedSelector:
			// Filter the set of possible elements, using the next selector in the chain.
			for e := range contextElements {
				if !nextStep.second.Match(e) {
					delete(contextElements, e)
				}
			}
			if len(contextElements) == 0 {
				return false
			}

			// Pass the filtered list to the next step.
			elements, currentStep = contextElements, nextStep

		default:
			// This is the last step in the chain, so we just check the possible elements
			// against the last selector.
			for e := range contextElements {
				if nextStep.Match(e) {
					return true
				}
			}
			return false
		}
	}
}

func ancestorElements(n *html.Node) iter.Seq[*html.Node] {
	return func(yield func(*html.Node) bool) {
		for p := n.Parent; p != nil && p.Type == html.ElementNode; p = p.Parent {
			if !yield(p) {
				return
			}
		}
	}
}

func previousSiblingElement(n *html.Node) *html.Node {
	for n = n.PrevSibling; n != nil; n = n.PrevSibling {
		if n.Type == html.ElementNode {
			return n
		}
	}
	return nil
}

func precedingSiblingElements(n *html.Node) iter.Seq[*html.Node] {
	return func(yield func(*html.Node) bool) {
		for n = n.PrevSibling; n != nil; n = n.PrevSibling {
			if n.Type == html.ElementNode {
				if !yield(n) {
					return
				}
			}
		}
	}
}

func (s combinedSelector) Specificity() Specificity {
	spec := s.first.Specificity()
	if s.second != nil {
		spec = spec.Add(s.second.Specificity())
	}
	return spec
}

// on combinedSelector, a pseudo-element only makes sens on the last
// selector, although others increase specificity.
func (c combinedSelector) PseudoElement() string {
	if c.second == nil {
		return ""
	}
	return c.second.PseudoElement()
}

// A SelectorGroup is a list of selectors, which matches if any of the
// individual selectors matches.
type SelectorGroup []Sel

// Match returns true if the node matches one of the single selectors.
func (s SelectorGroup) Match(n *html.Node) bool {
	for _, sel := range s {
		if sel.Match(n) {
			return true
		}
	}
	return false
}
