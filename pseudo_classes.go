package cascadia

import (
	"bytes"
	"regexp"
	"strings"
	"unicode/utf8"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// This file implements the pseudo classes selectors,
// which share the implementation of PseudoElement() and Specificity()

type abstractPseudoClass struct{}

func (s abstractPseudoClass) Specificity() Specificity {
	return Specificity{0, 1, 0}
}

func (c abstractPseudoClass) PseudoElement() string {
	return ""
}

type relativeStep struct {
	combinator byte
	sel        Sel
}

type relativeSelector struct {
	steps              []relativeStep
	explicitCombinator bool
}

type relativePseudoClassSelector struct {
	name string // one of "has", "haschild"
	rels []relativeSelector
}

func (s relativePseudoClassSelector) Match(n *html.Node) bool {
	return s.matchCtx(nil, n)
}

func (s relativePseudoClassSelector) matchCtx(ctx *matchCtx, n *html.Node) bool {
	if n.Type != html.ElementNode {
		return false
	}
	if ctx == nil {
		for _, r := range s.rels {
			if relativeNeedsMemo(r.steps) {
				ctx = &matchCtx{}
				break
			}
		}
	}
	for _, r := range s.rels {
		if matchRelativeSteps(ctx, n, r.steps, 0) {
			return true
		}
	}
	return false
}

// relativeNeedsMemo reports whether matching these steps can
// revisit states. As with chains (see chainSelector.needsMemo),
// one descendant/general-sibling step scans each candidate once;
// two or more can reach the same (step, node) pair through many
// different paths (":has(* * x)"), which is the combinatorial case.
// A single step whose selector is itself a chain (":haschild(...)")
// is handled by the chain's own memo decision.
func relativeNeedsMemo(steps []relativeStep) bool {
	branching := 0
	for _, step := range steps {
		if step.combinator == ' ' || step.combinator == '~' {
			branching++
			if branching >= 2 {
				return true
			}
		}
	}
	return false
}

// matchRelativeSteps reports whether some node related to n by
// steps[idx].combinator matches steps[idx] and the remaining steps
// can match from that node. Candidate eligibility per combinator
// matches the previous implementation exactly: descendant steps try
// every child (including non-elements) and recurse only through
// element children; child steps try every child; '+' and '~' steps
// only consider element siblings.
func matchRelativeSteps(ctx *matchCtx, n *html.Node, steps []relativeStep, idx int) bool {
	key := relKey{&steps[0], idx, n, 'e'}
	if v, ok := ctx.relLookup(key); ok {
		return v
	}
	var v bool
	switch steps[idx].combinator {
	case ' ':
		v = hasDescendantMatch(ctx, n, steps, idx)
	case '>':
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			if matchRelativeCandidate(ctx, c, steps, idx) {
				v = true
				break
			}
		}
	case '+':
		v = nextElementSiblingMatch(ctx, n, steps, idx)
	case '~':
		v = followingElementSiblingMatch(ctx, n, steps, idx)
	}
	ctx.relStore(key, v)
	return v
}

// matchRelativeCandidate reports whether n matches steps[idx] and
// the remaining steps can match from n.
func matchRelativeCandidate(ctx *matchCtx, n *html.Node, steps []relativeStep, idx int) bool {
	key := relKey{&steps[0], idx, n, 0}
	if v, ok := ctx.relLookup(key); ok {
		return v
	}
	v := matchSel(ctx, steps[idx].sel, n) &&
		(idx == len(steps)-1 || matchRelativeSteps(ctx, n, steps, idx+1))
	ctx.relStore(key, v)
	return v
}

// hasDescendantMatch reports whether some descendant of n is a
// candidate for steps[idx], searching as the previous
// implementation did: candidates are tried on every child, and the
// search recurses only through element children.
func hasDescendantMatch(ctx *matchCtx, n *html.Node, steps []relativeStep, idx int) bool {
	key := relKey{&steps[0], idx, n, 'd'}
	if v, ok := ctx.relLookup(key); ok {
		return v
	}
	v := false
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if matchRelativeCandidate(ctx, c, steps, idx) ||
			(c.Type == html.ElementNode && hasDescendantMatch(ctx, c, steps, idx)) {
			v = true
			break
		}
	}
	ctx.relStore(key, v)
	return v
}

