// Package rust is the Rust language: its declarations, read with tree-sitter,
// its test rules, and rust-analyzer as its language server.
package rust

import (
	"cmp"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"unicode"

	sitter "github.com/tree-sitter/go-tree-sitter"
	grammar "github.com/tree-sitter/tree-sitter-rust/bindings/go"

	"github.com/gefersonhess/trail/internal/core"
)

const id = "rust"

var errParse = errors.New("rust source could not be parsed")

// Language is Rust. The zero value is ready to use, and safe for concurrent
// use: each call parses with its own parser.
type Language struct{}

func (Language) ID() string {
	return id
}

func (Language) Matches(file string) bool {
	return strings.HasSuffix(file, ".rs")
}

// IsTest reports whether file is a test file by its path, as Cargo and
// common practice lay them out: anything under a tests/ folder, and files
// named tests.rs, *_test.rs or *_tests.rs. Tests inside other files are told
// by their attributes, in Functions.
func (Language) IsTest(file string) bool {
	if strings.HasPrefix(file, "tests/") || strings.Contains(file, "/tests/") {
		return true
	}
	base := path.Base(file)
	return base == "tests.rs" || strings.HasSuffix(base, "_test.rs") || strings.HasSuffix(base, "_tests.rs")
}

// Server is rust-analyzer without what runs the repository's own code: build
// scripts, macros, cargo check, and the files that name a program to start.
// The RunBuild server has it all (ADR 0035).
func (Language) Server() core.ServerSpec {
	off := map[string]any{"enable": false}
	return core.ServerSpec{
		Command: "rust-analyzer",
		InitOptions: map[string]any{
			"cargo":       map[string]any{"buildScripts": off},
			"procMacro":   off,
			"checkOnSave": false,
		},
		LeaveOut: []string{
			".cargo", "rust-toolchain", "rust-toolchain.toml",
			"rust-project.json", ".rust-project.json", "rust-analyzer.toml",
		},
		Unseen:    "macros, build scripts and .cargo/config.toml need run_build on",
		RunBuild:  &core.ServerSpec{Command: "rust-analyzer", Libraries: libraries},
		Libraries: libraries,
	}
}

func libraries() []string {
	home, _ := os.UserHomeDir()
	cargo := cmp.Or(os.Getenv("CARGO_HOME"), filepath.Join(home, ".cargo"))
	rustup := cmp.Or(os.Getenv("RUSTUP_HOME"), filepath.Join(home, ".rustup"))
	return []string{
		filepath.Join(cargo, "registry", "src"), filepath.Join(cargo, "git", "checkouts"),
		filepath.Join(rustup, "toolchains"), "/usr/lib/rustlib/src",
	}
}

