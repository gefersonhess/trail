//go:build integration

package main_test

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const javaPom = `<project xmlns="http://maven.apache.org/POM/4.0.0">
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

const javaHandler = `package shop;

public class Handler {
    private final Service service;

    public Handler(Service service) {
        this.service = service;
    }

    public void post(String name) {
        service.create(name);
    }
}
`

const javaService = `package shop;

public class Service {
    private final Store store;

    public Service(Store store) {
        this.store = store;
    }

    public void create(String name) {
        store.save(name);
    }
}
`

const javaStore = `package shop;

public interface Store {
    void save(String name);
}
`

const javaSQL = `package shop;

public class SqlStore implements Store {
    @Override
    public void save(String name) {
        write(name);
    }

    private void write(String name) {
    }
}
`

const javaTest = `package shop;

class ServiceTest {
    void creates() {
        new Service(new SqlStore()).create("a");
    }
}
`

const (
	javaMain   = "src/main/java/shop/"
	javaMainID = "java:src/main/java/shop."
)

func javaFiles() map[string]string {
	return map[string]string{
		"pom.xml":                             javaPom,
		javaMain + "Handler.java":             javaHandler,
		javaMain + "Service.java":             javaService,
		javaMain + "Store.java":               javaStore,
		javaMain + "SqlStore.java":            javaSQL,
		"src/test/java/shop/ServiceTest.java": javaTest,
	}
}

func javaRepo(t *testing.T, base, feature map[string]string) *repo {
	t.Helper()
	r := newRepo(t)
	r.write(base)
	r.commit("base")
	r.git("checkout", "-q", "-b", "feature")
	r.write(feature)
	r.commit("feature")
	return r
}

type javaBatch struct {
	pathsBatch
	Incomplete []languageReason `json:"incomplete"`
	Failed     []languageReason `json:"failed"`
}

type languageReason struct {
	Language string `json:"language"`
	Reason   string `json:"reason"`
}

func (b javaBatch) reasons() string {
	var out []string
	for _, i := range b.Incomplete {
		out = append(out, i.Language+": "+i.Reason)
	}
	return strings.Join(out, "\n")
}

// openJava opens the feature branch, letting it run the repository's build,
// and waits for its paths.
func openJava(t *testing.T, c *client, id int, r *repo) (batch javaBatch, sent []string) {
	t.Helper()
	return openBuild(t, c, id, r, true)
}

func openBuild(t *testing.T, c *client, id int, r *repo, runBuild bool) (batch javaBatch, sent []string) {
	t.Helper()
	c.notes = nil
	got := c.call(open(id, map[string]any{"repo": map[string]string{"path": r.dir}, "base": "main", "head": "feature", "runBuild": runBuild}))
	require.Nil(t, got.Error, "%+v", got.Error)
	notes := c.until("review/paths")
	require.NoError(t, json.Unmarshal(notes[len(notes)-1].Params, &batch))
	return batch, methods(notes)
}

func javaEdges(batch javaBatch) []string {
	var edges []string
	for _, p := range batch.Paths {
		for _, e := range p.Edges {
			edges = append(edges, fmt.Sprintf("%s>%s%v", strings.TrimPrefix(e.From, javaMainID), strings.TrimPrefix(e.To, javaMainID), e.Lines))
		}
	}
	return edges
}

func TestReviewPaths_Java(t *testing.T) {
	t.Parallel()
	r := javaRepo(t, javaFiles(), map[string]string{
		javaMain + "SqlStore.java": strings.ReplaceAll(strings.Replace(javaSQL, "write(name);", "write(name, true);", 1), "write(String name)", "write(String name, boolean flush)"),
	})
	c := startClient(t)

	batch, sent := openJava(t, c, 1, r)

	assert.Equal(t, []string{"review/progress", "review/paths"}, sent)
	require.Len(t, batch.Paths, 1)
	assert.Equal(t, []string{javaMainID + "Handler.post(String)"}, batch.Paths[0].Entries)
	assert.ElementsMatch(t, []string{javaMainID + "SqlStore.save(String)", javaMainID + "SqlStore.write(String,boolean)"}, batch.Paths[0].Changes)
	assert.ElementsMatch(t, []string{
		"Handler.post(String)>Service.create(String)[11]",
		"Service.create(String)>SqlStore.save(String)[11]",
		"SqlStore.save(String)>SqlStore.write(String,boolean)[6]",
	}, javaEdges(batch), "the service calls the store through its interface")
	require.Len(t, batch.Paths[0].Tests, 1)
	assert.Equal(t, "java:src/test/java/shop.ServiceTest.creates()", batch.Paths[0].Tests[0].Test)
	assert.Empty(t, batch.NotInBuild)
	assert.Empty(t, batch.Incomplete)
}

func TestReviewPaths_JavaWithoutABuildFile(t *testing.T) {
	t.Parallel()
	files := javaFiles()
	delete(files, "pom.xml")
	r := javaRepo(t, files, map[string]string{javaMain + "SqlStore.java": strings.Replace(javaSQL, "write(name);", "write(name.trim());", 1)})
	c := startClient(t)

	batch, sent := openJava(t, c, 1, r)

	assert.Equal(t, []string{"review/paths"}, sent, "no language server is loaded")
	assert.Empty(t, batch.Paths)
	assert.Equal(t, []string{javaMainID + "SqlStore.save(String)"}, batch.NotInBuild)
	assert.Equal(t, "java: no build file for "+javaMain+"SqlStore.java, such as pom.xml", batch.reasons())
}

// A file the Maven project doesn't build leaves the rest of the review whole.
func TestReviewPaths_JavaOutsideTheSourceFolders(t *testing.T) {
	t.Parallel()
	files := javaFiles()
	files["tools/Tool.java"] = "class Tool {\n    void run() {}\n}\n"
	r := javaRepo(t, files, map[string]string{
		"tools/Tool.java":         "class Tool {\n    void run() { int a = 1; }\n}\n",
		javaMain + "Service.java": strings.Replace(javaService, "store.save(name);", "store.save(name.trim());", 1),
	})
	c := startClient(t)

	batch, _ := openJava(t, c, 1, r)

	assert.Equal(t, []string{"java:tools.Tool.run()"}, batch.NotInBuild)
	require.Len(t, batch.Paths, 1)
	assert.Equal(t, []string{javaMainID + "Service.create(String)"}, batch.Paths[0].Changes)
}

// Not all of Java's code is in a method. A lambda in a field runs when the
// field is used; any other value, and a block, runs on its own.
func TestReviewPaths_JavaCallersOutsideMethods(t *testing.T) {
	t.Parallel()
	files := javaFiles()
	files[javaMain+"Wiring.java"] = `package shop;

