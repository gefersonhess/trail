package golang_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gefersonhess/trail-server/internal/core"
	"github.com/gefersonhess/trail-server/internal/lang/golang"
)

func TestLanguage(t *testing.T) {
	t.Parallel()
	var lang golang.Language

	assert.Equal(t, "go", lang.ID())
	assert.True(t, lang.Matches("internal/api/users.go"))
	assert.True(t, lang.Matches("internal/api/users_test.go"))
	assert.False(t, lang.Matches("go.mod"))
	assert.False(t, lang.Matches("README.md"))
	assert.Equal(t, "gopls", lang.Server().Command)
}

func TestFunctions(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		file string
		src  string
		want []core.Function
	}{
		{
			name: "functions and methods with their lines",
			file: "internal/api/users.go",
			src: `package api

func CreateUser() error {
	return nil
}

func (s *Service) Create() {}

func (s Service) Name() string { return "" }
`,
			want: []core.Function{
				{ID: "go:internal/api.CreateUser", Short: "CreateUser", Package: "api", Kind: core.KindFunction, Start: 3, End: 5},
				{ID: "go:internal/api.Service.Create", Short: "Service.Create", Package: "api", Kind: core.KindMethod, Start: 7, End: 7},
				{ID: "go:internal/api.Service.Name", Short: "Service.Name", Package: "api", Kind: core.KindMethod, Start: 9, End: 9},
			},
		},
		{
			name: "generics",
			file: "stack/stack.go",
			src: `package stack

func (s *Stack[T]) Push(v T) {}

func Map[T, U any](in []T, f func(T) U) []U { return nil }
`,
			want: []core.Function{
				{ID: "go:stack.Stack.Push", Short: "Stack.Push", Package: "stack", Kind: core.KindMethod, Start: 3, End: 3},
				{ID: "go:stack.Map", Short: "Map", Package: "stack", Kind: core.KindFunction, Start: 5, End: 5},
			},
		},
		{
			name: "at the root the package name qualifies",
			file: "main.go",
			src:  "package main\n\nfunc main() {}\n",
			want: []core.Function{{ID: "go:main.main", Short: "main", Package: "main", Kind: core.KindFunction, Start: 3, End: 3}},
		},
		{
			name: "several init functions stay distinct, blank ones are skipped",
			file: "cmd/app/setup.go",
			src:  "package main\n\nfunc init() {}\n\nfunc init() {}\n\nfunc _() {}\n",
			want: []core.Function{
				{ID: "go:cmd/app.init@setup.go#1", Short: "init", Package: "main", Kind: core.KindFunction, Start: 3, End: 3},
				{ID: "go:cmd/app.init@setup.go#2", Short: "init", Package: "main", Kind: core.KindFunction, Start: 5, End: 5},
			},
		},
		{
			name: "function literals are part of the function that holds them",
			file: "a/a.go",
			src:  "package a\n\nfunc Outer() {\n\tf := func() {}\n\tf()\n}\n",
			want: []core.Function{{ID: "go:a.Outer", Short: "Outer", Package: "a", Kind: core.KindFunction, Start: 3, End: 6}},
		},
		{
			name: "a syntax error inside a body doesn't hide the other functions",
			file: "a/a.go",
			src:  "package a\n\nfunc Good() {}\n\nfunc Broken() {\n\tx :=\n}\n\nfunc AlsoGood() {}\n",
			want: []core.Function{
				{ID: "go:a.Good", Short: "Good", Package: "a", Kind: core.KindFunction, Start: 3, End: 3},
				{ID: "go:a.Broken", Short: "Broken", Package: "a", Kind: core.KindFunction, Start: 5, End: 7},
				{ID: "go:a.AlsoGood", Short: "AlsoGood", Package: "a", Kind: core.KindFunction, Start: 9, End: 9},
			},
		},
		{
			name: "everything in a _test.go file is a test",
			file: "a/a_test.go",
			src:  "package a\n\nfunc TestA(t *testing.T) {}\n",
			want: []core.Function{{ID: "go:a.TestA", Short: "TestA", Package: "a", Kind: core.KindFunction, Start: 3, End: 3, Test: true}},
		},
		{
			name: "types, constants and variables, one per name",
			file: "a/types.go",
			src: `package a

type User struct {
	Name string
}

type (
	ID    = string
	Set[T comparable] map[T]struct{}
)

const maxName = 64

const (
	low, high = 1, 2
	_         = 3
)

var errEmpty = errors.New("empty")

var (
	a, b int
)
`,
			want: []core.Function{
				{ID: "go:a.User", Short: "User", Package: "a", Kind: core.KindType, Start: 3, End: 5},
				{ID: "go:a.ID", Short: "ID", Package: "a", Kind: core.KindType, Start: 8, End: 8},
				{ID: "go:a.Set", Short: "Set", Package: "a", Kind: core.KindType, Start: 9, End: 9},
				{ID: "go:a.maxName", Short: "maxName", Package: "a", Kind: core.KindConst, Start: 12, End: 12},
				{ID: "go:a.low", Short: "low", Package: "a", Kind: core.KindConst, Start: 15, End: 15},
				{ID: "go:a.high", Short: "high", Package: "a", Kind: core.KindConst, Start: 15, End: 15},
				{ID: "go:a.errEmpty", Short: "errEmpty", Package: "a", Kind: core.KindVar, Start: 19, End: 19},
				{ID: "go:a.a", Short: "a", Package: "a", Kind: core.KindVar, Start: 22, End: 22},
				{ID: "go:a.b", Short: "b", Package: "a", Kind: core.KindVar, Start: 22, End: 22},
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := golang.Language{}.Functions(tt.file, []byte(tt.src))

			require.NoError(t, err)
			for i := range got {
				got[i].NameAt = core.Position{}
			}
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestFunctions_NameAt(t *testing.T) {
	t.Parallel()
	src := "package a\n\nfunc Plain() {}\n\nfunc (s *Stack[T]) Push(v T) {}\n\nfunc (c *Café) Brew() {}\n"
	tests := []struct {
		name string
		id   core.NodeID
		want core.Position
	}{
		{name: "a function", id: "go:a.Plain", want: core.Position{Line: 3, Column: 5}},
		{name: "a method with a generic receiver", id: "go:a.Stack.Push", want: core.Position{Line: 5, Column: 19}},
		{name: "a method after non-ASCII text counts bytes", id: "go:a.Café.Brew", want: core.Position{Line: 7, Column: 16}},
	}
	functions, err := golang.Language{}.Functions("a/a.go", []byte(src))
	require.NoError(t, err)
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			for _, fn := range functions {
				if fn.ID == tt.id {
					assert.Equal(t, tt.want, fn.NameAt)
					return
				}
			}
			require.FailNow(t, "no such function", tt.id)
		})
	}
}

func FuzzFunctions(f *testing.F) {
	f.Add("package a\n\nfunc (s *Stack[T]) Push(v T) {}\n")
	f.Add("package a\n\nfunc Broken( {\n")
	f.Add("\x00\xff")
	f.Fuzz(func(t *testing.T, src string) {
		functions, err := golang.Language{}.Functions("a/a.go", []byte(src))
		require.NoError(t, err)
		for _, fn := range functions {
			assert.LessOrEqual(t, fn.Start, fn.End)
			assert.Positive(t, int(fn.Start))
		}
	})
}

func TestIsTest(t *testing.T) {
	t.Parallel()
	var lang golang.Language

	assert.True(t, lang.IsTest("svc/svc_test.go"))
	assert.False(t, lang.IsTest("svc/svc.go"))
	assert.False(t, lang.IsTest("svc/testdata.go"))
}
