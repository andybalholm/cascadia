package cascadia

import (
	"fmt"
	"strconv"
	"strings"
)

// implements the reverse operation Sel -> string

var specialCharReplacer *strings.Replacer

func init() {
	var pairs []string
	for _, s := range ",!\"#$%&'()*+ -./:;<=>?@[\\]^`{|}~" {
		pairs = append(pairs, string(s), "\\"+string(s))
	}
	specialCharReplacer = strings.NewReplacer(pairs...)
}

// escape escapes special characters in an identifier (tag, attribute, ID or class name).
// A leading digit and control characters (including whitespace) are written as
// hex escapes, since a backslash in front of them does not escape them.
func escape(s string) string {
	var b strings.Builder
	start := 0
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c < 0x20 || c == 0x7f || i == 0 && '0' <= c && c <= '9' {
			b.WriteString(specialCharReplacer.Replace(s[start:i]))
			fmt.Fprintf(&b, `\%x `, c)
			start = i + 1
		}
	}
	b.WriteString(specialCharReplacer.Replace(s[start:]))
	return b.String()
}

func (c tagSelector) String() string {
	return escape(c.tag)
}

func (c idSelector) String() string {
	return "#" + escape(c.id)
}

func (c classSelector) String() string {
	return "." + escape(c.class)
}

// Escape characters that cannot appear literally inside a double-quoted CSS string.
var quotedStringReplacer = strings.NewReplacer(
	`\`, `\\`,
	`"`, `\"`,
	"\n", `\a `,
	"\r", `\d `,
	"\f", `\c `,
)

func (c attrSelector) String() string {
	val := c.val
	if c.operation == "#=" {
		val = c.regexp.String()
	} else if c.operation != "" {
		val = fmt.Sprintf(`"%s"`, quotedStringReplacer.Replace(val))
	}

	ignoreCase := ""

	// write the flag only where it differs from the default for the attribute
	if c.operation != "" {
		switch c.sensitivity {
		case caseInsensitive:
			ignoreCase = " i"
		case caseSensitive:
			if htmlCaseInsensitiveAttributes[toLowerASCII(c.key)] {
				ignoreCase = " s"
			}
		}
	}

	return fmt.Sprintf(`[%s%s%s%s]`, escape(c.key), c.operation, val, ignoreCase)
}

func (c relativePseudoClassSelector) String() string {
	parts := make([]string, len(c.rels))
	for i, r := range c.rels {
		var part strings.Builder
		for j, step := range r.steps {
			if j > 0 {
				part.WriteByte(' ')
			}
			if j > 0 || r.explicitCombinator {
				part.WriteByte(step.combinator)
				part.WriteByte(' ')
			}
			part.WriteString(step.sel.String())
		}
		parts[i] = part.String()
	}
	return fmt.Sprintf(":%s(%s)", c.name, strings.Join(parts, ", "))
}

func (c notPseudoClassSelector) String() string {
	return fmt.Sprintf(":not(%s)", c.match.String())
}

func (c isPseudoClassSelector) String() string {
	name := "is"
	if c.where {
		name = "where"
	}
	return fmt.Sprintf(":%s(%s)", name, c.match.String())
}

func (c containsPseudoClassSelector) String() string {
	s := "contains"
	if c.own {
		s += "Own"
	}
	return fmt.Sprintf(`:%s("%s")`, s, quotedStringReplacer.Replace(c.value))
}

func (c regexpPseudoClassSelector) String() string {
	s := "matches"
	if c.own {
		s += "Own"
	}
	return fmt.Sprintf(":%s(%s)", s, c.regexp.String())
}

func (c nthPseudoClassSelector) String() string {
	if c.a == 0 && c.b == 1 && c.of == nil { // special cases
		s := ":first-"
		if c.last {
			s = ":last-"
		}
		if c.ofType {
			s += "of-type"
		} else {
			s += "child"
		}
		return s
	}
	var name string
	switch [2]bool{c.last, c.ofType} {
	case [2]bool{true, true}:
		name = "nth-last-of-type"
	case [2]bool{true, false}:
		name = "nth-last-child"
	case [2]bool{false, true}:
		name = "nth-of-type"
	case [2]bool{false, false}:
		name = "nth-child"
	}
	s := fmt.Sprintf("+%d", c.b)
	if c.b < 0 { // avoid +-8 invalid syntax
		s = strconv.Itoa(c.b)
	}
	if c.of != nil {
		return fmt.Sprintf(":%s(%dn%s of %s)", name, c.a, s, c.of.String())
	}
	return fmt.Sprintf(":%s(%dn%s)", name, c.a, s)
}

func (c onlyChildPseudoClassSelector) String() string {
	if c.ofType {
		return ":only-of-type"
	}
	return ":only-child"
}

func (c inputPseudoClassSelector) String() string {
	return ":input"
}

func (c emptyElementPseudoClassSelector) String() string {
	return ":empty"
}

func (c rootPseudoClassSelector) String() string {
	return ":root"
}

func (c linkPseudoClassSelector) String() string {
	if c.anyLink {
		return ":any-link"
	}
	return ":link"
}

func (c langPseudoClassSelector) String() string {
	return fmt.Sprintf(":lang(%s)", escape(c.lang))
}

func (c neverMatchSelector) String() string {
	return c.value
}

func (c enabledPseudoClassSelector) String() string {
	return ":enabled"
}

func (c disabledPseudoClassSelector) String() string {
	return ":disabled"
}

func (c checkedPseudoClassSelector) String() string {
	return ":checked"
}

func (c compoundSelector) String() string {
	if len(c.selectors) == 0 && c.pseudoElement == "" {
		return "*"
	}
	chunks := make([]string, len(c.selectors))
	for i, sel := range c.selectors {
		chunks[i] = sel.String()
	}
	s := strings.Join(chunks, "")
	if c.pseudoElement != "" {
		s += "::" + c.pseudoElement
	}
	return s
}

func (c chainSelector) String() string {
	var b strings.Builder
	for i, step := range c.steps {
		if i > 0 {
			// Byte-identical to the previous tree serialization,
			// including three spaces around a descendant combinator.
			b.WriteByte(' ')
			b.WriteByte(step.combinator)
			b.WriteByte(' ')
		}
		b.WriteString(step.compound.String())
	}
	return b.String()
}

func (c SelectorGroup) String() string {
	ck := make([]string, len(c))
	for i, s := range c {
		ck[i] = s.String()
	}
	return strings.Join(ck, ", ")
}
