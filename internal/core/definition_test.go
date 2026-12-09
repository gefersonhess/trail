package core_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/gefersonhess/trail-server/internal/core"
)

func def(path, pkg, short string, start core.Line) core.Definition {
	return core.Definition{Path: path, Function: core.Function{Short: short, Package: pkg, Start: start, End: start + 2}}
}

func where(defs []core.Definition) []string {
	out := []string{}
	for _, d := range defs {
		out = append(out, d.Path+":"+d.Short)
	}
	return out
}

func TestRankDefinitions(t *testing.T) {
	t.Parallel()
	candidates := []core.Definition{
		def("store/db.go", "store", "DB.Save", 10),
		def("a/save.go", "a", "Save", 1),
		def("api/users.go", "api", "Save", 3),
		def("api/admin.go", "api", "Save", 7),
		def("auth/hash.go", "auth", "Hasher.Save", 4),
		def("internal/cache/cache.go", "cache", "Save", 9),
		def("api/users.go", "api", "SaveAll", 20),
		def("api/users.go", "api", "Saved", 30),
	}
	tests := []struct {
		name      string
		qualifier string
		from      string
		want      []string
	}{
		{
			name: "same file, then same directory, then by path and line",
			from: "api/users.go",
			want: []string{"api/users.go:Save", "api/admin.go:Save", "a/save.go:Save", "auth/hash.go:Hasher.Save", "internal/cache/cache.go:Save", "store/db.go:DB.Save"},
		},
		{
			name:      "a qualifier naming the method's type comes first",
			qualifier: "Hasher",
			from:      "api/users.go",
			want:      []string{"auth/hash.go:Hasher.Save", "api/users.go:Save", "api/admin.go:Save", "a/save.go:Save", "internal/cache/cache.go:Save", "store/db.go:DB.Save"},
		},
		{
			name:      "a qualifier naming the package comes first",
			qualifier: "cache",
			from:      "api/users.go",
			want:      []string{"internal/cache/cache.go:Save", "api/users.go:Save", "api/admin.go:Save", "a/save.go:Save", "auth/hash.go:Hasher.Save", "store/db.go:DB.Save"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, where(core.RankDefinitions(candidates, "Save", tt.qualifier, tt.from)))
		})
	}
}
