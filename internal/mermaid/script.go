package mermaid

import (
	"errors"
	"strings"
	"unicode"
)

var errScript = errors.New("its text is in a script the diagram font doesn't have")

// drawable are the scripts Liberation Sans covers. A letter outside them
// would leave an empty label, so its diagram isn't drawn at all.
var drawable = []*unicode.RangeTable{unicode.Latin, unicode.Greek, unicode.Cyrillic, unicode.Hebrew, unicode.Common, unicode.Inherited}

func readable(source string) error {
	for _, c := range source {
		if unicode.IsLetter(c) && !unicode.In(c, drawable...) {
			return errScript
		}
	}
	return nil
}

// pictographs are emoji and the marks that combine them. The font has none
// but the suits, notes, faces and planets in fontPictographs.
var pictographs = &unicode.RangeTable{
	R16: []unicode.Range16{
		{Lo: 0x200D, Hi: 0x200D, Stride: 1},
		{Lo: 0x231A, Hi: 0x23FF, Stride: 1},
		{Lo: 0x2600, Hi: 0x27BF, Stride: 1},
		{Lo: 0x2B00, Hi: 0x2BFF, Stride: 1},
		{Lo: 0xFE00, Hi: 0xFE0F, Stride: 1},
	},
	R32: []unicode.Range32{{Lo: 0x1F000, Hi: 0x1FAFF, Stride: 1}},
}

const fontPictographs = "☺☻☼☿♀♁♂♃♄♅♆♇♠♣♥♦♩♪♫♬♯"

// blankPictographs leaves a space where resvg would draw an empty box. It
// works on the finished SVG, so labels keep their size and a diagram that
// names a node with an emoji still parses.
func blankPictographs(svg string) string {
	return strings.Map(func(c rune) rune {
		if unicode.Is(pictographs, c) && !strings.ContainsRune(fontPictographs, c) {
			return ' '
		}
		return c
	}, svg)
}
