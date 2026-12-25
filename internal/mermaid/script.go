package mermaid

import (
	"errors"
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
