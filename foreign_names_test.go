package cascadia

import (
	"strings"
	"testing"

	"golang.org/x/net/html"
)

const foreignDoc = `<html><head><title>t</title></head><body>` +
	`<svg viewBox="0 0 100 100" preserveAspectRatio="none">` +
	`<foreignObject id="F"></foreignObject>` +
	`<animate attributeName="href"></animate>` +
	`<animateTransform></animateTransform>` +
	`<feImage></feImage>` +
	`<clipPath></clipPath>` +
	`<script>var a = 1;</script>` +
	`<g definitionurl="lower"></g>` +
	`</svg>` +
	`<math><mi definitionURL="x">y</mi></math>` +
	`<script>var b = 2;</script>` +
	`</body></html>`

func countMatches(t *testing.T, root *html.Node, sel string) int {
	t.Helper()
	s, err := ParseGroup(sel)
	if err != nil {
		t.Fatalf("ParseGroup(%q): %v", sel, err)
	}
	return len(QueryAll(root, s))
}

func TestUnqualifiedAttributeNamespace(t *testing.T) {
	root, err := html.Parse(strings.NewReader(`<svg xml:lang="fr">
		<a xlink:href="old"></a>
		<a xlink:href="old" href="new"></a>
	</svg><a href="old"></a>`))
	if err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		selector string
		want     int
	}{
		{"a[href]", 2},
		{`a[href="old"]`, 1},
		{`a[href!="old"]`, 2},
		{`svg a[href^="o"]`, 0},
		{`svg a[href="new"]`, 1},
		{"svg[lang]", 0},
		{"a:link", 3},
		{"a:lang(fr)", 2},
	} {
		if got := countMatches(t, root, tc.selector); got != tc.want {
			t.Errorf("%s: got %d matches, want %d", tc.selector, got, tc.want)
		}
	}
}

func TestForeignNamesMatch(t *testing.T) {
	root, err := html.Parse(strings.NewReader(foreignDoc))
	if err != nil {
		t.Fatal(err)
	}

	for _, sel := range []string{
		"foreignObject", "animateTransform", "feImage", "clipPath",
		"[viewBox]", "[attributeName]", "[preserveAspectRatio]",
	} {
		if got := countMatches(t, root, sel); got != 1 {
			t.Errorf("%s: got %d matches, want 1", sel, got)
		}
	}

	// A differently-cased spelling does not match a foreign name.
	for _, sel := range []string{"foreignobject", "FOREIGNOBJECT", "[viewbox]"} {
		if got := countMatches(t, root, sel); got != 0 {
			t.Errorf("%s: got %d matches, want 0", sel, got)
		}
	}

	// [definitionURL] matches the MathML element that carries it, not the
	// SVG element whose attribute the parser lowercased.
	if got := countMatches(t, root, "[definitionURL]"); got != 1 {
		t.Errorf("[definitionURL]: got %d matches, want 1", got)
	}
	s, err := ParseGroup("[definitionURL]")
	if err != nil {
		t.Fatal(err)
	}
	if m := QueryAll(root, s); len(m) == 1 && m[0].Data != "mi" {
		t.Errorf("[definitionURL] matched <%s>, want <mi>", m[0].Data)
	}

	// HTML controls: tag selectors still match HTML elements in any case.
	if got := countMatches(t, root, "script"); got != 2 {
		t.Errorf("script: got %d matches, want 2", got)
	}
	if got := countMatches(t, root, "SCRIPT"); got != 1 {
		t.Errorf("SCRIPT: got %d matches, want 1 (the HTML script only)", got)
	}

	// The removal list from the report now removes the foreignObject.
	if got := countMatches(t, root,
		"script, foreignObject, animate, animateTransform, feImage, iframe, object, embed"); got != 6 {
		t.Errorf("removal list: got %d matches, want 6", got)
	}
}
