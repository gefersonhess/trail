package golang

import (
	"errors"
	"fmt"
	"math"
	"path"
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"
	grammar "github.com/tree-sitter/tree-sitter-go/bindings/go"

	"github.com/gefersonhess/trail-server/internal/core"
)

const id = "go"

var errParse = errors.New("go source could not be parsed")

// Language is Go. The zero value is ready to use, and safe for concurrent
// use: each call parses with its own parser.
type Language struct{}

func (Language) ID() string {
	return id
}

func (Language) Matches(file string) bool {
	return strings.HasSuffix(file, ".go")
}

func (Language) IsTest(file string) bool {
	return strings.HasSuffix(file, "_test.go")
}

func (Language) Server() core.ServerSpec {
	return core.ServerSpec{Command: "gopls"}
}

// Functions lists the functions, methods, and top-level types, constants and
// variables declared in src, the contents of file, one for each name: low and
// high in const low, high = 1, 2 are two. A declaration's id is qualified by its file's directory, which is unique
// within a repository where package names are not; at the repository root the
// package name stands in. Syntax errors don't stop it: tree-sitter recovers,
// and every function it can still find is listed.
func (Language) Functions(file string, src []byte) ([]core.Function, error) {
	var functions []core.Function
	err := eachDeclaration(file, src, func(fn core.Function, _ *sitter.Node) error {
		functions = append(functions, fn)
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("listing go functions: %w", err)
	}
	return functions, nil
}

// CallSites lists the calls inside each function of src, by the name they
// call: Create for create(), svc.Create() and s.store.Create() alike. It's
// what name matching works from when no language server can resolve calls.
// Calls inside a function literal belong to the function that holds it;
// calls outside any function, such as in a package-level var, are left out.
func (Language) CallSites(file string, src []byte) ([]core.CallSite, error) {
	var sites []core.CallSite
	err := eachDeclaration(file, src, func(fn core.Function, decl *sitter.Node) error {
		if !fn.Kind.Callable() {
			return nil
		}
		body := decl.ChildByFieldName("body")
		if body == nil {
			return nil
		}
		calls, err := callsIn(body, src)
		if err != nil {
			return err
		}
		for _, c := range calls {
			c.Caller = fn.ID
			sites = append(sites, c)
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("listing go call sites: %w", err)
	}
	return sites, nil
}

// eachDeclaration parses src and calls visit with each declaration and its
// syntax node, while the tree that node points into is still alive.
func eachDeclaration(file string, src []byte, visit func(core.Function, *sitter.Node) error) error {
	parser := sitter.NewParser()
	defer parser.Close()
	if err := parser.SetLanguage(sitter.NewLanguage(grammar.Language())); err != nil {
		return fmt.Errorf("loading go grammar: %w", err)
	}
	tree := parser.Parse(src, nil)
	if tree == nil {
		return errParse
	}
	defer tree.Close()
	root := tree.RootNode()
	if root == nil {
		return errParse
	}

	pkg := packageName(root, src)
	qualifier := path.Dir(file)
	if qualifier == "." {
		qualifier = pkg
	}
	inits := 0
	for i := range root.NamedChildCount() {
		decl := root.NamedChild(i)
		if decl == nil {
			continue
		}
		for _, d := range declared(decl, src) {
			if d.short == "_" {
				continue
			}
			name := d.short
			if d.short == "init" && d.kind == core.KindFunction {
				inits++
				name = fmt.Sprintf("init@%s#%d", path.Base(file), inits)
			}
			start, startOK := line(d.node.StartPosition().Row)
			end, endOK := line(d.node.EndPosition().Row)
			nameAt, nameOK := position(d.name.StartPosition())
			if !startOK || !endOK || !nameOK {
				return errParse
			}
			fn := core.Function{
				ID:      core.NodeID(id + ":" + qualifier + "." + name),
				Short:   d.short,
				Package: pkg,
				Kind:    d.kind,
				Start:   start,
				End:     end,
				NameAt:  nameAt,
			}
			if err := visit(fn, d.node); err != nil {
				return err
			}
		}
	}
	return nil
}

// callsIn finds every call expression under body, depth first.
func callsIn(body *sitter.Node, src []byte) ([]core.CallSite, error) {
	var sites []core.CallSite
	stack := []*sitter.Node{body}
	for len(stack) > 0 {
		n := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if callee := calleeOf(n); callee != nil {
			if name, qualified, ok := calledName(callee, src); ok && name != "" {
				at, ok := line(n.StartPosition().Row)
				if !ok {
					return nil, errParse
				}
				sites = append(sites, core.CallSite{Name: name, Qualified: qualified, Line: at})
			}
		}
		for i := n.NamedChildCount(); i > 0; i-- {
			if child := n.NamedChild(i - 1); child != nil {
				stack = append(stack, child)
			}
		}
	}
	return sites, nil
}

// calleeOf returns the expression a call calls, or nil if n isn't a call.
// tree-sitter can't tell a generic call such as Map[int](x) from a conversion
// to a generic type, and parses both as a conversion; conversions to generic
// types are rare, so they count as calls.
func calleeOf(n *sitter.Node) *sitter.Node {
	switch n.Kind() {
	case "call_expression":
		return n.ChildByFieldName("function")
	case "type_conversion_expression":
		if typ := n.ChildByFieldName("type"); typ != nil && typ.Kind() == "generic_type" {
			return typ
		}
	}
	return nil
}

// calledName reads the name a call's function expression ends in, and
// whether it's reached through a selector.
func calledName(fn *sitter.Node, src []byte) (name string, qualified bool, ok bool) {
	for fn != nil {
		switch fn.Kind() {
		case "identifier":
			return fn.Utf8Text(src), false, true
		case "selector_expression":
			field := fn.ChildByFieldName("field")
			if field == nil {
				return "", false, false
			}
			return field.Utf8Text(src), true, true
		case "parenthesized_expression":
			fn = fn.NamedChild(0)
		case "index_expression":
			fn = fn.ChildByFieldName("operand")
		case "generic_type":
			fn = fn.ChildByFieldName("type")
		case "type_identifier":
			return fn.Utf8Text(src), false, true
		case "qualified_type":
			name := fn.ChildByFieldName("name")
			if name == nil {
				return "", false, false
			}
			return name.Utf8Text(src), true, true
		default:
			return "", false, false
		}
	}
	return "", false, false
}

// declaration is one name a top-level declaration declares. node spans it:
// the whole function, or the one spec of a grouped type, const or var.
type declaration struct {
	short string
	kind  core.Kind
	name  *sitter.Node
	node  *sitter.Node
}

func declared(decl *sitter.Node, src []byte) []declaration {
	switch decl.Kind() {
	case "function_declaration":
		name := decl.ChildByFieldName("name")
		if name == nil || name.IsMissing() {
			return nil
		}
		return []declaration{{short: name.Utf8Text(src), kind: core.KindFunction, name: name, node: decl}}
	case "method_declaration":
		name := decl.ChildByFieldName("name")
		receiver, ok := receiverType(decl.ChildByFieldName("receiver"), src)
		if name == nil || name.IsMissing() || !ok {
			return nil
		}
		return []declaration{{short: receiver + "." + name.Utf8Text(src), kind: core.KindMethod, name: name, node: decl}}
	case "type_declaration":
		return specs(decl, src, core.KindType)
	case "const_declaration":
		return specs(decl, src, core.KindConst)
	case "var_declaration":
		return specs(decl, src, core.KindVar)
	}
	return nil
}

// specs lists the names each spec under decl declares; a parenthesised var
// group nests its specs one level deeper, in a var_spec_list.
func specs(decl *sitter.Node, src []byte, kind core.Kind) []declaration {
	var out []declaration
	for i := range decl.NamedChildCount() {
		spec := decl.NamedChild(i)
		if spec == nil {
			continue
		}
		switch spec.Kind() {
		case "var_spec_list":
			out = append(out, specs(spec, src, kind)...)
		case "type_spec", "type_alias", "const_spec", "var_spec":
			cursor := spec.Walk()
			for _, name := range spec.ChildrenByFieldName("name", cursor) {
				if name.IsMissing() || !name.IsNamed() {
					continue
				}
				out = append(out, declaration{short: name.Utf8Text(src), kind: kind, name: &name, node: spec})
			}
			cursor.Close()
		}
	}
	return out
}

// receiverType finds the type name in a receiver such as (s *Stack[T]).
func receiverType(receiver *sitter.Node, src []byte) (string, bool) {
	if receiver == nil {
		return "", false
	}
	param := receiver.NamedChild(0)
	if param == nil {
		return "", false
	}
	typ := param.ChildByFieldName("type")
	for typ != nil {
		switch typ.Kind() {
		case "type_identifier":
			return typ.Utf8Text(src), true
		case "pointer_type", "parenthesized_type":
			typ = typ.NamedChild(0)
		case "generic_type":
			typ = typ.ChildByFieldName("type")
		default:
			return "", false
		}
	}
	return "", false
}

func packageName(root *sitter.Node, src []byte) string {
	for i := range root.NamedChildCount() {
		child := root.NamedChild(i)
		if child == nil || child.Kind() != "package_clause" {
			continue
		}
		if name := child.NamedChild(0); name != nil {
			return name.Utf8Text(src)
		}
	}
	return ""
}

func line(row uint) (core.Line, bool) {
	if row >= math.MaxInt32 {
		return 0, false
	}
	return core.Line(row) + 1, true
}

func position(p sitter.Point) (core.Position, bool) {
	at, ok := line(p.Row)
	if !ok || p.Column >= math.MaxInt32 {
		return core.Position{}, false
	}
	return core.Position{Line: at, Column: int(p.Column)}, true
}
