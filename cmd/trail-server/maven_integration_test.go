//go:build integration

package main_test

import (
	"archive/zip"
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// markProcessor is an annotation processor that leaves a file at TRAIL_MARK
// when something loads it.
const markProcessor = `import java.nio.file.*;
import java.util.*;
import javax.annotation.processing.*;
import javax.lang.model.SourceVersion;
import javax.lang.model.element.TypeElement;

@SupportedAnnotationTypes("*")
public class Mark extends AbstractProcessor {
    public synchronized void init(ProcessingEnvironment env) {
        super.init(env);
        try {
            Files.writeString(Path.of(System.getenv("TRAIL_MARK")), "ran");
        } catch (java.io.IOException e) {
            throw new RuntimeException(e);
        }
    }

    public SourceVersion getSupportedSourceVersion() {
        return SourceVersion.latestSupported();
    }

    public boolean process(Set<? extends TypeElement> types, RoundEnvironment round) {
        return false;
    }
}
`

func markJar(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "Mark.java"), []byte(markProcessor), 0o600))
	out, err := exec.Command("javac", "--release", "17", "-proc:none", "-d", dir, filepath.Join(dir, "Mark.java")).CombinedOutput()
	require.NoError(t, err, "%s", out)
	class, err := os.ReadFile(filepath.Join(dir, "Mark.class"))
	require.NoError(t, err)
	var jar bytes.Buffer
	w := zip.NewWriter(&jar)
	for name, content := range map[string][]byte{"Mark.class": class, "META-INF/services/javax.annotation.processing.Processor": []byte("Mark\n")} {
		f, err := w.Create(name)
		require.NoError(t, err)
		_, err = f.Write(content)
		require.NoError(t, err)
	}
	require.NoError(t, w.Close())
	return jar.String()
}

// A pull request can carry a jar of its own and have pom.xml make jdtls load
// it, so a Maven project is read only in a review opened with runBuild.
func TestReviewPaths_MavenIsReadOnlyWhenAllowed(t *testing.T) {
	t.Parallel()
	mark := filepath.Join(t.TempDir(), "ran")
	files := javaFiles()
	files["lib/mark.jar"] = markJar(t)
	files["pom.xml"] = strings.Replace(javaPom, "</project>", `  <dependencies>
    <dependency>
      <groupId>x</groupId>
      <artifactId>mark</artifactId>
      <version>1</version>
      <scope>system</scope>
      <systemPath>${project.basedir}/lib/mark.jar</systemPath>
    </dependency>
  </dependencies>
</project>`, 1)
	r := javaRepo(t, files, map[string]string{javaMain + "SqlStore.java": strings.Replace(javaSQL, "write(name);", "write(name.trim());", 1)})
	c := startClient(t, "TRAIL_MARK="+mark)

	refused, sent := openBuild(t, c, 1, r, false)
	_, err := os.Stat(mark)
	require.ErrorIs(t, err, os.ErrNotExist, "code from the pull request ran")
	allowed, _ := openJava(t, c, 2, r)
	_, err = os.Stat(mark)

	require.NoError(t, err, "the jar is one that runs")
	assert.Equal(t, []string{"review/paths"}, sent, "no language server is loaded")
	assert.Empty(t, refused.Paths)
	assert.Equal(t, []string{javaMainID + "SqlStore.save(String)"}, refused.NotInBuild)
	assert.Equal(t, "java: pom.xml is only read with run_build on", refused.reasons())
	assert.Len(t, allowed.Paths, 1)
}
