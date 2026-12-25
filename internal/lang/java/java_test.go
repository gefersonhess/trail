package java_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gefersonhess/trail/internal/core"
	"github.com/gefersonhess/trail/internal/lang/java"
)

func TestLanguage(t *testing.T) {
	t.Parallel()
	language := java.Language{}

	assert.Equal(t, "java", language.ID())
	assert.True(t, language.Matches("src/main/java/shop/Store.java"))
	assert.False(t, language.Matches("src/main/kotlin/shop/Store.kt"))
	assert.Empty(t, language.Server().Command, "reading a project can run its code")
	assert.Equal(t, "jdtls", language.Server().RunBuild.Command)
}

func TestIsTest(t *testing.T) {
	t.Parallel()
	tests := []struct {
		file string
		want bool
	}{
		{"src/test/java/shop/Fixtures.java", true},
		{"core/src/it/java/shop/Checkout.java", true},
		{"src/integrationTest/java/shop/Checkout.java", true},
		{"src/main/java/shop/LoadTest.java", false},
		{"core/src/main/java/shop/Store.java", false},
		{"src/java/shop/Store.java", false},
		{"src/shop/StoreTest.java", true},
		{"shop/StoreIT.java", true},
		{"shop/TestStore.java", true},
		{"shop/Testimonial.java", false},
		{"shop/ITransaction.java", false},
		{"Store.java", false},
	}
	for _, tt := range tests {
		t.Run(tt.file, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, java.Language{}.IsTest(tt.file))
		})
	}
}

type decl struct {
	ID    core.NodeID
	Short string
	Kind  core.Kind
	Start core.Line
	End   core.Line
}

func functions(t *testing.T, file, src string) []core.Function {
	t.Helper()
	got, err := java.Language{}.Functions(file, []byte(src))
	require.NoError(t, err)
	return got
}

func TestFunctions(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		file string
		src  string
		want []decl
	}{
		{
			name: "a class is its header, and its members are their own",
			file: "src/main/java/shop/Store.java",
			src: `package com.acme.shop;

@Repository
public class Store
        implements Saver {
    private static final int LIMIT = 3;
    private final String url;

    public Store(String url) {
        this.url = url;
    }

    @Override
    public void save(User user) {
        new Thread(new Runnable() {
            public void run() {}
        });
    }
}
`,
			want: []decl{
				{"java:src/main/java/shop.Store", "Store", core.KindType, 3, 5},
				{"java:src/main/java/shop.Store.LIMIT", "Store.LIMIT", core.KindConst, 6, 6},
				{"java:src/main/java/shop.Store.url", "Store.url", core.KindVar, 7, 7},
				{"java:src/main/java/shop.Store.Store(String)", "Store.Store", core.KindMethod, 9, 11},
				{"java:src/main/java/shop.Store.save(User)", "Store.save", core.KindMethod, 13, 18},
			},
		},
		{
			name: "overloads differ by their parameter types",
			file: "a/A.java",
			src: `class A {
    void f() {}
    void f(final java.util.List<User> u, @NonNull String[] a, int b[]) {}
    void f(Map<String, User> m, int... rest) {}
    void f(A this, long l) {}
}
`,
			want: []decl{
				{"java:a.A", "A", core.KindType, 1, 1},
				{"java:a.A.f()", "A.f", core.KindMethod, 2, 2},
				{"java:a.A.f(java.util.List<User>,String[],int[])", "A.f", core.KindMethod, 3, 3},
				{"java:a.A.f(Map<String,User>,int...)", "A.f", core.KindMethod, 4, 4},
				{"java:a.A.f(long)", "A.f", core.KindMethod, 5, 5},
			},
		},
		{
			name: "an interface's constants and methods, with a body or not",
			file: "a/Saver.java",
			src: `interface Saver {
    int LOW = 1, HIGH = 2;
    void save(User u);
    default void all() {}
}
`,
			want: []decl{
				{"java:a.Saver", "Saver", core.KindType, 1, 1},
				{"java:a.Saver.LOW", "Saver.LOW", core.KindConst, 2, 2},
				{"java:a.Saver.HIGH", "Saver.HIGH", core.KindConst, 2, 2},
				{"java:a.Saver.save(User)", "Saver.save", core.KindMethod, 3, 3},
				{"java:a.Saver.all()", "Saver.all", core.KindMethod, 4, 4},
			},
		},
		{
			name: "an enum's constants and members",
			file: "a/Color.java",
			src: `enum Color {
    RED(1),
    BLUE(2);
    Color(int code) {}
    int code() { return 0; }
}
`,
			want: []decl{
				{"java:a.Color", "Color", core.KindType, 1, 1},
				{"java:a.Color.RED", "Color.RED", core.KindConst, 2, 2},
				{"java:a.Color.BLUE", "Color.BLUE", core.KindConst, 3, 3},
				{"java:a.Color.Color(int)", "Color.Color", core.KindMethod, 4, 4},
				{"java:a.Color.code()", "Color.code", core.KindMethod, 5, 5},
			},
		},
		{
			name: "a record's compact constructor takes the record's parameters",
			file: "User.java",
			src: `record User(String name, int age) {
    User {
        name = name.trim();
    }
}
`,
			want: []decl{
				{"java:User", "User", core.KindType, 1, 1},
				{"java:User.User(String,int)", "User.User", core.KindMethod, 2, 4},
			},
		},
		{
			name: "nested types",
			file: "a/A.java",
			src: `class A {
    static class B {
        void f() {}
    }
}
`,
			want: []decl{
				{"java:a.A", "A", core.KindType, 1, 1},
				{"java:a.A.B", "A.B", core.KindType, 2, 2},
				{"java:a.A.B.f()", "A.B.f", core.KindMethod, 3, 3},
			},
		},
		{
			name: "initializer blocks, numbered from the second of a kind",
			file: "a/A.java",
			src: `class A {
    static {
        load();
    }
    { open(); }
    static { more(); }
    enum E { X; static { load(); } }
}
`,
			want: []decl{
				{"java:a.A", "A", core.KindType, 1, 1},
				{"java:a.A.static{}", "A.static {}", core.KindMethod, 2, 4},
				{"java:a.A.{}", "A.{}", core.KindMethod, 5, 5},
				{"java:a.A.static{}2", "A.static {}", core.KindMethod, 6, 6},
				{"java:a.A.E", "A.E", core.KindType, 7, 7},
				{"java:a.A.E.X", "A.E.X", core.KindConst, 7, 7},
				{"java:a.A.E.static{}", "A.E.static {}", core.KindMethod, 7, 7},
			},
		},
		{
			name: "a syntax error doesn't stop it",
			file: "a/A.java",
			src: `class A {
    void broken( {}
    void fine() {}
}
`,
			want: []decl{
				{"java:a.A", "A", core.KindType, 1, 1},
				{"java:a.A.broken()", "A.broken", core.KindMethod, 2, 2},
				{"java:a.A.fine()", "A.fine", core.KindMethod, 3, 3},
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := []decl{}
			for _, f := range functions(t, tt.file, tt.src) {
				got = append(got, decl{f.ID, f.Short, f.Kind, f.Start, f.End})
			}

			assert.Equal(t, tt.want, got)
		})
	}
}

