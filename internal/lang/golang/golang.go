package golang

import (
	"bytes"
	"errors"
	"fmt"
	"go/build"
	"go/token"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"
	grammar "github.com/tree-sitter/tree-sitter-go/bindings/go"

	"github.com/gefersonhess/trail/internal/core"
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
	return core.ServerSpec{Command: "gopls", NotInBuild: "no package metadata for file", Libraries: libraries}
}

func libraries() []string {
	gopath := filepath.SplitList(build.Default.GOPATH)
	folders := make([]string, 0, len(gopath)+2)
	for _, dir := range gopath {
		folders = append(folders, filepath.Join(dir, "pkg", "mod"))
	}
	if cache := os.Getenv("GOMODCACHE"); cache != "" {
		folders = append(folders, cache)
	}
	if program, err := exec.LookPath("go"); err == nil {
		if resolved, err := filepath.EvalSymlinks(program); err == nil {
			folders = append(folders, filepath.Join(filepath.Dir(filepath.Dir(resolved)), "src"))
		}
	}
	return folders
}

// Functions lists the functions, methods, and top-level types, constants and
// variables declared in src, the contents of file, one for each name: low and
// high in const low, high = 1, 2 are two. A declaration's id is qualified by
// its file's directory, which is unique within a repository where package
// names are not; at the repository root the package name stands in. One in a
// file with a build condition has the file's name in its id too, since another
// file can declare the same name for other builds. Syntax
// errors don't stop it: tree-sitter recovers, and every declaration it can
// still find is listed.
func (Language) Functions(file string, src []byte) ([]core.Function, error) {
	functions, err := declarations(file, src)
	if err != nil {
		return nil, fmt.Errorf("listing go functions: %w", err)
	}
	return functions, nil
}

func declarations(file string, src []byte) ([]core.Function, error) {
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
	test := Language{}.IsTest(file)
	inits := 0
	needs := condition(file, src)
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
			var base core.NodeID
			if needs != "" {
				base = core.NodeID(id + ":" + qualifier + "." + d.short)
				name += "@" + path.Base(file)
			}
			if d.short == "init" && d.kind == core.KindFunction {
				inits++
				name = fmt.Sprintf("init@%s#%d", path.Base(file), inits)
			}
			start, startOK := core.LineAt(d.node.StartPosition().Row)
			end, endOK := core.LineAt(d.node.EndPosition().Row)
			nameAt, nameOK := core.PositionAt(d.name.StartPosition().Row, d.name.StartPosition().Column)
			if !startOK || !endOK || !nameOK {
				return nil, errParse
			}
			functions = append(functions, core.Function{
				ID:        core.NodeID(id + ":" + qualifier + "." + name),
				Name:      base,
				Short:     d.short,
				Package:   pkg,
				Kind:      d.kind,
				Start:     start,
				End:       end,
				NameAt:    nameAt,
				Condition: needs,
				Test:      test,
				Public:    isPublic(d.short),
				Signature: core.Signature(src[bytes.LastIndexByte(src[:d.node.StartByte()], '\n')+1 : d.node.EndByte()]),
			})
		}
	}
	return functions, nil
}

// isPublic is true for a capital letter, on a method's type too.
func isPublic(short string) bool {
	for part := range strings.SplitSeq(short, ".") {
		if !token.IsExported(part) {
			return false
		}
	}
	return true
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
