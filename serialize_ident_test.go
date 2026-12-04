package cascadia

import "testing"

// Type selectors and attribute names containing escaped characters must
// serialize back to an equivalent selector.
func TestSerializeEscapedTypeAndAttributeNames(t *testing.T) {
	for _, input := range []string{
		`a\ b`,
		`\31 a`,
		`a\.b`,
		`a\:b`,
		`[a\:b]`,
		`[a\ b="c"]`,
		`[\31 a="c"]`,
		`x\,y[a\.b~="c"]`,
	} {
		t.Run(input, func(t *testing.T) {
			sel, err := ParseGroup(input)
			if err != nil {
				t.Fatal(err)
			}
			out := sel.String()
			again, err := ParseGroup(out)
			if err != nil {
				t.Fatalf("serialized form %q does not reparse: %v", out, err)
			}
			if again.String() != out {
				t.Errorf("not stable: %q -> %q -> %q", input, out, again.String())
			}
		})
	}
}

// Names containing whitespace or other control characters (written as hex
// escapes) must serialize back to an equivalent selector.
func TestSerializeControlCharactersInNames(t *testing.T) {
	for _, input := range []string{
		`.a\9 b`,
		`#a\a b`,
		`a\d b`,
		`.a\c b`,
		`.\1 x`,
		`.x\7f`,
		`[a\9 b]`,
		`[a\9 b="c"]`,
		`:lang(en\9 us)`,
		`:lang(\)x)`,
	} {
		t.Run(input, func(t *testing.T) {
			sel, err := ParseGroup(input)
			if err != nil {
				t.Fatal(err)
			}
			out := sel.String()
			again, err := ParseGroup(out)
			if err != nil {
				t.Fatalf("serialized form %q does not reparse: %v", out, err)
			}
			if again.String() != out {
				t.Errorf("not stable: %q -> %q -> %q", input, out, again.String())
			}
		})
	}
}
