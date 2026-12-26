package cascadia

import (
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/net/html"
)

// This file tests that combinator-chain matching is polynomial and
// equivalent to the previous backtracking algorithm. The oracle
// below is that previous algorithm, copied in naive form: it
// interprets the parsed selector structure directly, without the
// memo, so a memoization bug shows up as a mismatch.

// naiveMatch is the pre-memoization matching algorithm.
func naiveMatch(sel Sel, n *html.Node) bool {
	switch s := sel.(type) {
	case chainSelector:
		return naiveChain(s.steps, len(s.steps)-1, n)
	case compoundSelector:
		if len(s.selectors) == 0 {
			return n.Type == html.ElementNode
		}
		for _, sub := range s.selectors {
			if !naiveMatch(sub, n) {
				return false
			}
		}
		return true
	case notPseudoClassSelector:
		return n.Type == html.ElementNode && !naiveGroup(s.match, n)
	case isPseudoClassSelector:
		return n.Type == html.ElementNode && naiveGroup(s.match, n)
	case relativePseudoClassSelector:
		if n.Type != html.ElementNode {
			return false
		}
		for _, r := range s.rels {
			if naiveRelativeSteps(n, r.steps) {
				return true
			}
		}
		return false
	case nthPseudoClassSelector:
		if s.of != nil {
			return naiveNthOfMatch(s.a, s.b, s.last, s.of, n)
		}
		return s.Match(n)
	default:
		// Leaf selectors have no sub-selectors to reinterpret.
		return sel.Match(n)
	}
}

func naiveGroup(group SelectorGroup, n *html.Node) bool {
	for _, sub := range group {
		if naiveMatch(sub, n) {
			return true
		}
	}
	return false
}

func naiveChain(steps []chainStep, idx int, n *html.Node) bool {
	if !naiveMatch(steps[idx].compound, n) {
		return false
	}
	if idx == 0 {
		return true
	}
	switch steps[idx].combinator {
	case ' ':
		for p := n.Parent; p != nil; p = p.Parent {
			if naiveChain(steps, idx-1, p) {
				return true
			}
		}
		return false
	case '>':
		return n.Parent != nil && naiveChain(steps, idx-1, n.Parent)
	case '+':
		for p := n.PrevSibling; p != nil; p = p.PrevSibling {
			if p.Type == html.TextNode || p.Type == html.CommentNode {
				continue
			}
			return naiveChain(steps, idx-1, p)
		}
		return false
	case '~':
		for p := n.PrevSibling; p != nil; p = p.PrevSibling {
			if naiveChain(steps, idx-1, p) {
				return true
			}
		}
		return false
	default:
		panic("unknown combinator")
	}
}

func naiveRelativeCandidate(n *html.Node, steps []relativeStep) bool {
	return naiveMatch(steps[0].sel, n) && (len(steps) == 1 || naiveRelativeSteps(n, steps[1:]))
}

func naiveRelativeSteps(n *html.Node, steps []relativeStep) bool {
	switch steps[0].combinator {
	case ' ':
		return naiveHasDescendantMatch(n, steps)
	case '>':
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			if naiveRelativeCandidate(c, steps) {
				return true
			}
		}
		return false
	case '+':
		for c := n.NextSibling; c != nil; c = c.NextSibling {
			if c.Type == html.ElementNode {
				return naiveRelativeCandidate(c, steps)
			}
		}
		return false
	case '~':
		for c := n.NextSibling; c != nil; c = c.NextSibling {
			if c.Type == html.ElementNode && naiveRelativeCandidate(c, steps) {
				return true
			}
		}
		return false
	default:
		return false
	}
}

func naiveHasDescendantMatch(n *html.Node, steps []relativeStep) bool {
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if naiveRelativeCandidate(c, steps) || (c.Type == html.ElementNode && naiveHasDescendantMatch(c, steps)) {
			return true
		}
	}
	return false
}

