// Package java is the Java language: its declarations, tests, public API,
// dependencies and language server.
package java

import (
	"errors"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"
	grammar "github.com/tree-sitter/tree-sitter-java/bindings/go"

	"github.com/gefersonhess/trail/internal/core"
)

const id = "java"

var errParse = errors.New("java source could not be parsed")

// Language is Java. The zero value is ready to use, and safe for concurrent
// use: each call parses with its own parser.
type Language struct{}

func (Language) ID() string {
	return id
}

func (Language) Matches(file string) bool {
	return path.Ext(file) == ".java"
}

// Server is jdtls, and only where a review may run the repository's build. A
// Gradle project runs its build script when jdtls reads it, and a pom.xml can
// name a jar for jdtls to load, which a pull request can bring along
// (ADR 0034, ADR 0038).
func (Language) Server() core.ServerSpec {
	return core.ServerSpec{RunBuild: &core.ServerSpec{
		Command:      "jdtls",
		DataFlag:     "-data",
		ListProjects: "java.project.getAll",
		Agent: &core.ServerAgent{
			ListClasspath: "java.project.getClasspaths",
			Jar:           "lombok-[0-9]*.jar",
			Arg:           "--jvm-arg=-javaagent:",
		},
		Exit: &oldJava,
		InitOptions: map[string]any{"settings": map[string]any{"java": map[string]any{
			"import": map[string]any{"gradle": map[string]any{
				"enabled": true,
				// The Gradle daemon outlives jdtls, by three hours unless told otherwise.
				"arguments": []string{"-Dorg.gradle.daemon.idletimeout=20000"},
			}},
		}}},
		BuildFiles:  []string{manifest, "build.gradle", "build.gradle.kts", "settings.gradle", "settings.gradle.kts"},
		ReloadFiles: []string{"*.gradle", "*.gradle.kts", "gradle.properties", "gradle-wrapper.properties", "*.versions.toml"},
	}}
}

// oldJava is jdtls started by a Java it's too new for. It asks for the version
// it needs as an OSGi requirement.
var oldJava = core.ServerExit{
	Log:    regexp.MustCompile(`See the log file\s+(\S.*\.log)`),
	Cause:  regexp.MustCompile(`(?s)java\.version=(\d+).*?Unresolved requirement[^\n]*osgi\.ee=JavaSE\)\(version=(\d+)\)`),
	Reason: "jdtls needs Java $2 to run and got Java $1: set JAVA_HOME to a newer one",
}

// sourceSet finds a file's folder of sources: main in src/main/java.
var sourceSet = regexp.MustCompile(`(?:^|/)src/([^/]+)/java/`)

// testName matches the class names Maven runs as tests.
var testName = regexp.MustCompile(`^((Test|IT)[A-Z0-9_].*|.*(Test|Tests|TestCase|IT|ITCase))\.java$`)

// IsTest goes by the source folder, src/main or another beside it such as
// src/test or src/it, and by the file's name where there is none.
func (Language) IsTest(file string) bool {
	if set := sourceSet.FindStringSubmatch(file); set != nil {
		return set[1] != "main"
	}
	return testName.MatchString(path.Base(file))
}

