//go:build integration

package lsp_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gefersonhess/trail/internal/core"
	"github.com/gefersonhess/trail/internal/lsp"
)

var jdtls = core.ServerSpec{Command: "jdtls", DataFlag: "-data", BuildFiles: []string{"pom.xml"}}

const pom = `<project xmlns="http://maven.apache.org/POM/4.0.0">
  <modelVersion>4.0.0</modelVersion>
  <groupId>com.example</groupId>
  <artifactId>shop</artifactId>
  <version>1</version>
  <properties>
    <maven.compiler.source>21</maven.compiler.source>
    <maven.compiler.target>21</maven.compiler.target>
  </properties>
</project>
`

const serviceJava = `package shop;

public class Service {
    private final Store store;

    public Service(Store store) {
        this.store = store;
    }

    public void create(String name) {
        store.save(name);
    }

    public Runnable later(String name) {
        return () -> create(name);
    }
}
`

const storeJava = `package shop;

public interface Store {
    void save(String name);
}
`

const sqlStoreJava = `package shop;

public class SqlStore implements Store {
    @Override
    public void save(String name) {
        save(name, true);
    }

    public void save(String name, boolean flush) {
    }
}
`

const handlerJava = `package shop;

import java.util.List;

public class Handler {
    public void all(Service service, List<String> names) {
        names.forEach(service::create);
    }
}
`

const mainJava = "src/main/java/shop/"

func mavenProject(t *testing.T, pom string, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(dir, filepath.FromSlash(mainJava)), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "pom.xml"), []byte(pom), 0o644))
	for name, content := range files {
		require.NoError(t, os.WriteFile(filepath.Join(dir, filepath.FromSlash(mainJava+name)), []byte(content), 0o644))
	}
	return dir
}

func startJdtls(t *testing.T, dir string) *lsp.Client {
	t.Helper()
	client, err := lsp.Start(context.Background(), jdtls, dir)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, client.Close(context.Background())) })
	return client
}

// javaAt finds the method declared on the line that contains declaration.
func javaAt(t *testing.T, src, declaration string) lsp.Position {
	t.Helper()
	for i, line := range strings.Split(src, "\n") {
		if col := strings.Index(line, declaration); col >= 0 {
			name := strings.LastIndex(declaration[:strings.Index(declaration, "(")], " ") + 1
			return lsp.Position{Line: core.Line(i + 1), Column: col + name}
		}
	}
	require.FailNow(t, "no such declaration", declaration)
	return lsp.Position{}
}

type javaCall struct {
	File string
	Line core.Line
}

func javaCalls(t *testing.T, client *lsp.Client, file, src, declaration string) []javaCall {
	t.Helper()
	callers, err := client.IncomingCalls(context.Background(), mainJava+file, javaAt(t, src, declaration))
	require.NoError(t, err)
	calls := []javaCall{}
	for _, c := range callers {
		for _, line := range c.Calls {
			calls = append(calls, javaCall{strings.TrimPrefix(c.File, mainJava), line})
		}
	}
	return calls
}

func TestClient_WithJdtls(t *testing.T) {
	t.Parallel()
	dir := mavenProject(t, pom, map[string]string{
		"Service.java": serviceJava, "Store.java": storeJava, "SqlStore.java": sqlStoreJava, "Handler.java": handlerJava,
	})
	client := startJdtls(t, dir)
	tests := []struct {
		name        string
		file        string
		src         string
		declaration string
		want        []javaCall
	}{
		{name: "a call through the interface", file: "SqlStore.java", src: sqlStoreJava, declaration: "void save(String name) {", want: []javaCall{{"Service.java", 11}}},
		{name: "an overload has its own callers", file: "SqlStore.java", src: sqlStoreJava, declaration: "void save(String name, boolean", want: []javaCall{{"SqlStore.java", 6}}},
		{name: "a lambda and a method reference", file: "Service.java", src: serviceJava, declaration: "void create(", want: []javaCall{{"Service.java", 15}, {"Handler.java", 7}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			assert.ElementsMatch(t, tt.want, javaCalls(t, client, tt.file, tt.src, tt.declaration))
		})
	}
	assert.Empty(t, client.BuildErrors())
}

// macOS keeps temporary folders behind a symbolic link, and jdtls answers with
// the path it leads to.
func TestClient_WorkspaceBehindASymlink(t *testing.T) {
	t.Parallel()
	link := filepath.Join(t.TempDir(), "link")
	require.NoError(t, os.Symlink(mavenProject(t, pom, map[string]string{"Service.java": serviceJava, "Store.java": storeJava}), link))
	client := startJdtls(t, link)

	assert.Equal(t, []javaCall{{"Service.java", 11}}, javaCalls(t, client, "Store.java", storeJava, "void save("))
}

func TestFilesChanged_WithJdtls(t *testing.T) {
	t.Parallel()
	dir := mavenProject(t, pom, map[string]string{"Service.java": serviceJava, "Store.java": storeJava, "Handler.java": handlerJava})
	client := startJdtls(t, dir)
	moved := strings.Replace(serviceJava, "public class", "// moved\npublic class", 1)
	require.NoError(t, os.WriteFile(filepath.Join(dir, filepath.FromSlash(mainJava+"Service.java")), []byte(moved), 0o644))
	require.NoError(t, os.Remove(filepath.Join(dir, filepath.FromSlash(mainJava+"Handler.java"))))

	require.NoError(t, client.FilesChanged(context.Background(), []core.PathChange{
		{Path: mainJava + "Service.java", Kind: core.PathChanged},
		{Path: mainJava + "Handler.java", Kind: core.PathDeleted},
	}))

	assert.Equal(t, []javaCall{{"Service.java", 16}}, javaCalls(t, client, "Service.java", moved, "void create("))
}

func TestBuildErrors_NameADependencyThatIsMissing(t *testing.T) {
	t.Parallel()
	missing := strings.Replace(pom, "</project>", `  <dependencies>
    <dependency>
      <groupId>com.example.nowhere</groupId>
      <artifactId>client</artifactId>
      <version>1</version>
    </dependency>
  </dependencies>
</project>`, 1)
	client := startJdtls(t, mavenProject(t, missing, map[string]string{"Store.java": storeJava}))

	_, err := client.IncomingCalls(context.Background(), mainJava+"Store.java", javaAt(t, storeJava, "void save("))

	require.NoError(t, err)
	assert.Contains(t, strings.Join(client.BuildErrors(), "\n"), "pom.xml: Missing artifact com.example.nowhere:client:jar:1")
}

func TestClose_RemovesTheServersData(t *testing.T) {
	temp := t.TempDir()
	dir := mavenProject(t, pom, map[string]string{"Store.java": storeJava})
	t.Setenv("TMPDIR", temp)
	client, err := lsp.Start(context.Background(), jdtls, dir)
	require.NoError(t, err)
	data, err := filepath.Glob(filepath.Join(temp, "trail-language-server-*", ".metadata"))
	require.NoError(t, err)
	require.Len(t, data, 1, "jdtls keeps its data in the folder it's given")

	require.NoError(t, client.Close(context.Background()))

	left, err := filepath.Glob(filepath.Join(temp, "trail-language-server-*"))
	require.NoError(t, err)
	assert.Empty(t, left)
}
