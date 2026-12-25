//go:build integration

package main_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

// Lombok writes getters, builders and constructors that aren't in the source.
// Without them jdtls drops every call that has one in its arguments.
func TestReviewPaths_JavaWithLombok(t *testing.T) {
	t.Parallel()
	files := javaFiles()
	files["pom.xml"] = strings.Replace(javaPom, "</project>", "<dependencies><dependency><groupId>org.projectlombok</groupId><artifactId>lombok</artifactId><version>1.18.48</version><scope>provided</scope></dependency></dependencies></project>", 1)
	const user = "package shop;\n\nimport lombok.Builder;\nimport lombok.Data;\n\n@Data\n@Builder\npublic class User {\n    private String name;\n    private String email;\n}\n"
	files[javaMain+"User.java"] = user
	files[javaMain+"Signup.java"] = `package shop;

public class Signup {
    private final Service service;

    Signup(Service service) {
        this.service = service;
    }

    void create(User user) {
        service.create(user.getName());
    }

    User guest() {
        return User.builder().email("guest").build();
    }
}
`
	r := javaRepo(t, files, map[string]string{
		javaMain + "Service.java": strings.Replace(javaService, "store.save(name);", "store.save(name.trim());", 1),
		javaMain + "User.java":    strings.Replace(user, "private String email;", "private String email = \"\";", 1),
	})
	c := startClient(t)

	batch, _ := openJava(t, c, 1, r)

	edges := javaEdges(batch)
	assert.Contains(t, edges, "Signup.create(User)>Service.create(String)[11]")
	assert.Contains(t, edges, "Signup.guest()>User.email[15]", "a builder's method is a use of its field")
	assert.Empty(t, batch.Incomplete)
}
