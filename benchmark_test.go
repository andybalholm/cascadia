package cascadia

import (
	"strings"
	"testing"

	"golang.org/x/net/html"
)

func MustParseHTML(doc string) *html.Node {
	dom, err := html.Parse(strings.NewReader(doc))
	if err != nil {
		panic(err)
	}
	return dom
}

var selector = MustCompile(`div.matched`)
var doc = `<!DOCTYPE html>
<html>
<body>
<div class="matched">
  <div>
    <div class="matched"></div>
    <div class="matched"></div>
    <div class="matched"></div>
    <div class="matched"></div>
    <div class="matched"></div>
    <div class="matched"></div>
    <div class="matched"></div>
    <div class="matched"></div>
    <div class="matched"></div>
    <div class="matched"></div>
    <div class="matched"></div>
    <div class="matched"></div>
    <div class="matched"></div>
    <div class="matched"></div>
    <div class="matched"></div>
    <div class="matched"></div>
  </div>
</div>
</body>
</html>
`
var dom = MustParseHTML(doc)

func BenchmarkMatchAll(b *testing.B) {
	var matches []*html.Node
	for i := 0; i < b.N; i++ {
		matches = selector.MatchAll(dom)
	}
	_ = matches
}

func BenchmarkNthSiblings(b *testing.B) {
	doc := MustParseHTML("<ul>" + strings.Repeat("<li class=a></li>", 1000) + "</ul>")
	for _, selector := range []string{"li:first-child", "li:nth-last-child(3)", "li:nth-child(-n+5 of .a)", "li:nth-child(odd)"} {
		b.Run(selector, func(b *testing.B) {
			s := MustCompile(selector)
			for b.Loop() {
				QueryAll(doc, s)
			}
		})
	}
}

func BenchmarkAttributeValue(b *testing.B) {
	n := &html.Node{Type: html.ElementNode, Attr: []html.Attribute{
		{Key: "type", Val: "TeXt"},
		{Key: "href", Val: "HTTPS://example.org/" + strings.Repeat("Dir/", 32) + "File.PDF"},
	}}
	for _, selector := range []string{`[type=text]`, `[href^="https:" i]`, `[href$=".pdf" i]`, `[href$=".PDF" s]`} {
		b.Run(selector, func(b *testing.B) {
			s := MustCompile(selector)
			for b.Loop() {
				s.Match(n)
			}
		})
	}
}
