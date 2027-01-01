// SPDX-License-Identifier: Apache-2.0

package main

import (
	"errors"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"
)

func output(t *testing.T, dir string, env []string, command ...string) string {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), command[0], command[1:]...)
	cmd.Dir, cmd.Env = dir, env
	out, err := cmd.Output()
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			t.Fatalf("%q: %v\n%s%s", command, err, out, exit.Stderr)
		}
		t.Fatal(command, err)
	}
	return strings.TrimSpace(string(out))
}

func read(t *testing.T, file string) string {
	t.Helper()
	text, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	return string(text)
}

// go tool release check holds a program that is built to the list of modules. This does so for each system without a build, so
// that a change of go.mod that needs another list fails in the tests.
func TestReleaseModules(t *testing.T) {
	listed := slices.DeleteFunc(strings.Split(strings.TrimSpace(read(t, "scripts/release-modules.txt")), "\n"),
		func(line string) bool { return strings.HasPrefix(line, "#") })
	for _, system := range []string{"linux/amd64", "linux/arm64", "darwin/amd64", "darwin/arm64", "freebsd/amd64"} {
		goos, goarch, _ := strings.Cut(system, "/")
		linked := strings.Fields(output(t, "", append(os.Environ(), "CGO_ENABLED=0", "GOFLAGS=-mod=readonly", "GOWORK=off",
			"GOOS="+goos, "GOARCH="+goarch), "go", "list", "-deps", "-f",
			"{{with .Module}}{{if not .Main}}{{.Path}}{{end}}{{end}}", "."))
		slices.Sort(linked)
		if linked = slices.Compact(linked); !slices.Equal(linked, listed) {
			t.Errorf("for %s updraft links %q, and the list has %q", system, linked, listed)
		}
	}
}