import java.util.function.Consumer;

public class Wiring {
    private final Service service = new Service(new SqlStore());
    private final Consumer<String> onSave = name -> service.create(name);

    static {
        new Service(null).create("first");
    }

    public void save(String name) {
        onSave.accept(name);
    }

    public Object other() {
        return service;
    }
}
`
	r := javaRepo(t, files, map[string]string{
		javaMain + "Service.java": strings.NewReplacer("store.save(name);", "store.save(name.trim());", "this.store = store;", "this.store = store == null ? new SqlStore() : store;").Replace(javaService),
	})
	c := startClient(t)

	batch, _ := openJava(t, c, 1, r)

	edges := javaEdges(batch)
	assert.Contains(t, edges, "Wiring.onSave>Service.create(String)[7]")
	assert.Contains(t, edges, "Wiring.save(String)>Wiring.onSave[14]")
	assert.Contains(t, edges, "Wiring.static{}>Service.create(String)[10]")
	assert.Contains(t, edges, "Wiring.service>Service.Service(Store)[6]")
	assert.NotContains(t, strings.Join(edges, "\n"), "Wiring.other()", "it only uses what the field holds")
	assert.Empty(t, batch.NotInBuild)
}

// A change in a block is a change to review, and leaves the rest of its file
// in the paths.
func TestReviewPaths_JavaChangedBlock(t *testing.T) {
	t.Parallel()
	files := javaFiles()
	const wiring = "package shop;\n\npublic class Wiring {\n    static {\n        load(1);\n    }\n\n    void run() {\n        load(3);\n    }\n\n    static void load(int n) {\n    }\n}\n"
	files[javaMain+"Wiring.java"] = wiring
	r := javaRepo(t, files, map[string]string{
		javaMain + "Wiring.java": strings.NewReplacer("load(1)", "load(2)", "int n) {", "int n) { // once").Replace(wiring),
	})
	c := startClient(t)

	batch, _ := openJava(t, c, 1, r)

	assert.Empty(t, batch.NotInBuild)
	assert.ElementsMatch(t, []string{"Wiring.static{}>Wiring.load(int)[5]", "Wiring.run()>Wiring.load(int)[9]"}, javaEdges(batch))
}

func TestReviewPaths_JavaDependencyMissing(t *testing.T) {
	t.Parallel()
	files := javaFiles()
	files["pom.xml"] = strings.Replace(javaPom, "</project>", "<dependencies><dependency><groupId>com.example.nowhere</groupId><artifactId>client</artifactId><version>1</version></dependency></dependencies></project>", 1)
	r := javaRepo(t, files, map[string]string{javaMain + "Service.java": strings.Replace(javaService, "store.save(name);", "store.save(name.trim());", 1)})
	c := startClient(t)

	batch, _ := openJava(t, c, 1, r)
	again, sent := openJava(t, c, 2, r)

	assert.Len(t, batch.Paths, 1, "what the server did find is still shown")
	assert.Contains(t, batch.reasons(), "java: pom.xml: Missing artifact com.example.nowhere:client:jar:1")
	assert.Equal(t, []string{"review/progress", "review/paths"}, sent, "an incomplete walk isn't cached")
	assert.Contains(t, again.reasons(), "Missing artifact")
}

// A company's parent pom.xml often comes from a registry this machine can't
// reach.
func TestReviewPaths_JavaParentMissing(t *testing.T) {
	t.Parallel()
	files := javaFiles()
	files["pom.xml"] = strings.Replace(javaPom, "<groupId>com.example</groupId>", "<parent><groupId>com.example.nowhere</groupId><artifactId>parent</artifactId><version>7</version></parent>", 1)
	r := javaRepo(t, files, map[string]string{javaMain + "Service.java": strings.Replace(javaService, "store.save(name);", "store.save(name.trim());", 1)})
	c := startClient(t)

	batch, _ := openJava(t, c, 1, r)

	assert.Equal(t, []string{javaMainID + "Service.create(String)"}, batch.NotInBuild)
	assert.Contains(t, batch.reasons(), "java: pom.xml: Project build error: Non-resolvable parent POM")
}

// jdtls keeps the modules it found when it started, so a pull request that
// adds one needs a fresh server.
func TestReviewPaths_JavaAfterAModuleIsAdded(t *testing.T) {
	t.Parallel()
	parent := func(modules string) string {
		return strings.Replace(javaPom, "</project>", "<packaging>pom</packaging><modules>"+modules+"</modules></project>", 1)
	}
	module := func(name string) string {
		return strings.Replace(javaPom, "<artifactId>shop<", "<artifactId>"+name+"<", 1)
	}
	const bill = "package billing;\n\npublic class Bill {\n    void send() {\n        total();\n    }\n\n    int total() {\n        return 0;\n    }\n}\n"
	r := javaRepo(t, map[string]string{
		"pom.xml":                              parent("<module>core</module>"),
		"core/pom.xml":                         module("core"),
		"core/src/main/java/billing/Bill.java": bill,
	}, map[string]string{"core/src/main/java/billing/Bill.java": strings.Replace(bill, "return 0", "return 1", 1)})
	c := startClient(t)
	first, _ := openJava(t, c, 1, r)
	require.Len(t, first.Paths, 1)
	r.write(map[string]string{
		"pom.xml":                              parent("<module>core</module><module>other</module>"),
		"other/pom.xml":                        module("other"),
		"other/src/main/java/other/Other.java": strings.NewReplacer("package billing", "package other", "Bill", "Other").Replace(bill),
	})
	r.commit("add other")

	second, _ := openJava(t, c, 2, r)

	assert.Empty(t, second.NotInBuild)
	assert.Contains(t, javaEdges(second), "java:other/src/main/java/other.Other.send()>java:other/src/main/java/other.Other.total()[5]")
}

// pathWith is a PATH with only these programs.
func pathWith(t *testing.T, programs ...string) string {
	t.Helper()
	bin := t.TempDir()
	for _, name := range programs {
		file, err := exec.LookPath(name)
		require.NoError(t, err)
		require.NoError(t, os.Symlink(file, filepath.Join(bin, name)))
	}
	return "PATH=" + bin
}

// goAndJavaRepo changes shop's Go service and a Java one beside it.
func goAndJavaRepo(t *testing.T) *repo {
	t.Helper()
	base := javaFiles()
	maps.Copy(base, map[string]string{"go.mod": shopMod, "api/users.go": shopAPI, "svc/svc.go": shopSvc, "svc/svc_test.go": shopTest})
	return javaRepo(t, base, map[string]string{
		"svc/svc.go":               shopSvcChanged,
		javaMain + "SqlStore.java": strings.Replace(javaSQL, "write(name);", "write(name.trim());", 1),
	})
}

func TestReviewPaths_OneLanguageFails(t *testing.T) {
	t.Parallel()
	r := goAndJavaRepo(t)
	c := startClient(t, pathWith(t, "git", "go", "gopls"))

	batch, sent := openJava(t, c, 1, r)

	assert.Equal(t, []string{"review/progress", "review/paths"}, sent)
	assertShopPaths(t, batch.pathsBatch)
	require.Len(t, batch.Failed, 1)
	assert.Equal(t, "java", batch.Failed[0].Language)
	assert.Contains(t, batch.Failed[0].Reason, `"jdtls": executable file not found`)
	assert.Empty(t, batch.Incomplete, "the Go paths have every caller")

	again, _ := openJava(t, c, 2, r)

	assert.Len(t, again.Paths, 1)
	assert.Len(t, again.Failed, 1)
	assert.Equal(t, []string{"java"}, walkedLanguages(t, c.notes), "only the one that failed is tried again")
}

func TestReviewPaths_EveryLanguageFails(t *testing.T) {
	t.Parallel()
	r := goAndJavaRepo(t)
	c := startClient(t, pathWith(t, "git"))

	got := c.call(open(1, map[string]any{"repo": map[string]string{"path": r.dir}, "base": "main", "head": "feature", "runBuild": true}))
	require.Nil(t, got.Error, "%+v", got.Error)
	notes := c.until("review/failed")

	assert.Equal(t, []string{"review/progress", "review/failed"}, methods(notes))
	var failed struct {
		Error struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	require.NoError(t, json.Unmarshal(notes[len(notes)-1].Params, &failed))
	assert.Equal(t, 1012, failed.Error.Code)
	assert.Contains(t, failed.Error.Message, "gopls")
	assert.Contains(t, failed.Error.Message, "jdtls")
}

// startupLog is what matters in the log of a jdtls 1.64 that Java 21 ran.
const startupLog = `!SESSION 2026-12-25 14:59:28.534 -----------------------------------------------
eclipse.buildId=unknown
java.version=21.0.13.1
java.vendor=Ubuntu

