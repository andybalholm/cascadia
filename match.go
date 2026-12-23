package cascadia

import "golang.org/x/net/html"

// This file implements combinator-chain matching.
//
// A selector with combinators is stored as a flat slice of steps
// (chainSelector) instead of a left-deep tree, and matched
// right-to-left with a per-Match-call memo (matchCtx). Without
// memoization, descendant and general-sibling combinators backtrack
// combinatorially: "x * * * ..." (leftmost compound never matches)
// explores every chain of ancestors, so a short selector can take
// effectively forever on an ordinary document. With the memo, each
// (step, node) pair is evaluated once, and matching a chain costs
// O(steps x nodes visited).
//
// The memo lives in a matchCtx created for one top-level Match call
// and threaded through nested selectors (:not, :is, :has,
// :nth-child(of ...), compounds, groups), never stored on the
// selector value, so a compiled selector remains safe for concurrent
// use exactly as before. A context is only allocated when a chain or
// relative selector actually needs memoization (see selectorNeedsMemo);
// short and deterministic selectors allocate nothing extra.

// ctxMatcher is implemented by selectors that contain sub-selectors,
// so a shared matchCtx can be threaded through them. Leaf selectors
// only implement Match.
type ctxMatcher interface {
	matchCtx(ctx *matchCtx, n *html.Node) bool
}

func matchSel(ctx *matchCtx, sel Sel, n *html.Node) bool {
	if cm, ok := sel.(ctxMatcher); ok {
		return cm.matchCtx(ctx, n)
	}
	return sel.Match(n)
}

type matchCtx struct {
	chain map[chainKey]bool
	rel   map[relKey]bool
}

// chainKey identifies one memoized chain-matching state. kind is
// 0 for "step idx matches node", 'a' for "some ancestor of node
// matches step idx", 's' for "some preceding sibling of node
// matches step idx", and '+' for "the adjacent preceding sibling
// candidate of node matches step idx". The aux states ('a', 's',
// '+') are prefix predicates: memoizing them as well as the step
// states keeps descendant/sibling scans O(1) amortized per state
// instead of rescanning all ancestors/siblings per step.
type chainKey struct {
	steps *chainStep // &steps[0]; identity of the chain
	idx   int
	node  *html.Node
	kind  byte
}

// relKey identifies one memoized :has relative-step state. kind is
// 0 for "node matches step idx and the remaining steps can match
// from node", 'e' for "some node related to node by step idx's
// combinator satisfies kind 0 for idx", 'd' for the descendant
// prefix predicate, '+' for the next-element-sibling predicate, and
// '~' for the following-element-sibling prefix predicate.
type relKey struct {
	steps *relativeStep // &steps[0]; identity of the relative selector
	idx   int
	node  *html.Node
	kind  byte
}

func (ctx *matchCtx) chainLookup(key chainKey) (bool, bool) {
	if ctx == nil {
		return false, false
	}
	v, ok := ctx.chain[key]
	return v, ok
}

func (ctx *matchCtx) chainStore(key chainKey, v bool) {
	if ctx == nil {
		return
	}
	if ctx.chain == nil {
		ctx.chain = make(map[chainKey]bool, 128)
	}
	ctx.chain[key] = v
}

func (ctx *matchCtx) relLookup(key relKey) (bool, bool) {
	if ctx == nil {
		return false, false
	}
	v, ok := ctx.rel[key]
	return v, ok
}

func (ctx *matchCtx) relStore(key relKey, v bool) {
	if ctx == nil {
		return
	}
	if ctx.rel == nil {
		ctx.rel = make(map[relKey]bool, 128)
	}
	ctx.rel[key] = v
}

// A chainStep is one compound selector in a combinator chain.
// combinator connects this step to the previous one (' ', '>', '+',
// or '~'); it is 0 for the first step.
type chainStep struct {
	combinator byte
	compound   Sel
}

// A chainSelector is a selector with at least one combinator,
// stored as a flat slice of steps in left-to-right order.
type chainSelector struct {
	steps []chainStep
}

func (c chainSelector) Match(n *html.Node) bool {
	return c.matchCtx(nil, n)
}

// needsMemo reports whether matching this chain can revisit states.
// Child ('>') and adjacent-sibling ('+') combinators are
// deterministic: each step is evaluated at most once per node on a
// single path. A single descendant/general-sibling combinator scans
// O(nodes) candidates, each evaluated once. Only with two or more
// branching combinators can the same (step, node) state be reached
// through many different chains, which is the combinatorial case.
func (c chainSelector) needsMemo() bool {
	branching := 0
	for _, step := range c.steps {
		if step.combinator == ' ' || step.combinator == '~' {
			branching++
			if branching >= 2 {
				return true
			}
		}
	}
	return false
}

func (c chainSelector) matchCtx(ctx *matchCtx, n *html.Node) bool {
	if ctx == nil && c.needsMemo() {
		ctx = &matchCtx{}
	}
	return c.matchStep(ctx, len(c.steps)-1, n)
}