// A release has the program for each system as a plain file, by the names that others fetch it by, and the licences. What an
// earlier build left there is gone, and a second build gives the same bytes.
func TestBuildRelease(t *testing.T) {
	names := []string{"LICENSES.txt", "updraft-darwin-amd64", "updraft-darwin-arm64", "updraft-freebsd-amd64",
		"updraft-linux-amd64", "updraft-linux-arm64"}
	build := func(dir string) map[string]string {
		output(t, "", os.Environ(), "scripts/build-release.sh", dir)
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		has := map[string]string{}
		for _, e := range entries {
			has[e.Name()] = read(t, filepath.Join(dir, e.Name()))
		}
		return has
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "updraft-left-over"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	first := build(dir)
	if got := slices.Sorted(maps.Keys(first)); !slices.Equal(got, names) {
		t.Fatalf("the release has %q, want %q", got, names)
	}
	if !maps.Equal(build(t.TempDir()), first) {
		t.Error("two builds of one commit differ")
	}
	if !strings.Contains(first["LICENSES.txt"], "github.com/spf13/cobra") {
		t.Error("the licences do not have cobra's")
	}
	program := filepath.Join(dir, "updraft-"+runtime.GOOS+"-"+runtime.GOARCH)
	if _, ok := first[filepath.Base(program)]; ok {
		if got, want := output(t, "", nil, program, "version"), output(t, "", os.Environ(), "scripts/version.sh"); got != want {
			t.Errorf("the program says %q, want %q", got, want)
		}
	}
}

// The builds stamp what scripts/version.sh says, and most of what looks at a program asks that script again: were it wrong,
// both would be.
func TestVersion(t *testing.T) {
	root := t.TempDir()
	// Nothing else of the environment: the repository of whoever runs this may be in it.
	env := []string{"PATH=" + os.Getenv("PATH"), "HOME=" + t.TempDir(), "GIT_CONFIG_NOSYSTEM=1",
		"GIT_AUTHOR_NAME=a", "GIT_AUTHOR_EMAIL=a@a", "GIT_COMMITTER_NAME=a", "GIT_COMMITTER_EMAIL=a@a",
		"GIT_AUTHOR_DATE=1700000000 +0000", "GIT_COMMITTER_DATE=1700000000 +0000"}
	// The script is in the module that this one takes, and Go is not to fetch it again.
	for _, name := range []string{"GOCACHE", "GOFLAGS", "GOMODCACHE", "GOPROXY", "GOSUMDB", "GOTOOLCHAIN", "GOWORK"} {
		env = append(env, name+"="+output(t, "", os.Environ(), "go", "env", name))
	}
	write := func(name, text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(root, name), []byte(text), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	says := func(dir, want string) {
		t.Helper()
		if got := output(t, dir, env, "scripts/version.sh"); got != want {
			t.Errorf("says %s, want %s", got, want)
		}
	}
	git := func(args ...string) string { return output(t, root, env, append([]string{"git"}, args...)...) }
	for _, dir := range []string{"scripts", "local"} {
		if err := os.Mkdir(filepath.Join(root, dir), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"scripts/version.sh", "scripts/archived.txt", ".gitattributes", ".gitignore", "go.mod",
		"go.sum"} {
		write(name, read(t, name))
	}
	git("init", "-q")
	git("add", ".")
	git("commit", "-q", "-m", "one")
	commit := git("rev-parse", "HEAD")[:7]
	says(root, commit)
	git("tag", "v0.2.0-rc.1")
	says(root, "v0.2.0-rc.1-"+commit)
	git("tag", "v0.2.0")
	says(root, "v0.2.0-"+commit)

	// An archive is no repository, also where it lies in one, which is that of somebody else.
	archive := filepath.Join(root, "local", "archive")
	output(t, root, env, "sh", "-c", "mkdir local/archive && git archive HEAD | tar -x -C local/archive")
	says(archive, "v0.2.0-"+commit)
	write("new", "")
	says(root, "v0.2.0-"+commit+"-dirty")
}

// The image is built by the Go that builds the rest of a release: Go's own images do not follow go.mod to another one.
func TestImageHasTheToolchain(t *testing.T) {
	find := func(file, pattern string) string {
		t.Helper()
		m := regexp.MustCompile(pattern).FindStringSubmatch(read(t, file))
		if m == nil {
			t.Fatalf("%s has nothing like %s", file, pattern)
		}
		return m[1]
	}
	of := find("go.mod", `(?m)^toolchain go(\S+)$`)
	if in := find("Dockerfile", `(?m)^FROM \S+ golang:([0-9.]+)-\w+@sha256:[0-9a-f]{64} `); in != of {
		t.Errorf("the image is built by Go %s, and go.mod has %s", in, of)
	}
}

// The checks of the projects downstream fail where they would show nothing.
func TestCheckDownstream(t *testing.T) {
	const imports = "package use\n\nimport _ \"github.com/sineferro/updraft/edge\"\n"
	test := func(body string) string {
		return "package use\n\nimport \"testing\"\n\nfunc TestUse(t *testing.T) {" + body + "}\n"
	}
	for _, c := range []struct {
		name, module, code, test, says string
		want                           int
	}{
		{name: "a test runs", module: "tyto", code: imports, test: test("")},
		{name: "a test fails", module: "tyto", code: imports, test: test(`t.Error("broken here")`), says: "broken here", want: 1},
		{name: "every test skips", module: "tyto", code: imports, test: test(`t.Skip()`), says: "no test ran in", want: 1},
		{name: "no import", module: "tyto", code: "package use\n", test: test(""), says: "imports updraft", want: 1},
		{name: "another project", module: "roost", code: imports, test: test(""), says: "is no tyto", want: 2},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			for name, text := range map[string]string{"go.mod": "module github.com/sineferro/" + c.module + "\n\ngo 1.27\n",
				"use.go": c.code, "use_test.go": c.test} {
				if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			out, err := exec.CommandContext(t.Context(), "scripts/check-tyto.sh", dir).CombinedOutput()
			code := 0
			var exit *exec.ExitError
			if errors.As(err, &exit) {
				code = exit.ExitCode()
			} else if err != nil {
				t.Fatal(err)
			}
			if code != c.want || !strings.Contains(string(out), c.says) {
				t.Errorf("exit code %d, want %d with %q:\n%s", code, c.want, c.says, out)
			}
		})
	}
}