!ENTRY org.eclipse.buildship.core 4 0 2026-12-25 14:59:29.515
!MESSAGE FrameworkEvent ERROR
                       Unresolved requirement: Require-Capability: osgi.ee; filter:="(&(osgi.ee=JavaSE)(version=25))"
`

// jdtls says that Java is too old only in a log, whose name it prints.
func TestReviewPaths_JavaTooOldForJdtls(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		log  string
		want string
	}{
		{name: "an old Java", log: startupLog, want: "jdtls needs Java 25 to run and got Java 21: set JAVA_HOME to a newer one"},
		{name: "anything else", log: "java.version=25.0.1\n!MESSAGE no space left\n", want: "An error has occurred. See the log file"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			bin := t.TempDir()
			log := filepath.Join(t.TempDir(), "1798210768741.log")
			require.NoError(t, os.WriteFile(log, []byte(tt.log), 0o600))
			script := fmt.Sprintf("#!/bin/sh\necho 'WARNING: Using incubator modules: jdk.incubator.vector' >&2\nprintf 'An error has occurred. See the log file\\n%s.\\n'\nexit 13\n", log)
			require.NoError(t, os.WriteFile(filepath.Join(bin, "jdtls"), []byte(script), 0o700))
			r := javaRepo(t, javaFiles(), map[string]string{javaMain + "Service.java": strings.Replace(javaService, "store.save(name);", "store.save(name.trim());", 1)})
			c := startClient(t, "PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"))

			got := c.call(open(1, map[string]any{"repo": map[string]string{"path": r.dir}, "base": "main", "head": "feature", "runBuild": true}))
			require.Nil(t, got.Error, "%+v", got.Error)
			notes := c.until("review/failed")

			assert.Contains(t, string(notes[len(notes)-1].Params), tt.want)
		})
	}
}

func walkedLanguages(t *testing.T, notes []notification) []string {
	t.Helper()
	var out []string
	for _, n := range notes {
		if n.Method != "review/progress" {
			continue
		}
		var p struct {
			Language string `json:"language"`
		}
		require.NoError(t, json.Unmarshal(n.Params, &p))
		if !slices.Contains(out, p.Language) {
			out = append(out, p.Language)
		}
	}
	return out
}