// selectorNeedsMemo reports whether matching sel anywhere in its
// tree can revisit states, i.e. whether it contains a chain or
// relative selector with two or more branching combinators (see
// chainSelector.needsMemo and relativeNeedsMemo). It is used to
// decide whether a shared matchCtx is worth allocating at all: if
// nothing in the tree needs memoization, matching proceeds with a
// nil context and allocates nothing extra, exactly as before
// memoization existed. If something does need it, one shared
// context lets repeated evaluations (querying many nodes, group
// alternatives, nth-of sibling scans) reuse each other's states.
// A memoizing sub-selector reached with a nil context still
// allocates its own context, so skipping the shared one can only
// lose sharing, never reintroduce combinatorial backtracking: the
// non-memoizing structures around it evaluate it only polynomially
// many times.
func selectorNeedsMemo(sel Sel) bool {
	switch s := sel.(type) {
	case chainSelector:
		if s.needsMemo() {
			return true
		}
		for _, step := range s.steps {
			if selectorNeedsMemo(step.compound) {
				return true
			}
		}
	case compoundSelector:
		for _, sub := range s.selectors {
			if selectorNeedsMemo(sub) {
				return true
			}
		}
	case notPseudoClassSelector:
		return groupNeedsMemo(s.match)
	case isPseudoClassSelector:
		return groupNeedsMemo(s.match)
	case relativePseudoClassSelector:
		for _, r := range s.rels {
			if relativeNeedsMemo(r.steps) {
				return true
			}
			for _, step := range r.steps {
				if selectorNeedsMemo(step.sel) {
					return true
				}
			}
		}
	case nthPseudoClassSelector:
		if s.of != nil {
			return groupNeedsMemo(s.of)
		}
	}
	return false
}

// groupNeedsMemo is selectorNeedsMemo for a SelectorGroup, which
// does not itself implement Sel.
func groupNeedsMemo(g SelectorGroup) bool {
	for _, sub := range g {
		if selectorNeedsMemo(sub) {
			return true
		}
	}
	return false
}

// matcherNeedsMemo is selectorNeedsMemo for the Matcher values
// accepted by QueryAll, Query and Filter, which may be a
// SelectorGroup or a foreign Matcher (never memoizing).
func matcherNeedsMemo(m Matcher) bool {
	switch s := m.(type) {
	case SelectorGroup:
		return groupNeedsMemo(s)
	case Sel:
		return selectorNeedsMemo(s)
	}
	return false
}

// matchStep reports whether steps[idx] matches n and the combinator
// relation to steps[idx-1] holds (recursively).
func (c chainSelector) matchStep(ctx *matchCtx, idx int, n *html.Node) bool {
	key := chainKey{&c.steps[0], idx, n, 0}
	if v, ok := ctx.chainLookup(key); ok {
		return v
	}
	v := c.computeMatchStep(ctx, idx, n)
	ctx.chainStore(key, v)
	return v
}

func (c chainSelector) computeMatchStep(ctx *matchCtx, idx int, n *html.Node) bool {
	if !matchSel(ctx, c.steps[idx].compound, n) {
		return false
	}
	if idx == 0 {
		return true
	}
	switch c.steps[idx].combinator {
	case ' ':
		return c.hasAncestorMatching(ctx, idx-1, n)
	case '>':
		return n.Parent != nil && c.matchStep(ctx, idx-1, n.Parent)
	case '+':
		return c.adjacentSiblingMatching(ctx, idx-1, n)
	case '~':
		return c.hasPrecedingSiblingMatching(ctx, idx-1, n)
	default:
		panic("unknown combinator")
	}
}

// hasAncestorMatching reports whether some ancestor of n matches
// steps[idx]. Every ancestor is tried, including non-elements,
// matching the previous tree-walking implementation.
func (c chainSelector) hasAncestorMatching(ctx *matchCtx, idx int, n *html.Node) bool {
	key := chainKey{&c.steps[0], idx, n, 'a'}
	if v, ok := ctx.chainLookup(key); ok {
		return v
	}
	p := n.Parent
	v := p != nil && (c.matchStep(ctx, idx, p) || c.hasAncestorMatching(ctx, idx, p))
	ctx.chainStore(key, v)
	return v
}

// hasPrecedingSiblingMatching reports whether some preceding sibling
// of n matches steps[idx]. Every preceding sibling is tried,
// including non-elements, as before.
func (c chainSelector) hasPrecedingSiblingMatching(ctx *matchCtx, idx int, n *html.Node) bool {
	key := chainKey{&c.steps[0], idx, n, 's'}
	if v, ok := ctx.chainLookup(key); ok {
		return v
	}
	p := n.PrevSibling
	v := p != nil && (c.matchStep(ctx, idx, p) || c.hasPrecedingSiblingMatching(ctx, idx, p))
	ctx.chainStore(key, v)
	return v
}

// adjacentSiblingMatching reports whether the immediately preceding
// sibling of n, skipping text and comment nodes, matches
// steps[idx]. Other node types are not skipped, as before.
func (c chainSelector) adjacentSiblingMatching(ctx *matchCtx, idx int, n *html.Node) bool {
	key := chainKey{&c.steps[0], idx, n, '+'}
	if v, ok := ctx.chainLookup(key); ok {
		return v
	}
	var v bool
	switch p := n.PrevSibling; {
	case p == nil:
		v = false
	case p.Type == html.TextNode || p.Type == html.CommentNode:
		v = c.adjacentSiblingMatching(ctx, idx, p)
	default:
		v = c.matchStep(ctx, idx, p)
	}
	ctx.chainStore(key, v)
	return v
}

func (c chainSelector) Specificity() Specificity {
	var spec Specificity
	for _, step := range c.steps {
		spec = spec.Add(step.compound.Specificity())
	}
	return spec
}

// PseudoElement returns the pseudo-element of the last step; a
// pseudo-element only makes sense there, although earlier ones
// still increase specificity.
func (c chainSelector) PseudoElement() string {
	return c.steps[len(c.steps)-1].compound.PseudoElement()
}