// Functions lists the types, fields, methods and constructors declared in src,
// the contents of file. A type ends where its body starts, so a change inside
// it is a change to a member and not to the type. What a method declares in
// its own body belongs to it. An id is qualified by the file's folder, and a
// method's has its parameter types, which tell overloads apart.
func (Language) Functions(file string, src []byte) ([]core.Function, error) {
	parser := sitter.NewParser()
	defer parser.Close()
	if err := parser.SetLanguage(sitter.NewLanguage(grammar.Language())); err != nil {
		return nil, fmt.Errorf("loading java grammar: %w", err)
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
	r := &reader{src: src, prefix: id + ":", pkg: path.Base(path.Dir(file)), test: Language{}.IsTest(file), blocks: map[string]int{}}
	if dir := path.Dir(file); dir != "." {
		r.prefix += dir + "."
	}
	if err := r.members(root, scope{public: true}); err != nil {
		return nil, fmt.Errorf("listing java functions: %w", err)
	}
	return r.out, nil
}

type reader struct {
	src    []byte
	prefix string
	pkg    string
	test   bool
	blocks map[string]int
	out    []core.Function
}

// scope is what is around a declaration: the types it's inside, outermost
// first, whether all of them are public, and the parameters of the record
// it's directly in.
type scope struct {
	types  []string
	public bool
	// implicit is true in an interface, whose members are public unless they
	// say otherwise.
	implicit bool
	record   *sitter.Node
}

func (r *reader) members(body *sitter.Node, in scope) error {
	for i := range body.NamedChildCount() {
		member := body.NamedChild(i)
		if member == nil {
			continue
		}
		if err := r.member(member, in); err != nil {
			return err
		}
	}
	return nil
}

func (r *reader) member(member *sitter.Node, in scope) error {
	name := member.ChildByFieldName("name")
	switch member.Kind() {
	case "package_declaration":
		if last := member.NamedChild(member.NamedChildCount() - 1); last != nil {
			full := r.text(last)
			r.pkg = full[strings.LastIndexByte(full, '.')+1:]
		}
	case "class_declaration", "interface_declaration", "enum_declaration", "record_declaration", "annotation_type_declaration":
		return r.typ(member, name, in)
	case "method_declaration", "constructor_declaration", "compact_constructor_declaration":
		return r.method(member, name, in)
	case "field_declaration", "constant_declaration":
		return r.fields(member, in)
	case "enum_constant":
		return r.add(declaration{node: member, name: name, end: name, kind: core.KindConst, public: in.public, runs: enumRuns(member)}, in)
	case "static_initializer":
		return r.block(member, "static {}", in)
	case "block":
		return r.block(member, "{}", in)
	case "enum_body_declarations":
		return r.members(member, in)
	}
	return nil
}

func (r *reader) typ(node, name *sitter.Node, in scope) error {
	body := node.ChildByFieldName("body")
	if name == nil || name.IsMissing() || body == nil {
		return nil
	}
	public := in.public && r.isPublic(node, in)
	if err := r.add(declaration{node: node, name: name, end: body, kind: core.KindType, public: public}, in); err != nil {
		return err
	}
	inside := scope{
		types:    append(in.types[:len(in.types):len(in.types)], r.text(name)),
		public:   public,
		implicit: node.Kind() == "interface_declaration" || node.Kind() == "annotation_type_declaration",
	}
	if node.Kind() == "record_declaration" {
		inside.record = node.ChildByFieldName("parameters")
	}
	return r.members(body, inside)
}

func (r *reader) method(node, name *sitter.Node, in scope) error {
	parameters := node.ChildByFieldName("parameters")
	if node.Kind() == "compact_constructor_declaration" {
		parameters = in.record
	}
	return r.add(declaration{
		node: node, name: name, end: node.ChildByFieldName("body"), kind: core.KindMethod,
		public: in.public && r.isPublic(node, in), parameters: "(" + r.parameterTypes(parameters) + ")",
	}, in)
}

// block adds an initializer block. A type can have several, so an id has its
// block's number from the second on.
func (r *reader) block(node *sitter.Node, name string, in scope) error {
	short := strings.Join(append(in.types[:len(in.types):len(in.types)], name), ".")
	r.blocks[short]++
	block := core.NodeID(r.prefix + strings.ReplaceAll(short, " ", ""))
	f := core.Function{ID: block, Short: short, Package: r.pkg, Kind: core.KindMethod, Test: r.test, Runs: core.RunsOnItsOwn, Signature: strings.TrimSuffix(name, " {}")}
	if n := r.blocks[short]; n > 1 {
		f.ID, f.Name = block+core.NodeID(strconv.Itoa(n)), block
	}
	return r.place(f, node, node, node.EndPosition())
}

// valueRuns tells a value that holds code, which runs when the value is used,
// from any other, which is worked out once.
func valueRuns(value *sitter.Node) core.RunsWhen {
	switch {
	case value == nil:
		return core.RunsWhenCalled
	case holdsCode(value):
		return core.RunsWhenUsed
	}
	return core.RunsOnItsOwn
}

func enumRuns(constant *sitter.Node) core.RunsWhen {
	if constant.ChildByFieldName("body") != nil {
		return core.RunsWhenUsed
	}
	return valueRuns(constant.ChildByFieldName("arguments"))
}

func holdsCode(node *sitter.Node) bool {
	switch node.Kind() {
	case "lambda_expression", "method_reference", "class_body":
		return true
	}
	for i := range node.NamedChildCount() {
		if child := node.NamedChild(i); child != nil && holdsCode(child) {
			return true
		}
	}
	return false
}

func (r *reader) fields(node *sitter.Node, in scope) error {
	kind := core.KindVar
	if words := r.modifiers(node); in.implicit || slices.Contains(words, "static") && slices.Contains(words, "final") {
		kind = core.KindConst
	}
	cursor := node.Walk()
	defer cursor.Close()
	for _, declarator := range node.ChildrenByFieldName("declarator", cursor) {
		name := declarator.ChildByFieldName("name")
		if err := r.add(declaration{
			node: node, name: name, end: name, kind: kind, public: in.public && r.isPublic(node, in),
			runs: valueRuns(declarator.ChildByFieldName("value")),
		}, in); err != nil {
			return err
		}
	}
	return nil
}

// declaration is one thing a member declares. Its signature stops at end: a
// body, or the name when what follows isn't part of the API.
type declaration struct {
	node, name, end *sitter.Node
	kind            core.Kind
	public          bool
	parameters      string
	runs            core.RunsWhen
}

func (r *reader) add(d declaration, in scope) error {
	if d.name == nil || d.name.IsMissing() {
		return nil
	}
	short := strings.Join(append(in.types[:len(in.types):len(in.types)], r.text(d.name)), ".")
	f := core.Function{
		ID:        core.NodeID(r.prefix + short + d.parameters),
		Short:     short,
		Package:   r.pkg,
		Kind:      d.kind,
		Runs:      d.runs,
		Test:      r.test,
		Public:    d.public,
		Signature: r.signature(d),
	}
	if d.parameters != "" {
		f.Name = core.NodeID(r.prefix + short)
	}
	last := d.node.EndPosition()
	if d.kind == core.KindType {
		last = d.end.StartPosition()
	}
	return r.place(f, d.node, d.name, last)
}

// place adds f, which is from the start of node to last with its name at name.
func (r *reader) place(f core.Function, node, name *sitter.Node, last sitter.Point) error {
	start, startOK := core.LineAt(node.StartPosition().Row)
	end, endOK := core.LineAt(last.Row)
	nameAt, nameOK := core.PositionAt(name.StartPosition().Row, name.StartPosition().Column)
	if !startOK || !endOK || !nameOK {
		return errParse
	}
	f.Start, f.End, f.NameAt = start, end, nameAt
	r.out = append(r.out, f)
	return nil
}

// signature is the declaration's text without its annotations, comments and
// body.
func (r *reader) signature(d declaration) string {
	text := strings.Join(r.modifiers(d.node), " ") + " "
	from, to := d.node.StartByte(), d.node.EndByte()
	switch {
	case d.end == nil:
	case d.end.Id() == d.name.Id():
		to = d.name.EndByte()
	default:
		to = d.end.StartByte()
	}
	for i := range d.node.ChildCount() {
		child := d.node.Child(i)
		if child == nil || child.StartByte() >= to {
			break
		}
		switch child.Kind() {
		case "modifiers", "line_comment", "block_comment", ",", ";":
		case "variable_declarator":
			if child.EndByte() >= d.name.StartByte() {
				continue
			}
		default:
			continue
		}
		text += string(r.src[from:child.StartByte()]) + " "
		from = child.EndByte()
	}
	if from < to {
		text += string(r.src[from:to])
	}
	return tidy(text)
}

var (
	afterOpen   = regexp.MustCompile(`\(\s+`)
	beforeClose = regexp.MustCompile(`\s+([),;])`)
)

// tidy puts text on one line, without the spaces line breaks leave inside
// parentheses.
func tidy(text string) string {
	text = strings.Join(strings.Fields(text), " ")
	return beforeClose.ReplaceAllString(afterOpen.ReplaceAllString(text, "("), "$1")
}

// modifiers are the declaration's keywords, such as public and static, without
// its annotations.
func (r *reader) modifiers(node *sitter.Node) []string {
	first := node.Child(0)
	if first == nil || first.Kind() != "modifiers" {
		return nil
	}
	var words []string
	for i := range first.ChildCount() {
		if word := first.Child(i); word != nil && !word.IsNamed() {
			words = append(words, r.text(word))
		}
	}
	return words
}

// isPublic counts protected as public: a subclass outside the package can use
// it.
func (r *reader) isPublic(node *sitter.Node, in scope) bool {
	words := r.modifiers(node)
	if in.implicit {
		return !slices.Contains(words, "private")
	}
	return slices.Contains(words, "public") || slices.Contains(words, "protected")
}

func (r *reader) parameterTypes(parameters *sitter.Node) string {
	if parameters == nil {
		return ""
	}
	var types []string
	for i := range parameters.NamedChildCount() {
		parameter := parameters.NamedChild(i)
		if parameter == nil {
			continue
		}
		switch parameter.Kind() {
		case "formal_parameter":
			types = append(types, r.compact(parameter.ChildByFieldName("type"))+r.compact(parameter.ChildByFieldName("dimensions")))
		case "spread_parameter":
			for j := range parameter.NamedChildCount() {
				if typ := parameter.NamedChild(j); typ != nil && typ.Kind() != "modifiers" {
					types = append(types, r.compact(typ)+"...")
					break
				}
			}
		}
	}
	return strings.Join(types, ",")
}

func (r *reader) compact(node *sitter.Node) string {
	return strings.Join(strings.Fields(r.text(node)), "")
}

func (r *reader) text(node *sitter.Node) string {
	if node == nil {
		return ""
	}
	return node.Utf8Text(r.src)
}
