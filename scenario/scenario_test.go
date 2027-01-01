// SPDX-License-Identifier: Apache-2.0

package scenario

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sineferro/libhootl/testing/reference"

	"github.com/sineferro/updraft/plant"
)

func TestScenario(t *testing.T) {
	path := filepath.Join(t.TempDir(), "story.yaml")
	read := func(text string) (Scenario, error) {
		if err := os.WriteFile(path, []byte("apiVersion: updraft/v1\nkind: Scenario\n"+text), 0o600); err != nil {
			t.Fatal(err)
		}
		return Read(path)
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
	if _, err := Read(filepath.Join(t.TempDir(), "none")); !errors.Is(err, os.ErrNotExist) {
		t.Error(err)
	}
}

func TestReference(t *testing.T) {
	var page strings.Builder
	page.WriteString("# The scenario file\n\nWhat happens to a plant, for `updraft run`. " +
		"[examples/scenarios/lost-pump.yaml](../../examples/scenarios/lost-pump.yaml) is one.\n\n" +
		"| Key | Value | |\n|---|---|---|\n" +
		reference.Members[Scenario](t, "yaml") +
		"| `acts[].do` | text | One of the acts below |\n" +
		"| `acts[].of` | text | The name of what it is done to. It may have ranges, as `r{1..20}/n{1..8}` |\n" +
		"| `acts[].to` | number | What some acts take |\n\n" +
		"What is done at one time is done in the order of the file, and shows from the next step on.\n\n" +
		"## The acts\n\n| `do` | `of` | `to` |\n|---|---|---|\n")
	for _, v := range plant.Verbs() {
		page.WriteString("| `" + string(v.Do) + "` | " + v.Of + " | " + v.To + " |\n")
	}
	page.WriteString(`
Names are those of the plant: what is in a rack is ` + "`rack/slot`" + `, what is in a hall ` + "`hall/name`" + `,
and the open side of a row the aisle ` + "`hall/row/front` or `hall/row/rear`" + `. The number is in the units of the status
of a plant, as air in m3/s, where a roost has m3/min. ` + "`breaker/close`" + ` goes on from the heat that is left in the
breaker, so it may open again at once. ` + "`door/open`" + ` lets the air pass the coil by.
`)
	reference.Matches(t, "scenario-file.md", page.String())
}