// nextElementSiblingMatch reports whether the first element sibling
// after n is a candidate for steps[idx].
func nextElementSiblingMatch(ctx *matchCtx, n *html.Node, steps []relativeStep, idx int) bool {
	key := relKey{&steps[0], idx, n, '+'}
	if v, ok := ctx.relLookup(key); ok {
		return v
	}
	var v bool
	switch c := n.NextSibling; {
	case c == nil:
		v = false
	case c.Type == html.ElementNode:
		v = matchRelativeCandidate(ctx, c, steps, idx)
	default:
		v = nextElementSiblingMatch(ctx, c, steps, idx)
	}
	ctx.relStore(key, v)
	return v
}

// followingElementSiblingMatch reports whether some element sibling
// after n is a candidate for steps[idx].
func followingElementSiblingMatch(ctx *matchCtx, n *html.Node, steps []relativeStep, idx int) bool {
	key := relKey{&steps[0], idx, n, '~'}
	if v, ok := ctx.relLookup(key); ok {
		return v
	}
	c := n.NextSibling
	v := c != nil && ((c.Type == html.ElementNode && matchRelativeCandidate(ctx, c, steps, idx)) ||
		followingElementSiblingMatch(ctx, c, steps, idx))
	ctx.relStore(key, v)
	return v
}

// Specificity returns the specificity of the most specific selectors
// in the pseudo-class arguments.
// See https://www.w3.org/TR/selectors/#specificity-rules
func (s relativePseudoClassSelector) Specificity() Specificity {
	var max Specificity
	for _, r := range s.rels {
		var newSpe Specificity
		for _, step := range r.steps {
			newSpe = newSpe.Add(step.sel.Specificity())
		}
		if max.Less(newSpe) {
			max = newSpe
		}
	}

	return max
}

func (c relativePseudoClassSelector) PseudoElement() string {
	return ""
}

// notPseudoClassSelector implements the :not pseudoclass.
type notPseudoClassSelector struct {
	match SelectorGroup
}

func (s notPseudoClassSelector) Match(n *html.Node) bool {
	return s.matchCtx(nil, n)
}

func (s notPseudoClassSelector) matchCtx(ctx *matchCtx, n *html.Node) bool {
	if n.Type != html.ElementNode {
		return false
	}
	// matches elements that do not match a.
	return !s.match.matchCtx(ctx, n)
}

func (s notPseudoClassSelector) Specificity() Specificity {
	var max Specificity

	for _, sel := range s.match {
		newSpe := sel.Specificity()
		if max.Less(newSpe) {
			max = newSpe
		}
	}
	return max
}

func (c notPseudoClassSelector) PseudoElement() string {
	return ""
}

// isPseudoClassSelector implements the :is() and :where() pseudo-classes.
type isPseudoClassSelector struct {
	where bool // :where() instead of :is()
	match SelectorGroup
}

func (s isPseudoClassSelector) Match(n *html.Node) bool {
	return s.matchCtx(nil, n)
}

func (s isPseudoClassSelector) matchCtx(ctx *matchCtx, n *html.Node) bool {
	if n.Type != html.ElementNode {
		return false
	}
	return s.match.matchCtx(ctx, n)
}

// Specificity returns zero for :where() and the specificity of the most
// specific argument for :is().
// See https://www.w3.org/TR/selectors-4/#specificity-rules
func (s isPseudoClassSelector) Specificity() Specificity {
	var max Specificity
	if s.where {
		return max
	}
	for _, sel := range s.match {
		newSpe := sel.Specificity()
		if max.Less(newSpe) {
			max = newSpe
		}
	}
	return max
}

func (c isPseudoClassSelector) PseudoElement() string {
	return ""
}

type containsPseudoClassSelector struct {
	abstractPseudoClass
	value string
	own   bool
}

