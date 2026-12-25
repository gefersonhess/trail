//go:build integration

package main_test

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	gradleCoreMain   = "core/src/main/java/shop/"
	gradleCoreMainID = "java:core/src/main/java/shop."
	gradleAppMain    = "app/src/main/java/shop/"
	gradleAppMainID  = "java:app/src/main/java/shop."
)

// gradleFiles is the shop as two modules, app calling core.
func gradleFiles() map[string]string {
	return map[string]string{
		"settings.gradle":                "rootProject.name = 'shop'\ninclude 'core', 'app'\n",
		"build.gradle":                   "subprojects { apply plugin: 'java' }\n",
		"app/build.gradle":               "dependencies { implementation project(':core') }\n",
		gradleAppMain + "Handler.java":   javaHandler,
		gradleCoreMain + "Service.java":  javaService,
		gradleCoreMain + "Store.java":    javaStore,
		gradleCoreMain + "SqlStore.java": javaSQL,
	}
}

func trimmedService() map[string]string {
	return map[string]string{gradleCoreMain + "Service.java": strings.Replace(javaService, "store.save(name);", "store.save(name.trim());", 1)}
}

// gradleHome is the Gradle on this machine, so the tests don't download one.
func gradleHome(t *testing.T) string {
	t.Helper()
	if home := os.Getenv("GRADLE_HOME"); home != "" {
		return "GRADLE_HOME=" + home
	}
	program, err := exec.LookPath("gradle")
	require.NoError(t, err)
	program, err = filepath.EvalSymlinks(program)
	require.NoError(t, err)
	return "GRADLE_HOME=" + filepath.Dir(filepath.Dir(program))
}

// openGradle opens the feature branch, letting it run the repository's build.
func openGradle(t *testing.T, c *client, id int, r *repo) (batch javaBatch, sent []string) {
	t.Helper()
	c.notes = nil
	got := c.call(open(id, map[string]any{"repo": map[string]string{"path": r.dir}, "base": "main", "head": "feature", "runBuild": true}))
	require.Nil(t, got.Error, "%+v", got.Error)
	notes := c.until("review/paths")
	require.NoError(t, json.Unmarshal(notes[len(notes)-1].Params, &batch))
	return batch, methods(notes)
}

func TestReviewPaths_GradleAcrossModules(t *testing.T) {
	t.Parallel()
	r := javaRepo(t, gradleFiles(), trimmedService())
	c := startClient(t, gradleHome(t))

	batch, _ := openGradle(t, c, 1, r)
	_, sent := openGradle(t, c, 2, r)

	require.Len(t, batch.Paths, 1, "%s", batch.reasons())
	assert.Equal(t, []string{gradleAppMainID + "Handler.post(String)"}, batch.Paths[0].Entries)
	assert.Equal(t, []string{gradleCoreMainID + "Service.create(String)"}, batch.Paths[0].Changes)
	assert.Empty(t, batch.NotInBuild)
	assert.Empty(t, batch.Incomplete)
	assert.Equal(t, []string{"review/paths"}, sent, "a whole walk is cached")
}

// The build script is code from the pull request, so it runs only in a review
// opened with runBuild, whatever the reviews before it were opened with.
func TestReviewPaths_GradleRunsOnlyWhenAllowed(t *testing.T) {
	t.Parallel()
	ran := filepath.Join(t.TempDir(), "ran")
	files := gradleFiles()
	files["build.gradle"] += fmt.Sprintf("new File('%s').text = 'yes'\n", ran)
	r := javaRepo(t, files, trimmedService())
	c := startClient(t, gradleHome(t))

	refused, sent := openJava(t, c, 1, r)
	_, err := os.Stat(ran)
	require.ErrorIs(t, err, os.ErrNotExist, "build.gradle ran")
	allowed, _ := openGradle(t, c, 2, r)
	_, err = os.Stat(ran)
	require.NoError(t, err)
	require.NoError(t, os.Remove(ran))
	refusedAgain, _ := openJava(t, c, 3, r)

	assert.Equal(t, []string{"review/paths"}, sent, "no language server is loaded")
	assert.Equal(t, []string{gradleCoreMainID + "Service.create(String)"}, refused.NotInBuild)
	assert.Equal(t, "java: build.gradle is only read with run_build on", refused.reasons())
	assert.Len(t, allowed.Paths, 1)
	assert.Equal(t, refused.reasons(), refusedAgain.reasons())
	_, err = os.Stat(ran)
	assert.ErrorIs(t, err, os.ErrNotExist, "build.gradle ran")
}