func TestFunctions_WhenTheyRun(t *testing.T) {
	t.Parallel()
	tests := []struct {
		member string
		want   core.RunsWhen
	}{
		{"void f() { g(); }", core.RunsWhenCalled},
		{"int n;", core.RunsWhenCalled},
		{"Store store = new Store();", core.RunsOnItsOwn},
		{"static { g(); }", core.RunsOnItsOwn},
		{"{ g(); }", core.RunsOnItsOwn},
		{"Handler h = name -> g(name);", core.RunsWhenUsed},
		{"Handler h = this::g;", core.RunsWhenUsed},
		{"Handler h = new Handler() { public void run() { g(); } };", core.RunsWhenUsed},
		{"List<Handler> all = List.of(name -> g(name));", core.RunsWhenUsed},
	}
	for _, tt := range tests {
		t.Run(tt.member, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, functions(t, "a/A.java", "class A {\n"+tt.member+"\n}\n")[1].Runs)
		})
	}
	constants := functions(t, "a/E.java", "enum E {\nA,\nB(g()),\nC(n -> g(n)),\nD { void f() { g(); } };\n}\n")[1:]
	runs := []core.RunsWhen{}
	for _, c := range constants {
		runs = append(runs, c.Runs)
	}
	assert.Equal(t, []core.RunsWhen{core.RunsWhenCalled, core.RunsOnItsOwn, core.RunsWhenUsed, core.RunsWhenUsed}, runs)
}

func TestFunctions_Package(t *testing.T) {
	t.Parallel()

	assert.Equal(t, "shop", functions(t, "src/main/java/com/acme/shop/A.java", "package com.acme.shop;\nclass A {}\n")[0].Package)
	assert.Equal(t, "tools", functions(t, "tools/A.java", "class A {}\n")[0].Package)
}

func TestFunctions_NameAt(t *testing.T) {
	t.Parallel()
	got := functions(t, "a/A.java", "class A {\n    /* é */ void save() {}\n}\n")

	assert.Equal(t, core.Position{Line: 2, Column: 18}, got[1].NameAt, "columns count bytes")
}

func TestFunctions_Test(t *testing.T) {
	t.Parallel()

	assert.True(t, functions(t, "src/test/java/a/A.java", "class A {}\n")[0].Test)
	assert.False(t, functions(t, "src/main/java/a/A.java", "class A {}\n")[0].Test)
}