func (s containsPseudoClassSelector) Match(n *html.Node) bool {
	if !hasNodeText(n, s.own) {
		return s.value == ""
	}
	var buf [256]byte
	text := appendNodeText(buf[:0], n, s.own)
	for _, c := range text {
		if c >= utf8.RuneSelf {
			return strings.Contains(strings.ToLower(string(text)), s.value)
		}
	}
	for i, c := range text {
		if 'A' <= c && c <= 'Z' {
			text[i] = c + ('a' - 'A')
		}
	}
	return bytes.Contains(text, []byte(s.value))
}

type regexpPseudoClassSelector struct {
	abstractPseudoClass
	regexp *regexp.Regexp
	own    bool
}

func (s regexpPseudoClassSelector) Match(n *html.Node) bool {
	if !hasNodeText(n, s.own) {
		return s.regexp.MatchString("")
	}
	var buf [256]byte
	return s.regexp.MatchString(string(appendNodeText(buf[:0], n, s.own)))
}

// appendNodeText appends the text of n to b. If own is true, it appends
// only the text nodes that are direct children of n. Otherwise it appends
// the text of n and all its descendants.
func appendNodeText(b []byte, n *html.Node, own bool) []byte {
	if own {
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			if c.Type == html.TextNode {
				b = append(b, c.Data...)
			}
		}
		return b
	}
	switch n.Type {
	case html.TextNode:
		b = append(b, n.Data...)
	case html.ElementNode:
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			b = appendNodeText(b, c, false)
		}
	}
	return b
}

// hasNodeText reports whether appendNodeText would append any text.
func hasNodeText(n *html.Node, own bool) bool {
	if own {
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			if c.Type == html.TextNode && c.Data != "" {
				return true
			}
		}
		return false
	}
	switch n.Type {
	case html.TextNode:
		return n.Data != ""
	case html.ElementNode:
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			if hasNodeText(c, false) {
				return true
			}
		}
	}
	return false
}

type nthPseudoClassSelector struct {
	abstractPseudoClass
	a, b         int
	last, ofType bool
	of           SelectorGroup // the S in :nth-child(An+B of S); nil when absent
}

func (s nthPseudoClassSelector) Match(n *html.Node) bool {
	return s.matchCtx(nil, n)
}

func (s nthPseudoClassSelector) matchCtx(ctx *matchCtx, n *html.Node) bool {
	if s.of != nil {
		if ctx == nil && groupNeedsMemo(s.of) {
			// The 'of' selector is evaluated on every sibling;
			// share one memo across those evaluations.
			ctx = &matchCtx{}
		}
		return nthOfMatch(ctx, s.a, s.b, s.last, s.of, n)
	}
	if s.a == 0 {
		if s.last {
			return simpleNthLastChildMatch(s.b, s.ofType, n)
		} else {
			return simpleNthChildMatch(s.b, s.ofType, n)
		}
	}
	return nthChildMatch(s.a, s.b, s.last, s.ofType, n)
}

// Specificity returns the specificity of a pseudo-class plus that of the
// most specific selector in the 'of' clause, if there is one.
// See https://www.w3.org/TR/selectors-4/#specificity-rules
func (s nthPseudoClassSelector) Specificity() Specificity {
	max := Specificity{0, 1, 0}
	if s.of == nil {
		return max
	}
	for _, sel := range s.of {
		newSpe := sel.Specificity().Add(Specificity{0, 1, 0})
		if max.Less(newSpe) {
			max = newSpe
		}
	}
	return max
}

// nthOfMatch implements :nth-child(an+b of S) and, if last is true,
// :nth-last-child(an+b of S): n must match S and be the an+b-th sibling
// among those that match S.
func nthOfMatch(ctx *matchCtx, a, b int, last bool, of SelectorGroup, n *html.Node) bool {
	if n.Type != html.ElementNode || !of.matchCtx(ctx, n) {
		return false
	}

	parent := n.Parent
	if parent == nil {
		return false
	}

	i := 0
	if last {
		for c := n; c != nil; c = c.NextSibling {
			if c.Type == html.ElementNode && of.matchCtx(ctx, c) {
				i++
			}
		}
	} else {
		for c := n; c != nil; c = c.PrevSibling {
			if c.Type == html.ElementNode && of.matchCtx(ctx, c) {
				i++
			}
		}
	}

	i -= b
	if a == 0 {
		return i == 0
	}
	return i%a == 0 && i/a >= 0
}