// A server that leaves Gradle out isn't used again for a review that may run
// the build.
func TestReviewPaths_GradleBesideMaven(t *testing.T) {
	t.Parallel()
	const tool = "package tools;\n\npublic class Tool {\n    void run() {\n        total();\n    }\n\n    int total() {\n        return 0;\n    }\n}\n"
	base := map[string]string{"tools/pom.xml": javaPom, "tools/src/main/java/tools/Tool.java": tool}
	for name, content := range gradleFiles() {
		base["shop/"+name] = content
	}
	feature := map[string]string{"tools/src/main/java/tools/Tool.java": strings.Replace(tool, "return 0", "return 1", 1)}
	for name, content := range trimmedService() {
		feature["shop/"+name] = content
	}
	r := javaRepo(t, base, feature)
	c := startClient(t, gradleHome(t))

	refused, _ := openJava(t, c, 1, r)
	allowed, _ := openGradle(t, c, 2, r)

	assert.Len(t, refused.Paths, 1)
	assert.Equal(t, "java: shop/build.gradle is only read with run_build on", refused.reasons())
	assert.Len(t, allowed.Paths, 2, "%s", allowed.reasons())
	assert.Empty(t, allowed.NotInBuild)
}

func TestReviewPaths_GradleNotRead(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		files map[string]string
		env   string
		want  string
	}{
		{
			name:  "the build script fails",
			files: map[string]string{"build.gradle": "throw new RuntimeException('no signing key')\n"},
			env:   gradleHome(t),
			want:  "no signing key",
		},
		{
			name: "its Gradle can't be downloaded",
			files: map[string]string{"gradle/wrapper/gradle-wrapper.properties": "distributionBase=GRADLE_USER_HOME\ndistributionPath=wrapper/dists\n" +
				"zipStoreBase=GRADLE_USER_HOME\nzipStorePath=wrapper/dists\ndistributionUrl=http\\://127.0.0.1\\:1/gradle-8.10.2-bin.zip\n"},
			env:  "GRADLE_HOME=",
			want: "java: the language server read no project for " + gradleCoreMain + "Service.java",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			files := gradleFiles()
			for name, content := range tt.files {
				files[name] = content
			}
			r := javaRepo(t, files, trimmedService())
			c := startClient(t, tt.env)

			batch, _ := openGradle(t, c, 1, r)
			_, sent := openGradle(t, c, 2, r)

			assert.Empty(t, batch.Paths)
			assert.Equal(t, []string{gradleCoreMainID + "Service.create(String)"}, batch.NotInBuild)
			assert.Contains(t, batch.reasons(), tt.want)
			assert.Contains(t, sent, "review/progress", "the next open tries again")
		})
	}
}

func TestReviewPaths_GradleDependencyMissing(t *testing.T) {
	t.Parallel()
	files := gradleFiles()
	files["core/build.gradle"] = "repositories { mavenLocal() }\ndependencies { implementation 'com.example.nowhere:client:1' }\n"
	r := javaRepo(t, files, trimmedService())
	c := startClient(t, gradleHome(t))

	batch, _ := openGradle(t, c, 1, r)

	assert.Len(t, batch.Paths, 1, "what the server did find is still shown")
	assert.Contains(t, batch.reasons(), "java: build.gradle: Unresolved dependency: com.example.nowhere:client:1")
}

// A build can keep its list of modules in a script of its own, which the
// server reads only when it starts.
func TestReviewPaths_GradleAfterAModuleIsAdded(t *testing.T) {
	t.Parallel()
	files := gradleFiles()
	files["settings.gradle"] = "rootProject.name = 'shop'\napply from: 'modules.gradle'\n"
	files["modules.gradle"] = "include 'core', 'app'\n"
	r := javaRepo(t, files, trimmedService())
	c := startClient(t, gradleHome(t))
	first, _ := openGradle(t, c, 1, r)
	require.Len(t, first.Paths, 1, "%s", first.reasons())
	r.write(map[string]string{
		"modules.gradle":                       "include 'core', 'app', 'other'\n",
		"other/src/main/java/other/Other.java": "package other;\n\npublic class Other {\n    void send() {\n        total();\n    }\n\n    int total() {\n        return 0;\n    }\n}\n",
	})
	r.commit("add other")

	second, _ := openGradle(t, c, 2, r)

	assert.Empty(t, second.NotInBuild)
	assert.Contains(t, javaEdges(second), "java:other/src/main/java/other.Other.send()>java:other/src/main/java/other.Other.total()[5]")
}