func TestFunctions_PublicAPI(t *testing.T) {
	t.Parallel()
	src := `package a;

@Entity(name = "{store}")
public final class Store<T extends User> implements Saver { // the store
    public static final int LIMIT = 3, MORE = 4;
    @Inject
    protected Clock clock = Clock.systemUTC();
    int hidden;

    @Get(value = {"/a", "/b"})
    public <R> R save(
            @NonNull T user,
            int... ids
    ) throws IOException {
        return null;
    }

    void inside() {}

    class Inner {
        public void visible() {}
    }

    public interface Saver {
        void save(User user);
        private void helper() {}
    }

    public enum Color { RED }
}

class Other {
    public void visible() {}
}
`
	type api struct {
		short     string
		public    bool
		signature string
	}

	got := []api{}
	for _, f := range functions(t, "a/Store.java", src) {
		got = append(got, api{f.Short, f.Public, f.Signature})
	}

	assert.Equal(t, []api{
		{"Store", true, "public final class Store<T extends User> implements Saver"},
		{"Store.LIMIT", true, "public static final int LIMIT"},
		{"Store.MORE", true, "public static final int MORE"},
		{"Store.clock", true, "protected Clock clock"},
		{"Store.hidden", false, "int hidden"},
		{"Store.save", true, "public <R> R save(@NonNull T user, int... ids) throws IOException"},
		{"Store.inside", false, "void inside()"},
		{"Store.Inner", false, "class Inner"},
		{"Store.Inner.visible", false, "public void visible()"},
		{"Store.Saver", true, "public interface Saver"},
		{"Store.Saver.save", true, "void save(User user)"},
		{"Store.Saver.helper", false, "private void helper()"},
		{"Store.Color", true, "public enum Color"},
		{"Store.Color.RED", true, "RED"},
		{"Other", false, "class Other"},
		{"Other.visible", false, "public void visible()"},
	}, got)
}

func TestFunctions_AChangedParameterIsTheSameMethod(t *testing.T) {
	t.Parallel()
	base := functions(t, "a/A.java", "class A {\n    void save(User u) {}\n    void save(Id id) {}\n}\n")
	head := functions(t, "a/A.java", "class A {\n    void save(User u, boolean flush) {}\n    void save(Id id) {}\n}\n")
	file := core.File{Path: "a/A.java", OldPath: "a/A.java", Status: core.FileModified, Hunks: []core.Hunk{
		{ID: "h1", Old: core.Span{Start: 2, Count: 1}, New: core.Span{Start: 2, Count: 1}},
	}}

	nodes := core.ChangedNodes(file, base, head)

	require.Len(t, nodes, 1)
	assert.Equal(t, core.NodeID("java:a.A.save(User,boolean)"), nodes[0].ID)
	assert.Equal(t, core.NodeChanged, nodes[0].Status)
	assert.Equal(t, "void save(User u)", nodes[0].BaseSignature)
}

func TestDependencies(t *testing.T) {
	t.Parallel()
	src := `<?xml version="1.0" encoding="UTF-8"?>
<project xmlns="http://maven.apache.org/POM/4.0.0">
  <parent><groupId>com.acme</groupId><artifactId>parent</artifactId><version>7</version></parent>
  <groupId>com.acme</groupId>
  <artifactId>shop</artifactId>
  <properties><jackson.version>2.18.0</jackson.version></properties>
  <dependencyManagement><dependencies>
    <dependency><groupId>org.slf4j</groupId><artifactId>slf4j-api</artifactId><version>2.0.16</version></dependency>
  </dependencies></dependencyManagement>
  <dependencies>
    <dependency><groupId>com.fasterxml</groupId><artifactId>jackson</artifactId><version>${jackson.version}</version></dependency>
    <dependency><groupId>org.slf4j</groupId><artifactId>slf4j-api</artifactId></dependency>
    <dependency><groupId>org.junit</groupId><artifactId>junit</artifactId><version>5.11</version><scope>test</scope></dependency>
  </dependencies>
</project>
`

	assert.True(t, java.Language{}.IsManifest("core/pom.xml"))
	assert.False(t, java.Language{}.IsManifest("core/build.gradle"))
	assert.Equal(t, map[string]string{
		"com.acme:parent (parent)":      "7",
		"org.slf4j:slf4j-api (managed)": "2.0.16",
		"com.fasterxml:jackson":         "2.18.0",
		"org.slf4j:slf4j-api":           "",
		"org.junit:junit (test)":        "5.11",
	}, java.Language{}.Dependencies([]byte(src)))
	assert.Empty(t, java.Language{}.Dependencies([]byte("<project>")))
}

func FuzzFunctions(f *testing.F) {
	f.Add("class A { void save(User u) {} }")
	f.Add("record R(int a) { R { } }")
	f.Add("enum E { A, B; void f( {")
	f.Add("\x00\xff")
	f.Fuzz(func(t *testing.T, src string) {
		got, err := java.Language{}.Functions("a/A.java", []byte(src))
		require.NoError(t, err)
		for _, fn := range got {
			assert.LessOrEqual(t, fn.Start, fn.End)
			assert.Positive(t, int(fn.Start))
		}
	})
}