// Functions lists the functions, methods, and the structs, enums, unions,
// traits, type aliases, constants and statics declared in src, the contents
// of file, at the top level or in inline modules. A declaration's id is
// qualified by its file's module path, src/auth/hash for src/auth/hash.rs and
// src/auth for src/auth/mod.rs, since a Rust module is a file. Methods are
// Type.method; one in a trait impl has the trait in its id, so Display's and
// Debug's fmt for one type stay apart, and an item under a #[cfg(...)] has that
// in its id, since a file can declare it once for each. A function is a test if it has a test
// attribute (#[test], #[tokio::test], #[rstest], #[test_case]), sits in a
// #[cfg(test)] module or one named tests, or is in a test file.
func (l Language) Functions(file string, src []byte) ([]core.Function, error) {
	parser := sitter.NewParser()
	defer parser.Close()
	if err := parser.SetLanguage(sitter.NewLanguage(grammar.Language())); err != nil {
		return nil, fmt.Errorf("loading rust grammar: %w", err)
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
	module := strings.TrimSuffix(strings.TrimSuffix(file, ".rs"), "/mod")
	r := reader{src: src, qualifier: module, pkg: packageOf(module)}
	if err := r.items(root, scope{test: l.IsTest(file)}); err != nil {
		return nil, fmt.Errorf("listing rust functions: %w", err)
	}
	return r.out, nil
}

type reader struct {
	src       []byte
	qualifier string
	pkg       string
	out       []core.Function
}

// scope is where an item sits: the inline modules and type or trait above it,
// and whether everything in it is a test.
type scope struct {
	modules []string
	owner   string
	idOwner string
	test    bool
	// cfgs are the conditions on everything in it, each as cfg(...).
	cfgs []string
}

func (r *reader) items(list *sitter.Node, in scope) error {
	testAttribute := false
	var cfgs []string
	for i := range list.NamedChildCount() {
		item := list.NamedChild(i)
		if item == nil {
			continue
		}
		switch item.Kind() {
		case "attribute_item":
			attribute := strings.Join(strings.Fields(r.text(item.NamedChild(0))), " ")
			testAttribute = testAttribute || isTestAttribute(attribute)
			if isCondition(attribute) {
				cfgs = append(cfgs, attribute)
			}
			continue
		case "line_comment", "block_comment":
			continue
		}
		test := in.test || testAttribute
		at := in
		at.cfgs = slices.Concat(in.cfgs, cfgs)
		testAttribute, cfgs = false, nil
		if err := r.item(item, at, test); err != nil {
			return err
		}
	}
	return nil
}

func (r *reader) item(item *sitter.Node, in scope, test bool) error {
	name := item.ChildByFieldName("name")
	switch item.Kind() {
	case "function_item":
		kind := core.KindFunction
		if in.owner != "" {
			kind = core.KindMethod
		}
		return r.add(item, name, in, kind, test)
	case "struct_item", "enum_item", "union_item", "type_item":
		return r.add(item, name, in, core.KindType, test)
	case "const_item":
		return r.add(item, name, in, core.KindConst, test)
	case "static_item":
		return r.add(item, name, in, core.KindVar, test)
	case "trait_item":
		if err := r.add(item, name, in, core.KindType, test); err != nil {
			return err
		}
		if name == nil {
			return nil
		}
		trait := r.text(name)
		return r.body(item, scope{modules: in.modules, owner: trait, idOwner: trait, test: test, cfgs: in.cfgs})
	case "impl_item":
		typ := baseType(item.ChildByFieldName("type"))
		if typ == nil {
			return nil
		}
		owner := r.text(typ)
		idOwner := owner
		if trait := item.ChildByFieldName("trait"); trait != nil {
			idOwner = owner + "<" + strings.Join(strings.Fields(r.text(trait)), "") + ">"
		}
		return r.body(item, scope{modules: in.modules, owner: owner, idOwner: idOwner, test: test, cfgs: in.cfgs})
	case "mod_item":
		if name == nil {
			return nil
		}
		module := r.text(name)
		inner := scope{modules: append(in.modules[:len(in.modules):len(in.modules)], module), test: test || module == "tests", cfgs: in.cfgs}
		return r.body(item, inner)
	}
	return nil
}

func (r *reader) body(item *sitter.Node, in scope) error {
	body := item.ChildByFieldName("body")
	if body == nil {
		return nil
	}
	return r.items(body, in)
}

func (r *reader) add(item, name *sitter.Node, in scope, kind core.Kind, test bool) error {
	if name == nil || name.IsMissing() {
		return nil
	}
	prefix := strings.Join(in.modules, ".")
	short, idShort := r.text(name), r.text(name)
	if in.owner != "" {
		short, idShort = in.owner+"."+short, in.idOwner+"."+idShort
	}
	if prefix != "" {
		short, idShort = prefix+"."+short, prefix+"."+idShort
	}
	var base core.NodeID
	if len(in.cfgs) > 0 {
		base = core.NodeID(id + ":" + r.qualifier + "." + idShort)
	}
	needs := make([]string, len(in.cfgs))
	for i, cfg := range in.cfgs {
		idShort += "@" + cfg
		needs[i] = strings.TrimSuffix(strings.TrimPrefix(cfg, "cfg("), ")")
	}
	start, startOK := core.LineAt(item.StartPosition().Row)
	end, endOK := core.LineAt(item.EndPosition().Row)
	nameAt, nameOK := core.PositionAt(name.StartPosition().Row, name.StartPosition().Column)
	if !startOK || !endOK || !nameOK {
		return errParse
	}
	signature := core.Signature([]byte(r.text(item)))
	r.out = append(r.out, core.Function{
		ID:        core.NodeID(id + ":" + r.qualifier + "." + idShort),
		Name:      base,
		Short:     short,
		Package:   r.pkg,
		Kind:      kind,
		Start:     start,
		End:       end,
		NameAt:    nameAt,
		Condition: strings.Join(needs, " && "),
		Test:      test,
		Public:    strings.HasPrefix(signature, "pub "),
		Signature: signature,
	})
	return nil
}

func (r *reader) text(n *sitter.Node) string {
	if n == nil {
		return ""
	}
	return n.Utf8Text(r.src)
}

// baseType finds the named type an impl is for: Store in &Store, Store<T>,
// or crate::store::Store.
func baseType(n *sitter.Node) *sitter.Node {
	for n != nil {
		switch n.Kind() {
		case "reference_type", "pointer_type", "generic_type":
			n = n.ChildByFieldName("type")
		case "scoped_type_identifier":
			n = n.ChildByFieldName("name")
		default:
			return n
		}
	}
	return nil
}

func words(arguments string) []string {
	return strings.FieldsFunc(arguments, func(r rune) bool {
		return r != '_' && !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
}

// isCondition reports whether an attribute is a cfg about more than being
// under test, which every build is or isn't.
func isCondition(attribute string) bool {
	arguments, ok := strings.CutPrefix(attribute, "cfg(")
	return ok && slices.ContainsFunc(words(arguments), func(w string) bool {
		return !slices.Contains([]string{"test", "not", "all", "any"}, w)
	})
}

// isTestAttribute is true for test, tokio::test, rstest, test_case(..) and
// cfg(test), given an attribute's text inside #[...]; cfg(not(test)) is not.
func isTestAttribute(attribute string) bool {
	name, arguments, _ := strings.Cut(attribute, "(")
	name = strings.TrimSpace(name)
	if name == "cfg" {
		hasTest, hasNot := false, false
		for _, w := range words(arguments) {
			hasTest = hasTest || w == "test"
			hasNot = hasNot || w == "not"
		}
		return hasTest && !hasNot
	}
	if i := strings.LastIndex(name, "::"); i >= 0 {
		name = name[i+len("::"):]
	}
	return name == "test" || name == "rstest" || name == "test_case"
}

// packageOf names a module for display: the file's own name, or for lib.rs
// and main.rs the crate's folder, "crate" at the repository root.
func packageOf(module string) string {
	base := path.Base(module)
	if base != "lib" && base != "main" {
		return base
	}
	dir := path.Dir(module)
	if path.Base(dir) == "src" {
		dir = path.Dir(dir)
	}
	if dir == "." || dir == "/" {
		return "crate"
	}
	return path.Base(dir)
}
