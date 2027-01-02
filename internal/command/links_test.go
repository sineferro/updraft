// SPDX-License-Identifier: Apache-2.0

package command

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/sineferro/libhootl/api/endpoint"
	"github.com/sineferro/libhootl/cli/exitcode"

	"github.com/sineferro/updraft/plantapi"
)

func put(t *testing.T, path, text string) string {
	t.Helper()
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// Ranges of names and addresses go together in their order, and the files of a file of links are beside it.
func TestLinksOfTheOptions(t *testing.T) {
	dir := t.TempDir()
	file := put(t, filepath.Join(dir, "links.yaml"), "links:\n"+
		"  r2/n{1..2}: {address: \"http://127.0.0.1:{9500..9501}\", tokenFile: lab.token}\n"+
		"  r3/n1: {address: \"https://10.0.0.9:9443\", tokenFile: /abs/n.token, ca: n.pem}\n")
	got, err := linksOf(serveConfig{links: []string{"r{1..1}/n{1..2}=http://127.0.0.1:{9443..9444}",
		"x=https://10.0.0.1:1"}, linkToken: "t", linkCA: "ca.pem", linksFile: file})
	if err != nil {
		t.Fatal(err)
	}
	want := []linkAt{
		{"r1/n1", "http://127.0.0.1:9443", "t", ""}, {"r1/n2", "http://127.0.0.1:9444", "t", ""},
		{"x", "https://10.0.0.1:1", "t", "ca.pem"},
		{"r2/n1", "http://127.0.0.1:9500", filepath.Join(dir, "lab.token"), ""},
		{"r2/n2", "http://127.0.0.1:9501", filepath.Join(dir, "lab.token"), ""},
		{"r3/n1", "https://10.0.0.9:9443", "/abs/n.token", filepath.Join(dir, "n.pem")},
	}
	if !slices.Equal(got, want) {
		t.Errorf("%q, want %q", got, want)
	}
}

func TestLinkOptionsRefused(t *testing.T) {
	dir := t.TempDir()
	token := put(t, filepath.Join(dir, "token"), strings.Repeat("s", 40))
	open := put(t, filepath.Join(dir, "open"), strings.Repeat("s", 40))
	if err := os.Chmod(open, 0o644); err != nil { //nolint:gosec // an open file is what is tried
		t.Fatal(err)
	}
	file := func(text string) serveConfig {
		return serveConfig{linksFile: put(t, filepath.Join(t.TempDir(), "links.yaml"), text)}
	}
	with := func(links ...string) serveConfig { return serveConfig{links: links, linkToken: token} }
	const here = "x=http://127.0.0.1:1"
	for name, c := range map[string]struct {
		c    serveConfig
		says string
	}{
		"no token":            {serveConfig{links: []string{here}}, "--link needs --link-token-file"},
		"a token for nothing": {serveConfig{linkToken: token}, "there is none"},
		"a CA for nothing":    {serveConfig{linkCA: token}, "there is none"},
		"no address":          {with("x"), "expected NAMES=ADDRESSES"},
		"no name":             {with("=http://127.0.0.1:1"), "expected NAMES=ADDRESSES"},
		"ranges that differ":  {with("n{1..3}=http://127.0.0.1:{1..2}"), "3 devices and 2 addresses"},
		"a broken range":      {with("n{2..1}=http://127.0.0.1:1"), "n{2..1}"},
		"a device twice":      {with(here, "x=http://127.0.0.1:2"), "x is linked twice"},
		"an address twice":    {with(here, "y=http://127.0.0.1:1"), "the same address"},
		"a CA without https":  {serveConfig{links: []string{here}, linkToken: token, linkCA: token}, "no link of --link has"},
		"plain text far away": {with("x=http://10.0.0.1:1"), "loopback alone"},
		"no scheme":           {with("x=127.0.0.1:1"), "x: "},
		"an open token":       {serveConfig{links: []string{here}, linkToken: open}, "open"},
		"no token file":       {serveConfig{links: []string{here}, linkToken: dir + "/none"}, "none"},
		"an unknown member":   {file("links: {x: {address: a, tokenFile: b, token: c}}"), "unknown field"},
		"no token in a file":  {file("links: {x: {address: \"http://127.0.0.1:1\"}}"), "its address and its tokenFile"},
		"a CA for plain text": {file("links: {x: {address: \"http://127.0.0.1:1\", tokenFile: t, ca: c}}"), "https address"},
		"a CA that is none": {file("links: {x: {address: \"https://127.0.0.1:1\", tokenFile: " + token + ", ca: " + token +
			"}}"), "token"},
	} {
		_, err := dialLinks(c.c)
		if err == nil || !strings.Contains(err.Error(), c.says) {
			t.Errorf("%s: %v", name, err)
		}
		if err != nil && strings.Contains(err.Error(), strings.Repeat("s", 8)) {
			t.Errorf("%s: a token in %v", name, err)
		}
	}
	if _, err := dialLinks(serveConfig{links: []string{here}, linkToken: open,
		endpoint: endpoint.Config{InsecureFiles: true}}); err != nil {
		t.Errorf("an open file that is asked for: %v", err)
	}
}

// A stepped plant with two devices that `updraft device` works out, by both forms of the options.
func TestServeLinks(t *testing.T) {
	dir, _ := onePlant(t, "box")
	put(t, filepath.Join(dir, "plants", "two.yaml"), "apiVersion: roost/v1\nkind: Plant\nfeeds: {a: {}}\n"+
		"stands: {devices: {\"n{1..2}\": {device: box, feeds: [a]}}}\n")
	var addresses, tokens []string
	for range 2 {
		token := filepath.Join(t.TempDir(), "token")
		addresses = append(addresses, running(t, []string{"device", "--roost", dir, "box", "--token-file", token}))
		tokens = append(tokens, token)
	}
	links := put(t, filepath.Join(t.TempDir(), "links.yaml"),
		"links: {n2: {address: \""+addresses[1]+"\", tokenFile: "+tokens[1]+"}}\n")
	token := filepath.Join(t.TempDir(), "token")
	run(t, exitcode.Done, "check", "--roost", dir, "two")
	at := running(t, []string{"serve", "--roost", dir, "two", "--driven", "--token-file", token,
		"--link", "n1=" + addresses[0], "--link-token-file", tokens[0], "--links", links, "--link-timeout", "20s"})
	c := dial(t, at, readToken(t, token), nil)
	var last plantapi.Stepped
	for number := uint64(1); number <= 3; number++ {
		var err error
		if last, err = c.Step(t.Context(), plantapi.Step{Number: number, Seconds: 1}); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"n1", "n2"} {
		if out := last.Told[name]; len(out.Feeds) != 1 || out.Feeds[0] <= 0 {
			t.Errorf("%s: %+v", name, out)
		}
	}
	p, err := c.Plant(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Links) != 2 || p.Links[0].State != "linked" || p.Links[1].State != "linked" || len(p.Why) != 0 {
		t.Errorf("%+v %v", p.Links, p.Why)
	}
	said := ""
	for _, args := range [][]string{{"--link", "n9=" + addresses[0], "--link-token-file", tokens[0]},
		{"--link", "n1=" + addresses[0], "--link-token-file", tokens[0], "--link-timeout", "0s"}} {
		_, stderr := run(t, exitcode.Usage, append([]string{"serve", "--roost", dir, "two"}, args...)...)
		said += stderr
	}
	run(t, exitcode.Usage, "serve", "--as-pod", "--link", "n1="+addresses[0], "--link-token-file", tokens[0])
	if !strings.Contains(said, "no such") || !strings.Contains(said, "more than 0") {
		t.Errorf("said %q", said)
	}
}

// A token is read at each request, so that it can be changed while the plant runs.
func TestLinkTokenIsReadAnew(t *testing.T) {
	token := filepath.Join(t.TempDir(), "token")
	at := running(t, []string{"device", "--roost", roost, "box", "--token-file", token})
	mine := put(t, filepath.Join(t.TempDir(), "mine"), readToken(t, token))
	devices, err := dialLinks(serveConfig{links: []string{"x=" + at}, linkToken: mine})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := devices["x"].Edge(t.Context()); err != nil {
		t.Fatal(err)
	}
	put(t, mine, strings.Repeat("s", 40))
	if _, err := devices["x"].Edge(t.Context()); err == nil || strings.Contains(err.Error(), "ssss") {
		t.Errorf("with another token: %v", err)
	}
}