func naiveNthOfMatch(a, b int, last bool, of SelectorGroup, n *html.Node) bool {
	if n.Type != html.ElementNode || !naiveGroup(of, n) {
		return false
	}
	if n.Parent == nil {
		return false
	}
	i := 0
	if last {
		for c := n; c != nil; c = c.NextSibling {
			if c.Type == html.ElementNode && naiveGroup(of, c) {
				i++
			}
		}
	} else {
		for c := n; c != nil; c = c.PrevSibling {
			if c.Type == html.ElementNode && naiveGroup(of, c) {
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

func allNodes(root *html.Node) []*html.Node {
	nodes := []*html.Node{root}
	for c := root.FirstChild; c != nil; c = c.NextSibling {
		nodes = append(nodes, allNodes(c)...)
	}
	return nodes
}

var equivalenceDocs = []string{
	`<html><body><div id="x" class="a"><span class="a">t</span><p><span></span><div class="a b"></div></p><!--c--><span id="y"></span></div><section><div><div><span class="a"></span></div></div></section></body></html>`,
	`<html><body><div><div><div><div><span></span></div></div></div></div><span></span><span class="a"></span><div></div></body></html>`,
	`<html><body>text<div class="a"></div>more<!--x--><span></span><p class="a"><b></b><b class="a"></b></p></body></html>`,
}

func checkEquivalence(t *testing.T, docs [][]*html.Node, selector string) {
	t.Helper()
	sel, err := ParseGroup(selector)
	if err != nil {
		t.Fatalf("ParseGroup(%q): %v", selector, err)
	}
	for di, nodes := range docs {
		for ni, n := range nodes {
			got := sel.Match(n)
			want := naiveGroup(sel, n)
			if got != want {
				t.Fatalf("selector %q doc %d node %d (%v %q): Match=%v, naive=%v",
					selector, di, ni, n.Type, n.Data, got, want)
			}
		}
	}
}

// TestMatchEquivalenceOracle compares memoized matching against the
// naive algorithm on enumerated selectors and small documents.
func TestMatchEquivalenceOracle(t *testing.T) {
	var docs [][]*html.Node
	for _, doc := range equivalenceDocs {
		docs = append(docs, allNodes(MustParseHTML(doc)))
	}

	compounds := []string{"div", "span", "*", ".a", "#x", "div.a", ":not(.a)", ":is(div, span)"}
	combinators := []string{" ", " > ", " + ", " ~ "}

	// Chains of up to three compounds.
	for _, c1 := range compounds {
		checkEquivalence(t, docs, c1)
		for _, comb1 := range combinators {
			for _, c2 := range compounds {
				checkEquivalence(t, docs, c1+comb1+c2)
				for _, comb2 := range combinators {
					for _, c3 := range compounds {
						checkEquivalence(t, docs, c1+comb1+c2+comb2+c3)
					}
				}
			}
		}
	}

	// :has and :haschild with up to three steps and every leading
	// combinator.
	steps := []string{"div", "span", "*", ".a"}
	leads := []string{"", "> ", "+ ", "~ "}
	for _, name := range []string{"has", "haschild"} {
		for _, lead := range leads {
			for _, s1 := range steps {
				checkEquivalence(t, docs, fmt.Sprintf("div:%s(%s%s)", name, lead, s1))
				for _, comb1 := range combinators {
					for _, s2 := range steps {
						checkEquivalence(t, docs, fmt.Sprintf("div:%s(%s%s%s%s)", name, lead, s1, comb1, s2))
						for _, comb2 := range combinators {
							for _, s3 := range steps {
								checkEquivalence(t, docs, fmt.Sprintf("*:%s(%s%s%s%s%s%s)", name, lead, s1, comb1, s2, comb2, s3))
							}
						}
					}
				}
			}
		}
	}

	// Named tricky cases: mixed combinators where greedy
	// nearest-match shortcuts fail, anchored :has, never-matching
	// leftmost/rightmost compounds, nested groups, nth-of.
	for _, selector := range []string{
		"a > b c", "div > p span", "div + span ~ p", "div ~ span + p",
		"div > div > span", "x * *", "div * x", "x ~ * ~ *",
		"div:has(> p span)", "div:has(~ span)", "div:has(+ span div)",
		"div:haschild(p span)", "div:haschild(> p > span)",
		"div:not(:has(span))", "div:is(:has(span), .a)",
		":nth-child(2 of div.a)", ":nth-last-child(1 of span)",
		"div:has(:not(span))", "*:has(* :not(div))",
		"body > :not(div) span", "div, section span, x ~ *",
	} {
		checkEquivalence(t, docs, selector)
	}
}

func chainDoc(depth int) (root, innermost *html.Node) {
	root = &html.Node{Type: html.ElementNode, Data: "div"}
	cur := root
	for i := 0; i < depth; i++ {
		n := &html.Node{Type: html.ElementNode, Data: "div"}
		cur.AppendChild(n)
		cur = n
	}
	return root, cur
}

func flatDoc(width int) (parent, target *html.Node) {
	parent = &html.Node{Type: html.ElementNode, Data: "div"}
	for i := 0; i < width; i++ {
		parent.AppendChild(&html.Node{Type: html.ElementNode, Data: "div"})
	}
	target = &html.Node{Type: html.ElementNode, Data: "div"}
	parent.AppendChild(target)
	return parent, target
}

// TestMatchChainComplexity is a regression test for combinatorial
// backtracking in descendant/general-sibling/:has matching. The
// never-matching leftmost compound forces exploring every chain;
// without memoization these cases do not finish. Ceilings are
// generous (the gap is orders of magnitude) to stay CI-safe.
func TestMatchChainComplexity(t *testing.T) {
	for _, tc := range []struct{ depth, k int }{{60, 30}, {200, 100}} {
		_, innermost := chainDoc(tc.depth)
		_, flatTarget := flatDoc(tc.depth)
		anchor, _ := chainDoc(tc.depth)
		// :haschild's chain must match the child, so the blowup case
		// is an anchor deep in the document: the child has depth+1
		// ancestors for the never-matching leftmost compound.
		_, deepInnermost := chainDoc(tc.depth + 1)
		deepAnchor := deepInnermost.Parent

		cases := []struct {
			name     string
			selector string
			target   *html.Node
		}{
			{"descendant", "x" + strings.Repeat(" *", tc.k), innermost},
			{"sibling", "x" + strings.Repeat(" ~ *", tc.k), flatTarget},
			{"has", ":has(" + strings.Repeat("* ", tc.k) + "x)", anchor},
			{"haschild", ":haschild(x" + strings.Repeat(" *", tc.k) + ")", deepAnchor},
		}
		for _, c := range cases {
			sel := MustCompile(c.selector)
			start := time.Now()
			if sel.Match(c.target) {
				t.Errorf("depth=%d k=%d %s: matched, want no match", tc.depth, tc.k, c.name)
			}
			if elapsed := time.Since(start); elapsed > 2*time.Second {
				t.Errorf("depth=%d k=%d %s: took %v, want well under 2s", tc.depth, tc.k, c.name, elapsed)
			}
		}

		// Positive controls must still match, and fast.
		if !MustCompile("div" + strings.Repeat(" *", tc.k)).Match(innermost) {
			t.Errorf("depth=%d k=%d positive descendant: no match, want match", tc.depth, tc.k)
		}
		if !MustCompile(":has(" + strings.Repeat("* ", tc.k) + "div)").Match(anchor) {
			t.Errorf("depth=%d k=%d positive has: no match, want match", tc.depth, tc.k)
		}
	}
}

// TestMatchConcurrentSharedSelector exercises concurrent Match on
// one compiled selector; the memo is per-call, so this must be
// race-free under `go test -race`.
func TestMatchConcurrentSharedSelector(t *testing.T) {
	_, innermost := chainDoc(40)
	sel := MustCompile("x" + strings.Repeat(" *", 20))
	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 50; j++ {
				if sel.Match(innermost) {
					t.Error("matched, want no match")
					return
				}
			}
		}()
	}
	wg.Wait()
}

func BenchmarkMatchDescendantChain(b *testing.B) {
	_, innermost := chainDoc(60)
	sel := MustCompile("x" + strings.Repeat(" *", 30))
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		if sel.Match(innermost) {
			b.Fatal("matched, want no match")
		}
	}
}

func BenchmarkMatchSiblingChain(b *testing.B) {
	_, target := flatDoc(60)
	sel := MustCompile("x" + strings.Repeat(" ~ *", 30))
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		if sel.Match(target) {
			b.Fatal("matched, want no match")
		}
	}
}

func BenchmarkMatchHasChain(b *testing.B) {
	anchor, _ := chainDoc(60)
	sel := MustCompile(":has(" + strings.Repeat("* ", 30) + "x)")
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		if sel.Match(anchor) {
			b.Fatal("matched, want no match")
		}
	}
}

func BenchmarkMatchShortSelector(b *testing.B) {
	_, innermost := chainDoc(30)
	sel := MustCompile("div *")
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		if !sel.Match(innermost) {
			b.Fatal("no match, want match")
		}
	}
}
