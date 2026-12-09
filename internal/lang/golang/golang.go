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

func (Language) Server() core.ServerSpec {
	return core.ServerSpec{Command: "gopls"}
}

// Functions lists the functions and methods declared in src, the contents of
// file. A function's id is qualified by its file's directory, which is unique
// within a repository where package names are not; at the repository root the
// package name stands in. Syntax errors don't stop it: tree-sitter recovers,
// and every function it can still find is listed.
func (Language) Functions(file string, src []byte) ([]core.Function, error) {
	parser := sitter.NewParser()
	defer parser.Close()
	if err := parser.SetLanguage(sitter.NewLanguage(grammar.Language())); err != nil {
		return nil, fmt.Errorf("loading go grammar: %w", err)
	}
	tree := parser.Parse(src, nil)
	if tree == nil {
		return nil, errParse
	}
	defer tree.Close()
	root := tree.RootNode()
	if root == nil {
		return nil, errParse
	}

	pkg := packageName(root, src)
	qualifier := path.Dir(file)
	if qualifier == "." {
		qualifier = pkg
	}

	var functions []core.Function
	inits := 0
	for i := range root.NamedChildCount() {
		decl := root.NamedChild(i)
		if decl == nil {
			continue
		}
		short, ok := declName(decl, src)
		if !ok || short == "_" {
			continue
		}
		name := short
		if short == "init" && decl.Kind() == "function_declaration" {
			inits++
			name = fmt.Sprintf("init@%s#%d", path.Base(file), inits)
		}
		start, startOK := line(decl.StartPosition().Row)
		end, endOK := line(decl.EndPosition().Row)
		if !startOK || !endOK {
			return nil, errParse
		}
		functions = append(functions, core.Function{
			ID:      core.NodeID(id + ":" + qualifier + "." + name),
			Short:   short,
			Package: pkg,
			Start:   start,
			End:     end,
		})
	}
	return functions, nil
}

func declName(decl *sitter.Node, src []byte) (string, bool) {
	name := decl.ChildByFieldName("name")
	if name == nil || name.IsMissing() {
		return "", false
	}
	switch decl.Kind() {
	case "function_declaration":
		return name.Utf8Text(src), true
	case "method_declaration":
		receiver, ok := receiverType(decl.ChildByFieldName("receiver"), src)
		if !ok {
			return "", false
		}
		return receiver + "." + name.Utf8Text(src), true
	}
	return "", false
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
