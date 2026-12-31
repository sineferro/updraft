// SPDX-License-Identifier: Apache-2.0

package plantfile

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sineferro/libhootl/testing/reference"

	"github.com/sineferro/updraft/plant"
)

const head = "apiVersion: updraft/v1\nkind: Plant\n"

func TestRead(t *testing.T) {
	p, err := Read(strings.NewReader(head + `
kinds:
  devices:
    box: {from: measured, parts: {all: {busy: 1, stores: 100, toAir: 5}}, except: {toAir: invented}}
feeds: {a: {}}
devices:
  "b{1..3}": {kind: box, feeds: [a], loads: {all: 50}, air: 25}
`))
	if err != nil {
		t.Fatal(err)
	}
	m, err := plant.New(p)
	if err != nil {
		t.Fatal(err)
	}
	s, out, err := m.Rest(m.Start(20), nil)
	if err != nil || len(m.Devices()) != 3 || out.Feeds[0].Drawn != 150 || s.Devices[2].Inside.Parts[0] != 35 {
		t.Errorf("%v, %+v, %+v", err, out.Feeds, s.Devices)
	}
	if by := m.Origins(); by[plant.Measured] != 2 || by[plant.Invented] != 1 {
		t.Errorf("numbers by origin: %v", by)
	}

	for text, says := range map[string]string{
		"apiVersion: updraft/v2\nkind: Plant\n":             "unknown version: line 1",
		"apiVersion: updraft/v1\nkind: Scenario\n":          "wrong kind: line 2",
		head + "feeds: {a: {rated: 5}}":                     "line 3: /feeds/a/rated: the valid keys are",
		head + "feeds: {a: {rating: much}}":                 "line 3: /feeds/a/rating: text, expected a number",
		head + "kinds: {breakers: {x: {points: [[1]]}}}":    "/kinds/breakers/x/points/0: a list of 1, expected a list of 2",
		head + "feeds: {a: {}, a: {}}":                      "duplicate key",
		head + "# " + strings.Repeat("x", mostBytes) + "\n": "too long",
	} {
		if _, err := Read(strings.NewReader(text)); !errors.Is(err, ErrForm) || !strings.Contains(err.Error(), says) {
			t.Errorf("%.60q: %v, want %s", text, err, says)
		}
	}
}

func TestScenario(t *testing.T) {
	path := filepath.Join(t.TempDir(), "story.yaml")
	read := func(text string) (Scenario, error) {
		if err := os.WriteFile(path, []byte("apiVersion: updraft/v1\nkind: Scenario\n"+text), 0o600); err != nil {
			t.Fatal(err)
		}
		return ReadScenario(path)
	}
	s, err := read("lasts: 10m\nacts:\n  - {at: 90s, do: load, of: b1, to: 0.5}\n  - {at: 90s, do: feed/off, of: a}\n")
	if err != nil {
		t.Fatal(err)
	}
	if a := s.Acts[0]; a.At.Seconds() != 90 || a.Do != plant.Load || a.Of != "b1" || *a.To != 0.5 || s.Acts[1].To != nil ||
		s.Every.Seconds() != 6 {
		t.Errorf("%+v", s)
	}
	for text, says := range map[string]string{
		"":                                      "/lasts: from 1ms",
		"lasts: 9000h":                          "/lasts: from 1ms",
		"lasts: 10":                             "/lasts: time: missing unit",
		"lasts: 1m\nevery: -1s":                 "/every: 1ms or more",
		"lasts: 1000h\nevery: 1ms":              "/every: 1ms or more",
		"lasts: 1m\nstartsAt: 500":              "/startsAt: from",
		"lasts: 1m\nacts: [{at: 2m}]":           "/acts/0/at: times rise",
		"lasts: 1m\nacts: [{at: -1s}]":          "/acts/0/at: times rise",
		"lasts: 1m\nacts: [{at: 9s}, {at: 8s}]": "/acts/1/at: times rise",
		"lasts: 1m\nacts: [{on: 9s}]":           "/acts/0/on: the valid keys are at, do, of, to",
	} {
		if _, err := read(text); !errors.Is(err, ErrForm) || !strings.Contains(err.Error(), says) ||
			!strings.HasPrefix(err.Error(), path) {
			t.Errorf("%q: %v, want %s", text, err, says)
		}
	}
	if _, err := ReadScenario(filepath.Join(t.TempDir(), "none")); !errors.Is(err, os.ErrNotExist) {
		t.Error(err)
	}
}

func TestReference(t *testing.T) {
	var page strings.Builder
	page.WriteString("# The scenario file\n\nWhat happens to a plant, for `updraft run`. " +
		"[examples/lost-pump.yaml](../../examples/lost-pump.yaml) is one.\n\n| Key | Value | |\n|---|---|---|\n" +
		reference.Members[Scenario](t, "yaml") +
		"| `acts[].do` | text | One of the acts below |\n" +
		"| `acts[].of` | text | The name of what it is done to. It may have ranges, as `r{1..20}/n{1..8}` |\n" +
		"| `acts[].to` | number | What some acts take |\n\n" +
		"What is done at one time is done in the order of the file, and shows from the next step on.\n\n" +
		"## The acts\n\n| `do` | `of` | `to` |\n|---|---|---|\n")
	for _, v := range plant.Verbs() {
		page.WriteString("| `" + string(v.Do) + "` | " + v.Of + " | " + v.To + " |\n")
	}
	page.WriteString("\nThe number is in the unit of the same thing in [the plant file](plant-file.md). `breaker/close` " +
		"goes on from the heat\nthat is left in the breaker, so it may open again at once. " +
		"`door/open` lets the air pass the coil by.\n")
	reference.Matches(t, "scenario-file.md", page.String())
}

// Whatever a file says, it is refused or it steps: no panic, no endless run, and heat that is a number.
func FuzzPlant(f *testing.F) {
	for _, name := range []string{"hall", "power", "chain", "generator", "pdus"} {
		text, err := os.ReadFile("../../examples/" + name + ".yaml")
		if err != nil {
			f.Fatal(err)
		}
		f.Add(text)
	}
	f.Add([]byte(head +
		"feeds: {a: {}}\nkinds: {devices: {box: {parts: {all: {busy: 1}}}}}\ndevices: {b: {kind: box, feeds: [a]}}"))
	f.Add([]byte(head + "kinds: {devices: {o: {outside: true, circuits: 1, flow: 1, stops: 5}}}"))
	f.Fuzz(func(t *testing.T, text []byte) {
		p, err := Read(strings.NewReader(string(text)))
		if err != nil {
			return
		}
		m, err := plant.New(p)
		if err != nil || len(m.Devices()) > 300 || len(m.Loops()) > 20 {
			return
		}
		s, out, err := m.Step(m.Start(20), nil, 0.01)
		if err != nil {
			t.Fatalf("a plant that was taken does not step: %v", err)
		}
		if _, err := m.Status(s, out); err != nil {
			t.Fatal(err)
		}
		if _, _, err = m.Rest(s, nil); err != nil && !errors.Is(err, plant.ErrNoRest) {
			t.Fatal(err)
		}
	})
}
