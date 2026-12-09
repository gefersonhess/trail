package core

import (
	"context"
	"fmt"
	"path"
	"strings"
)

// CallSite is a call a language found by reading a function's body: the
// calling function, the name it calls, and the line. Qualified is a call
// through a selector, such as x.Name() or pkg.Name(), rather than Name().
type CallSite struct {
	Caller    NodeID
	Name      string
	Qualified bool
	Line      Line
}

// IndexedFile is one file of the head: its functions and the calls they make.
type IndexedFile struct {
	Path      string
	Functions []Function
	Calls     []CallSite
}

// NameIndex finds callers by name, for when no language server can resolve
// calls. It's a guess, and every call it returns says so: its source is
// EdgeNameMatch. Two rules keep the guess close:
//
//   - a method is only reached through a selector, x.Name();
//   - a bare Name() only reaches a function in the same directory, which in
//     Go is the same package.
//
// A call to any method or function of that name still matches, whatever its
// receiver or package.
type NameIndex struct {
	byName map[string][]indexedCall
}

var _ CallFinder = (*NameIndex)(nil)

type indexedCall struct {
	caller Node
	site   CallSite
}

func NewNameIndex(files []IndexedFile) *NameIndex {
	ix := &NameIndex{byName: map[string][]indexedCall{}}
	for _, file := range files {
		callers := map[NodeID]Node{}
		for _, fn := range file.Functions {
			callers[fn.ID] = nodeOf(fn, file.Path, NodeContext)
		}
		for _, site := range file.Calls {
			caller, ok := callers[site.Caller]
			if !ok {
				continue
			}
			ix.byName[site.Name] = append(ix.byName[site.Name], indexedCall{caller: caller, site: site})
		}
	}
	return ix
}

func (ix *NameIndex) Callers(ctx context.Context, fn Node) ([]Call, error) {
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("matching callers by name: %w", err)
	}
	name, method := calledName(fn.Short)
	dir := path.Dir(fn.Path)
	var calls []Call
	for _, c := range ix.byName[name] {
		if method && !c.site.Qualified {
			continue
		}
		if !method && !c.site.Qualified && path.Dir(c.caller.Path) != dir {
			continue
		}
		calls = append(calls, Call{Caller: c.caller, At: c.site.Line, Source: EdgeNameMatch})
	}
	return calls, nil
}

// calledName is the name a call to a function with this short name uses,
// and whether it's a method: Service.Create is called as x.Create().
func calledName(short string) (string, bool) {
	if i := strings.LastIndexByte(short, '.'); i >= 0 {
		return short[i+1:], true
	}
	return short, false
}