// nthChildMatch implements :nth-child(an+b).
// If last is true, implements :nth-last-child instead.
// If ofType is true, implements :nth-of-type instead.
func nthChildMatch(a, b int, last, ofType bool, n *html.Node) bool {
	if n.Type != html.ElementNode {
		return false
	}

	parent := n.Parent
	if parent == nil {
		return false
	}

	i := -1
	count := 0
	for c := parent.FirstChild; c != nil; c = c.NextSibling {
		if (c.Type != html.ElementNode) || (ofType && (c.Data != n.Data || c.Namespace != n.Namespace)) {
			continue
		}
		count++
		if c == n {
			i = count
			if !last {
				break
			}
		}
	}

	if i == -1 {
		// This shouldn't happen, since n should always be one of its parent's children.
		return false
	}

	if last {
		i = count - i + 1
	}

	i -= b
	if a == 0 {
		return i == 0
	}

	return i%a == 0 && i/a >= 0
}

// simpleNthChildMatch implements :nth-child(b).
// If ofType is true, implements :nth-of-type instead.
func simpleNthChildMatch(b int, ofType bool, n *html.Node) bool {
	if n.Type != html.ElementNode {
		return false
	}

	parent := n.Parent
	if parent == nil {
		return false
	}

	count := 0
	for c := parent.FirstChild; c != nil; c = c.NextSibling {
		if c.Type != html.ElementNode || (ofType && (c.Data != n.Data || c.Namespace != n.Namespace)) {
			continue
		}
		count++
		if c == n {
			return count == b
		}
		if count >= b {
			return false
		}
	}
	return false
}

// simpleNthLastChildMatch implements :nth-last-child(b).
// If ofType is true, implements :nth-last-of-type instead.
func simpleNthLastChildMatch(b int, ofType bool, n *html.Node) bool {
	if n.Type != html.ElementNode {
		return false
	}

	parent := n.Parent
	if parent == nil {
		return false
	}

	count := 0
	for c := parent.LastChild; c != nil; c = c.PrevSibling {
		if c.Type != html.ElementNode || (ofType && (c.Data != n.Data || c.Namespace != n.Namespace)) {
			continue
		}
		count++
		if c == n {
			return count == b
		}
		if count >= b {
			return false
		}
	}
	return false
}

type onlyChildPseudoClassSelector struct {
	abstractPseudoClass
	ofType bool
}

// Match implements :only-child.
// If `ofType` is true, it implements :only-of-type instead.
func (s onlyChildPseudoClassSelector) Match(n *html.Node) bool {
	if n.Type != html.ElementNode {
		return false
	}

	parent := n.Parent
	if parent == nil {
		return false
	}

	count := 0
	for c := parent.FirstChild; c != nil; c = c.NextSibling {
		if (c.Type != html.ElementNode) || (s.ofType && (c.Data != n.Data || c.Namespace != n.Namespace)) {
			continue
		}
		count++
		if count > 1 {
			return false
		}
	}

	return count == 1
}

type inputPseudoClassSelector struct {
	abstractPseudoClass
}

// Matches input, select, textarea and button elements.
func (s inputPseudoClassSelector) Match(n *html.Node) bool {
	return n.Type == html.ElementNode && (n.Data == "input" || n.Data == "select" || n.Data == "textarea" || n.Data == "button")
}

type emptyElementPseudoClassSelector struct {
	abstractPseudoClass
}

// Matches empty elements.
func (s emptyElementPseudoClassSelector) Match(n *html.Node) bool {
	if n.Type != html.ElementNode {
		return false
	}

	for c := n.FirstChild; c != nil; c = c.NextSibling {
		switch c.Type {
		case html.ElementNode:
			return false
		case html.TextNode:
			if strings.Trim(c.Data, " \t\r\n\f") == "" {
				continue
			} else {
				return false
			}
		}
	}

	return true
}

