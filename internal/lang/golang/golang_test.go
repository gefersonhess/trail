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
				{ID: "go:internal/api.CreateUser", Short: "CreateUser", Package: "api", Start: 3, End: 5},
				{ID: "go:internal/api.Service.Create", Short: "Service.Create", Package: "api", Start: 7, End: 7},
				{ID: "go:internal/api.Service.Name", Short: "Service.Name", Package: "api", Start: 9, End: 9},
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
				{ID: "go:stack.Stack.Push", Short: "Stack.Push", Package: "stack", Start: 3, End: 3},
				{ID: "go:stack.Map", Short: "Map", Package: "stack", Start: 5, End: 5},
			},
		},
		{
			name: "at the root the package name qualifies",
			file: "main.go",
			src:  "package main\n\nfunc main() {}\n",
			want: []core.Function{{ID: "go:main.main", Short: "main", Package: "main", Start: 3, End: 3}},
		},
		{
			name: "several init functions stay distinct, blank ones are skipped",
			file: "cmd/app/setup.go",
			src:  "package main\n\nfunc init() {}\n\nfunc init() {}\n\nfunc _() {}\n",
			want: []core.Function{
				{ID: "go:cmd/app.init@setup.go#1", Short: "init", Package: "main", Start: 3, End: 3},
				{ID: "go:cmd/app.init@setup.go#2", Short: "init", Package: "main", Start: 5, End: 5},
			},
		},
		{
			name: "function literals are part of the function that holds them",
			file: "a/a.go",
			src:  "package a\n\nfunc Outer() {\n\tf := func() {}\n\tf()\n}\n",
			want: []core.Function{{ID: "go:a.Outer", Short: "Outer", Package: "a", Start: 3, End: 6}},
		},
		{
			name: "a syntax error inside a body doesn't hide the other functions",
			file: "a/a.go",
			src:  "package a\n\nfunc Good() {}\n\nfunc Broken() {\n\tx :=\n}\n\nfunc AlsoGood() {}\n",
			want: []core.Function{
				{ID: "go:a.Good", Short: "Good", Package: "a", Start: 3, End: 3},
				{ID: "go:a.Broken", Short: "Broken", Package: "a", Start: 5, End: 7},
				{ID: "go:a.AlsoGood", Short: "AlsoGood", Package: "a", Start: 9, End: 9},
			},
		},
		{
			name: "no functions",
			file: "a/types.go",
			src:  "package a\n\ntype T struct{}\n",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := golang.Language{}.Functions(tt.file, []byte(tt.src))

			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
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
