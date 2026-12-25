# Java

`internal/lang/java` is the Java language. It reads declarations with
tree-sitter's Java grammar, tells tests apart, and names jdtls as its language
server ([ADR 0031](adr/0031-java-through-jdtls.md)). The walk, paths and the
protocol are the same as for Go; this document is about what is Java-specific.

## Declarations and their ids

`Functions(file, src)` lists classes, interfaces, enums, records and
annotations, and their fields, constants, methods, constructors and
initializer blocks, nested types included. What a method declares in its own body, such as an anonymous
class, belongs to the method.

An id is qualified by the file's folder. A method's ends in its parameter
types as written, without spaces, since Java overloads methods:

| Declaration | `id` | `short` | `kind` |
| --- | --- | --- | --- |
| `class Store` in `src/main/java/shop/Store.java` | `java:src/main/java/shop.Store` | `Store` | `type` |
| `void save(User u, boolean flush)` in it | `java:src/main/java/shop.Store.save(User,boolean)` | `Store.save` | `method` |
| `Store(String url)`, its constructor | `java:src/main/java/shop.Store.Store(String)` | `Store.Store` | `method` |
| `static final int LIMIT` in it | `java:src/main/java/shop.Store.LIMIT` | `Store.LIMIT` | `const` |
| `private String url` in it | `java:src/main/java/shop.Store.url` | `Store.url` | `var` |
| `static { }` in it, and a second one | `java:src/main/java/shop.Store.static{}`, `…static{}2` | `Store.static {}` | `method` |
| `void run()` in a class `Job` nested in it | `java:src/main/java/shop.Store.Job.run()` | `Store.Job.run` | `method` |

- **A type ends where its body starts.** A Java class spans nearly its whole
  file, so otherwise every changed method would change the class too, and pull
  everything that mentions it into the paths. A change to a member is a change
  to that member.
- **A method whose parameters changed is still the same method.**
  `Function.Name` is the id without the parameters. When exactly one method of
  that name is gone and one is new, they are matched, so it comes back changed.
  Two overloads changed at once can't be told apart, and show as deleted and
  added.
- **Methods without a body are listed.** A change to an interface's method
  matters to everyone who calls it.

- **Fields and blocks can call.** What uses a field that holds a lambda, a
  method reference or an anonymous class is its caller. Any other field value,
  and a block, runs on its own and starts a path
  ([ADR 0039](adr/0039-code-outside-methods.md)).

`package` is the last part of the file's `package` line, or its folder's name.

## Tests

`IsTest` goes by the source folder: in `src/<name>/java/`, everything but
`main` is a test (`src/test/java`, `src/it/java`). Elsewhere it goes by the
class names Maven runs: `*Test`, `*Tests`, `*TestCase`, `*IT`, `*ITCase`,
`Test*` and `IT*`.

## Public API and dependencies

A declaration is public when it and every type around it are `public` or
`protected`, or in an interface unless `private`. `protected` counts because a
subclass in another package can use it. The signature leaves out the
declaration's own annotations, a field's value and the body.

Dependencies come from `pom.xml`: the parent, managed dependencies and
dependencies, as `group:name` with the scope when there is one. A version kept
in the same file's `<properties>` is looked up.

## Maven and Gradle

jdtls reads a Gradle project by running its build, and loads the annotation
processors and extensions a Maven project's `pom.xml` names. Both can be code
from the pull request, so `Server()` has only a `RunBuild` server, used when a
review is opened with `runBuild`. The app sends that for the repositories in
`config.toml`, except with `run_build = false`
([ADR 0034](adr/0034-run-a-repositorys-build.md),
[ADR 0038](adr/0038-maven-needs-run-build.md)). `maven_integration_test.go`
opens a pull request that brings a jar for jdtls to load. The other tests run a
real Gradle (`gradle_integration_test.go`): modules, a failing build script, a Gradle that
can't be downloaded, a missing library, an added module, and a build script
that must not run unless allowed.

## Lombok

Lombok adds getters, builders and constructors that aren't in the source.
Without them jdtls drops every call that has one in its arguments, and reports
no error. So when a project's libraries include Lombok, the client restarts
jdtls with that jar as a Java agent (`ServerSpec.Agent`). The restart keeps
jdtls's data folder and takes a few seconds, whatever the first load took.

A changed field of a `@Data` class then has the callers of its getter, setter
and builder method above it.

Any version of Lombok works, since jdtls loads the project's own. A launcher
other than jdtls's own script must accept `--jvm-arg`.

## When jdtls doesn't start

jdtls 1.64 needs Java 25. A `JAVA_HOME` set to an older one, for the projects'
sake, stops it, and it says why only in a log it names on stdout. The client
reads that log (`ServerSpec.Exit`), so the review says
`jdtls needs Java 25 to run and got Java 21: set JAVA_HOME to a newer one`. For
any other reason it shows what jdtls printed, which names the log.

## Known gaps

- A field used only in another field's value starts a path, though something
  may use the other one.
- Gradle files aren't read for dependencies.
- With a Gradle build at the repository's root, Maven projects below it aren't
  read.