type rootPseudoClassSelector struct {
	abstractPseudoClass
}

// Match implements :root
func (s rootPseudoClassSelector) Match(n *html.Node) bool {
	if n.Type != html.ElementNode {
		return false
	}
	if n.Parent == nil {
		return false
	}
	return n.Parent.Type == html.DocumentNode
}

func hasAttr(n *html.Node, attr string) bool {
	return matchAttribute(n, attr, func(string) bool { return true })
}

type linkPseudoClassSelector struct {
	abstractPseudoClass
	anyLink bool // written as :any-link
}

// Match implements :link and :any-link. Without visited-link state the
// two pseudo-classes select the same elements.
func (s linkPseudoClassSelector) Match(n *html.Node) bool {
	return (n.DataAtom == atom.A || n.DataAtom == atom.Area || n.DataAtom == atom.Link) && hasAttr(n, "href")
}

type langPseudoClassSelector struct {
	abstractPseudoClass
	lang string
}

func (s langPseudoClassSelector) Match(n *html.Node) bool {
	if n.Type != html.ElementNode {
		return false
	}
	own := matchAttribute(n, "lang", func(val string) bool {
		val = toLowerASCII(val)
		return val == s.lang || strings.HasPrefix(val, s.lang+"-")
	})
	if hasAttr(n, "lang") || n.Parent == nil {
		return own
	}
	return s.Match(n.Parent)
}

type enabledPseudoClassSelector struct {
	abstractPseudoClass
}

func (s enabledPseudoClassSelector) Match(n *html.Node) bool {
	if n.Type != html.ElementNode {
		return false
	}
	switch n.DataAtom {
	case atom.Optgroup, atom.Menuitem:
		return !hasAttr(n, "disabled")
	case atom.Option:
		return !hasAttr(n, "disabled") && !inDisabledFieldset(n) &&
			!(n.Parent != nil && n.Parent.DataAtom == atom.Optgroup && hasAttr(n.Parent, "disabled"))
	case atom.Button, atom.Input, atom.Select, atom.Textarea, atom.Fieldset:
		return !hasAttr(n, "disabled") && !inDisabledFieldset(n)
	}
	return false
}

type disabledPseudoClassSelector struct {
	abstractPseudoClass
}

func (s disabledPseudoClassSelector) Match(n *html.Node) bool {
	if n.Type != html.ElementNode {
		return false
	}
	switch n.DataAtom {
	case atom.Optgroup, atom.Menuitem:
		return hasAttr(n, "disabled")
	case atom.Option:
		return hasAttr(n, "disabled") || inDisabledFieldset(n) ||
			(n.Parent != nil && n.Parent.DataAtom == atom.Optgroup && hasAttr(n.Parent, "disabled"))
	case atom.Button, atom.Input, atom.Select, atom.Textarea, atom.Fieldset:
		return hasAttr(n, "disabled") || inDisabledFieldset(n)
	}
	return false
}

func hasLegendInPreviousSiblings(n *html.Node) bool {
	for s := n.PrevSibling; s != nil; s = s.PrevSibling {
		if s.DataAtom == atom.Legend {
			return true
		}
	}
	return false
}

func inDisabledFieldset(n *html.Node) bool {
	if n.Parent == nil {
		return false
	}
	if n.Parent.DataAtom == atom.Fieldset && hasAttr(n.Parent, "disabled") &&
		(n.DataAtom != atom.Legend || hasLegendInPreviousSiblings(n)) {
		return true
	}
	return inDisabledFieldset(n.Parent)
}

type checkedPseudoClassSelector struct {
	abstractPseudoClass
}

func (s checkedPseudoClassSelector) Match(n *html.Node) bool {
	if n.Type != html.ElementNode {
		return false
	}
	switch n.DataAtom {
	case atom.Input, atom.Menuitem:
		return hasAttr(n, "checked") && matchAttribute(n, "type", func(val string) bool {
			t := toLowerASCII(val)
			return t == "checkbox" || t == "radio"
		})
	case atom.Option:
		return hasAttr(n, "selected")
	}
	return false
}
