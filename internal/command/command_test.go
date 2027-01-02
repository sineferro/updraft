// SPDX-License-Identifier: Apache-2.0

package command

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/sineferro/libhootl/cli/exitcode"
	"github.com/sineferro/libhootl/cli/program"
	"github.com/sineferro/libhootl/testing/reference"
	"github.com/sineferro/libhootl/testing/update"

	"github.com/sineferro/updraft/plant"
)

func TestMain(m *testing.M) {
	// The guide names its files from the root.
	if err := os.Chdir("../.."); err != nil {
		panic(err)
	}
	os.Exit(m.Run())
}

func run(t *testing.T, want exitcode.Code, args ...string) (stdout, stderr string) {
	t.Helper()
	var out, errs bytes.Buffer
	if code := program.Run(t.Context(), commands(), args, &out, &errs); code != want {
		t.Fatalf("%v ended with %d, want %d: %s", args, code, want, errs.String())
	}
	return out.String(), errs.String()
}

func write(t *testing.T, text string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "file.yaml")
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestReference(t *testing.T) {
	pages, err := program.Reference(commands())
	if err != nil {
		t.Fatal(err)
	}
	for file, text := range pages {
		reference.Matches(t, file, text)
	}
}

// The roost of the examples, and two of its plants.
const (
	roost = "examples/roost"
	hall  = "hall"
	power = "power"
)

// on is a command on a plant of the examples.
func on(command, plant string, more ...string) []string {
	return append([]string{command, "--roost", roost, plant}, more...)
}

// story is the file of a scenario of the examples.
func story(name string) string { return "examples/scenarios/" + name + ".yaml" }

// changed is the roost of the examples with a text of one of its files replaced.
func changed(t *testing.T, file, old, by string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.CopyFS(dir, os.DirFS(roost)); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, file)
	text, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(text), old) {
		t.Fatalf("%s has no %q: %v", file, old, err)
	}
	if err := os.WriteFile(path, []byte(strings.Replace(string(text), old, by, 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

// tiny is a roost with a plant p, and a device box with one part, which part says from its busy watts on.
func tiny(t *testing.T, part, plant string) string {
	t.Helper()
	dir := t.TempDir()
	for file, text := range map[string]string{
		"roost.yaml":       "apiVersion: roost/v1\nkind: Roost\n",
		"devices/box.yaml": "apiVersion: roost/v1\nkind: Device\nfrom: invented\nparts: {all: {busy: " + part + "}}\n",
		"plants/p.yaml":    "apiVersion: roost/v1\nkind: Plant\n" + plant,
	} {
		path := filepath.Join(dir, file)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// What the examples print is held in full. After a change that is meant, make reference writes it anew: read the difference.
func TestStories(t *testing.T) {
	for name, args := range map[string][]string{
		"check":                  on("check", hall),
		"rest":                   on("rest", hall),
		"lost-feed":              on("run", hall, story("lost-feed")),
		"lost-feed-shed":         on("run", hall, story("lost-feed-shed")),
		"lost-air-handler":       on("run", hall, story("lost-air-handler")),
		"lost-pump":              on("run", hall, story("lost-pump")),
		"hot-aisle-short":        on("run", hall, story("hot-aisle-short")),
		"hot-aisle-opened":       on("run", hall, story("hot-aisle-opened")),
		"cold-aisle-short":       on("run", hall, story("cold-aisle-short")),
		"cold-aisle-over":        on("run", hall, story("cold-aisle-over")),
		"burst-containment":      on("run", hall, story("burst-containment")),
		"fans-burst-containment": on("run", hall, story("fans-burst-containment")),
		"power-capped":           on("run", power, story("power-capped")),
		"power-small-supplies":   on("run", power, story("power-small-supplies")),
		"power-battery":          on("run", power, story("power-battery")),
		"power-swing":            on("run", power, story("power-swing")),
		"power-steady":           on("run", power, story("power-steady")),
		"chain-rest":             on("rest", "chain"),
		"lost-chillers":          on("run", "chain", story("lost-chillers")),
		"lost-chillers-series":   on("run", "chain", story("lost-chillers"), "--series", "csv"),
		"lost-utility":           on("run", "generator", story("lost-utility")),
		"lost-utility-series":    on("run", "generator", story("lost-utility"), "--series", "csv"),
		"lost-pdu":               on("run", "pdus", story("lost-pdu")),
		"lost-pdu-series":        on("run", "pdus", story("lost-pdu"), "--series", "csv"),
		"check-pdus":             on("check", "pdus"),
		"report":                 on("report", power, story("power-small-supplies")),
		"power-rest":             on("rest", power),
		"lost-pump-series":       on("run", hall, story("lost-pump"), "--series", "csv", "--of", "liquid/t1"),
	} {
		got, _ := run(t, exitcode.Done, args...)
		path := filepath.Join("internal/command/testdata", name+".txt")
		if update.Asked() {
			if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
				t.Fatal(err)
			}
			continue
		}
		want, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if got != string(want) {
			t.Errorf("%v prints otherwise:\n%s", args, got)
		}
	}
}

// The guides and the README show parts of what is printed, as it is. A yaml block whose first line is a comment with a path
// below my-site is a file, which the commands after it on that page go by.
func TestThePagesShowWhatIsPrinted(t *testing.T) {
	shown := 0
	for _, page := range []string{"README.md", "docs/guide.md", "docs/guides/plant.md", "docs/guides/aisles.md"} {
		text, err := os.ReadFile(page)
		if err != nil {
			t.Fatal(err)
		}
		site := t.TempDir()
		for at, block := range strings.Split(string(text), "```") {
			kind, block, _ := strings.Cut(block, "\n")
			first, rest, _ := strings.Cut(block, "\n")
			switch file, isFile := strings.CutPrefix(first, "# my-site/"); {
			case at%2 == 1 && kind == "yaml" && isFile:
				path := filepath.Join(site, file)
				if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte(block), 0o600); err != nil {
					t.Fatal(err)
				}
			case at%2 == 1 && kind == "console":
				args := strings.Fields(strings.TrimPrefix(first, "$ updraft "))
				for i := range args {
					args[i] = strings.Replace(args[i], "my-site", site, 1)
				}
				got, _ := run(t, exitcode.Done, args...)
				for _, piece := range strings.Split(rest, "...\n") {
					if shown++; !strings.Contains(got, piece) {
						t.Errorf("%s: %v does not print this:\n%s", page, args, piece)
					}
				}
			}
		}
	}
	if shown < 8 {
		t.Errorf("the pages show %d pieces", shown)
	}
}

// While a room has no answer the end of a run says so, in words, in JSON and in a series. With air it says nothing of the kind.
func TestARoomWithoutAnAnswerIsNamed(t *testing.T) {
	const header = "apiVersion: updraft/v1\nkind: Scenario\nlasts: 1m\nevery: 30s\nacts:\n"
	const words = "small is out of range"
	// With no leak in its floor or its cold aisle, which is closed, and no tiles beside that, the aisle gets no air once the air
	// handlers are off.
	shut := changed(t, "halls/small.yaml", "floor: {volume: 60, leak: 1.2}\n  aisles:\n    cold: {leak: 3, opening: 120}",
		"floor: {volume: 60}\n  aisles:\n    cold: {opening: 120}")
	onShut := func(command string, more ...string) []string {
		return append([]string{command, "--roost", shut, "chain"}, more...)
	}
	out := write(t, header+"  - {at: 10s, do: airHandler/off, of: \"small/crah{1..2}\"}\n")
	printed, _ := run(t, exitcode.Done, onShut("run", out)...)
	if !strings.Contains(printed, "room/out-of-range") || !strings.Contains(printed, words) {
		t.Errorf("without air this is printed:\n%s", printed)
	}
	if page, _ := run(t, exitcode.Done, onShut("report", out)...); !strings.Contains(page, words) {
		t.Error("the report does not say it")
	}
	if printed, _ = run(t, exitcode.Done, onShut("run", out, "--json")...); !strings.Contains(printed, `"outOfRange":true`) {
		t.Error("the JSON does not have it")
	}
	printed, _ = run(t, exitcode.Done, onShut("run", out, "--series", "json")...)
	var marks []float64
	for line := range strings.Lines(printed) {
		var at map[string]float64
		if err := json.Unmarshal([]byte(line), &at); err != nil {
			t.Fatal(err)
		}
		marks = append(marks, at["rooms/small/outOfRange"])
	}
	if !slices.Equal(marks, []float64{0, 1, 1}) {
		t.Errorf("the series has the marks %v", marks)
	}
	if printed, _ = run(t, exitcode.Done, onShut("rest")...); strings.Contains(printed, words) {
		t.Error("it is said of a hall with air")
	}
}

// happened is an event as --json has it.
type happened struct {
	At       float64
	What, Of string
	Act      bool
}

func TestJSON(t *testing.T) {
	var ended struct {
		Happened []happened
		Status   struct {
			Seconds float64
			Feeds   map[string]struct{ Breaker *struct{ Open bool } }
			Devices map[string]struct{ Live bool }
		}
		Numbers map[string]int
		Filled  []struct{ Place string }
	}
	text, _ := run(t, exitcode.Done, on("run", hall, story("lost-feed"), "--json")...)
	if err := json.Unmarshal([]byte(text), &ended); err != nil {
		t.Fatal(err)
	}
	of := ended.Happened
	if of[0].What == "inlet/over-limit" && of[0].At == 0 { // the top of a row is warm from the start
		of = slices.DeleteFunc(of, func(e happened) bool { return strings.HasPrefix(e.What, "inlet/") })
	}
	opened := of[1]
	if first := of[0]; first.At != 10 || !first.Act || opened.Act || opened.What != "breaker/opened" ||
		opened.Of != "b" || !(opened.At > 60 && opened.At < 120) {
		t.Errorf("%+v", of[:2])
	}
	if st := ended.Status; st.Seconds != 300 || !st.Feeds["b"].Breaker.Open || len(st.Devices) != 200 ||
		st.Devices["row1-1/n1"].Live || ended.Numbers["invented"] == 0 || len(ended.Filled) == 0 {
		t.Errorf("it ended as %.300s", text)
	}
	text, _ = run(t, exitcode.Done, on("rest", hall, "--json")...)
	if !strings.Contains(text, `"rooms":{"hall":{"temperature":`) || !strings.Contains(text, `"filled":[`) {
		t.Errorf("rest prints %.200s", text)
	}
	text, _ = run(t, exitcode.Done, on("check", hall, "--json")...)
	const filled = `"place":"/halls/hall/physics/aisles/row1/front/depth","is":1200`
	if !strings.Contains(text, `"devices":200`) || !strings.Contains(text, filled) {
		t.Errorf("check prints %.200s", text)
	}
}

func TestSeries(t *testing.T) {
	text, _ := run(t, exitcode.Done, on("run", hall, story("lost-pump"), "--series", "csv", "--of", "liquid/t1")...)
	rows, err := csv.NewReader(strings.NewReader(text)).ReadAll()
	if err != nil || len(rows) != 1+110/5+1 || rows[0][0] != "seconds" || rows[len(rows)-1][0] != "110" {
		t.Fatalf("%d rows, %v", len(rows), err)
	}
	text, _ = run(t, exitcode.Done, on("run", hall, story("lost-pump"), "--series", "json", "--of", "liquid/t1")...)
	lines := strings.Split(strings.TrimSpace(text), "\n")
	var last map[string]float64
	if err := json.Unmarshal([]byte(lines[len(lines)-1]), &last); err != nil {
		t.Fatal(err)
	}
	if len(lines) != len(rows)-1 || last["seconds"] != 110 ||
		!(last["liquid/t1/gpu1"] > 100) || !(last["liquid/t1/inletSensor"] > 15) ||
		last["loops/plates/flow"] != 0 {
		t.Errorf("%d lines, the last is %v", len(lines), last)
	}
	for i, column := range rows[0] {
		if _, ok := last[column]; !ok {
			t.Errorf("column %d, %s, is in the CSV alone", i, column)
		}
	}
	// A run that starts at a temperature has no line for its start, as nothing went on before.
	at := write(t, "apiVersion: updraft/v1\nkind: Scenario\nlasts: 3s\nevery: 1s\nstartsAt: 25\n")
	text, _ = run(t, exitcode.Done, on("run", hall, at, "--series", "json")...)
	if lines := strings.Count(text, "\n"); lines != 3 || !strings.Contains(text, `"seconds":1}`) {
		t.Errorf("%d lines: %.300s", lines, text)
	}
}

// An act has its own time, whatever the times of the series are, and what is wrong at rest already is told at 0.
func TestWhenThingsHappen(t *testing.T) {
	dir := tiny(t, "40, stores: 100, toAir: 1, limit: 50",
		"feeds: {a: {}}\nstands: {devices: {b: {device: box, feeds: [a], air: 25}}}\n")
	acts := write(t, "apiVersion: updraft/v1\nkind: Scenario\nlasts: 20s\nevery: 10s\n"+
		"acts: [{at: 12500ms, do: feed/off, of: a}]\n")
	text, _ := run(t, exitcode.Done, "run", "--roost", dir, "p", acts)
	want := `AT     WHAT             OF
0s     part/over-limit  b/all
12.5s  > feed/off       a
`
	if !strings.HasPrefix(text, want) {
		t.Errorf("it prints:\n%s", text)
	}
}

// How far the lines of a series are apart changes nothing but the lines: not what happens, and no line that two series share.
func TestLinesOfASeriesChangeNothing(t *testing.T) {
	acts := func(every string) string {
		return write(t, "apiVersion: updraft/v1\nkind: Scenario\nlasts: 42s\n"+every+
			"acts: [{at: 3500ms, do: pumps/run, of: plates, to: 0}, {at: 20s, do: pumps/run, of: plates, to: 2}]\n")
	}
	lines := func(every string) (at []float64, by map[float64]string) {
		text, _ := run(t, exitcode.Done, on("run", hall, acts("every: "+every+"\n"), "--series", "json", "--of", "liquid/t1")...)
		by = map[float64]string{}
		for line := range strings.Lines(text) {
			var is struct {
				Seconds float64 `json:"seconds"`
			}
			if err := json.Unmarshal([]byte(line), &is); err != nil {
				t.Fatal(err)
			}
			at, by[is.Seconds] = append(at, is.Seconds), line
		}
		return at, by
	}
	want, _ := run(t, exitcode.Done, on("run", hall, acts(""), "--json")...)
	_, fine := lines("250ms")
	for _, c := range []struct {
		every  string
		number int
	}{{"250ms", 169}, {"1s", 43}, {"3500ms", 13}, {"7s", 7}} {
		if got, _ := run(t, exitcode.Done, on("run", hall, acts("every: "+c.every+"\n"), "--json")...); got != want {
			t.Errorf("with every %s it ends otherwise than without", c.every)
		}
		at, by := lines(c.every)
		if len(at) != c.number {
			t.Errorf("every %s: lines at %v", c.every, at)
		}
		for when, line := range by {
			if fine[when] != line {
				t.Errorf("every %s: at %v its line is not that of every 250ms", c.every, when)
			}
		}
	}
}

// The line of a rack is that of its worst device, and racks share a line only if they are alike.
func TestARackIsAsBadAsItsWorstDevice(t *testing.T) {
	acts := write(t, "apiVersion: updraft/v1\nkind: Scenario\nlasts: 30s\n"+
		"acts: [{at: 1s, do: fan/off, of: \"row2-1/n1/fan{1..3}\"}]\n")
	text, _ := run(t, exitcode.Done, on("run", hall, acts)...)
	for _, line := range []string{"\nrow2-1            11.1  22.8     75 % ", "\nrow2-2 to row2-4  11.1  22.7     97 % "} {
		if !strings.Contains(text, line) {
			t.Errorf("%q is not in\n%s", line, text)
		}
	}
}

// A probe that reads nothing has an empty field in the one kind of series, and is not in the other.
func TestASeriesOfAProbeThatIsDark(t *testing.T) {
	acts := write(t, "apiVersion: updraft/v1\nkind: Scenario\nlasts: 2s\nevery: 1s\nacts: [{at: 1s, do: feed/off, of: pdu}]\n")
	text, _ := run(t, exitcode.Done, on("run", "chain", acts, "--series", "csv")...)
	rows, err := csv.NewReader(strings.NewReader(text)).ReadAll()
	at := slices.Index(rows[0], "probes/r1-front")
	if err != nil || at < 0 || rows[1][at] == "" || rows[len(rows)-1][at] != "" {
		t.Errorf("%v: column %d of %v", err, at, rows)
	}
	text, _ = run(t, exitcode.Done, on("run", "chain", acts, "--series", "json")...)
	lines := strings.Split(strings.TrimSpace(text), "\n")
	if !strings.Contains(lines[0], `"probes/r1-front":`) || strings.Contains(lines[len(lines)-1], "probes/") {
		t.Errorf("%s", text)
	}
	if text, _ = run(t, exitcode.Done, on("run", "chain", acts)...); !strings.Contains(text, "r1-front     none") {
		t.Errorf("%s", text)
	}
}

// --step makes the series another, and what the power does has the same times by it.
func TestStepInPlaceOfThatOfThePlant(t *testing.T) {
	battery := func(more ...string) string {
		text, _ := run(t, exitcode.Done, on("run", power, append([]string{story("power-battery")}, more...)...)...)
		return text
	}
	// The step is then said, and no longer filled in.
	const filled = `"place":"/step"`
	if !strings.Contains(battery("--json"), filled) || strings.Contains(battery("--json", "--step", "1m"), filled) {
		t.Error("the step is not told as filled in exactly where nothing says it")
	}
	if battery("--series", "json", "--step", "1m") == battery("--series", "json") {
		t.Error("by --step 1m it is as with a step of 1 s")
	}
	happened := func(args ...string) string {
		text, _, _ := strings.Cut(battery(args...), "\n\n")
		return text
	}
	if a, b := happened(), happened("--step", "1m"); a != b || !strings.Contains(a, "device/dark") {
		t.Errorf("by steps of 1 s and 1 min other things happen, or at other times:\n%s\n%s", a, b)
	}
}

func TestExitCodes(t *testing.T) {
	draws := func(watts, more string) string {
		return tiny(t, watts+more, "kinds: {breakers: {c: {from: invented, points: [[1.2, 100], [2, 10]]}}}\n"+
			"feeds: {a: {breaker: c, rating: 100, from: invented}}\n"+
			"stands: {devices: {b: {device: box, feeds: [a], air: 22}}}\n")
	}
	p := func(command, dir string, more ...string) []string {
		return append([]string{command, "--roost", dir, "p"}, more...)
	}
	acts := write(t, "apiVersion: updraft/v1\nkind: Scenario\nlasts: 1m\nacts: [{at: 1s, do: feed/off, of: x}]\n")
	for _, c := range []struct {
		code exitcode.Code
		says string
		args []string
	}{
		{exitcode.Usage, "the directory is not there", []string{"check", "--roost", "nowhere", "p"}},
		{exitcode.Usage, "--roost says where the plant is", []string{"check", "p"}},
		{exitcode.Usage, "nowhere", on("check", "nowhere")},
		{exitcode.Usage, "/things", p("rest", tiny(t, "1", "things: 1\n"))},
		{exitcode.Usage, "/feeds/a/on: no feed or PDU", p("check", tiny(t, "1", "feeds: {a: {on: b}}\n"))},
		{exitcode.Findings, "the breaker of a opens under what it carries", p("rest", draws("150", ""))},
		{exitcode.Done, "", p("rest", draws("100", ""))},
		{exitcode.Findings, "says nothing of what a carries", p("rest", draws("105", ""))},
		{exitcode.Findings, "says nothing of what a carries", p("rest", draws("250", ""))},
		{exitcode.Findings, "comes to no rest", p("rest", draws("150", ", stores: 5"))},
		{exitcode.Findings, "comes to no rest", p("run", draws("150", ", stores: 5"), write(t,
			"apiVersion: updraft/v1\nkind: Scenario\nlasts: 1m\n"))},
		{exitcode.Usage, `/acts/0: feed/off of "x": there is no feed "x"`, on("run", hall, acts)},
		{exitcode.Usage, "unknown version", on("run", hall, roost+"/plants/hall.yaml")},
		{exitcode.Usage, "--series is csv or json", on("run", hall, acts, "--series", "xml")},
		{exitcode.Usage, "exclude each other", on("run", hall, acts, "--series", "csv", "--json")},
		{exitcode.Usage, "--of is for a --series", on("run", hall, acts, "--of", "liquid/t1")},
		{exitcode.Usage, "--step is from 1ms to 1h", on("run", hall, acts, "--step", "0s")},
		{exitcode.Usage, "--step is from 1ms to 1h", on("run", hall, acts, "--step", "2h")},
		{exitcode.Usage, `there is no device "x"`, on("run", hall, acts, "--series", "csv", "--of", "x")},
		{exitcode.Usage, "accepts 1 arg", []string{"check"}},
	} {
		if _, says := run(t, c.code, c.args...); !strings.Contains(says, c.says) {
			t.Errorf("%v says %q, want %q", c.args, says, c.says)
		}
	}
}

// A check says what no loop can cool.
func TestCheckSaysWhatIsPairedAndUncooled(t *testing.T) {
	dir := changed(t, "plants/chain.yaml", "serves: [liquid/main]", "serves: [liquid/main, r1/n1]")
	text, _ := run(t, exitcode.Done, "check", "--roost", dir, "chain")
	if !strings.Contains(text, "plates takes no heat from the device server, which has no circuit of coolant (units: 1)\n") {
		t.Errorf("it says:\n%.600s", text)
	}
	text, _ = run(t, exitcode.Done, "check", "--roost", dir, "chain", "--json")
	if !strings.Contains(strings.Join(strings.Fields(text), ""), `coolant","units":1}]`) {
		t.Errorf("as JSON it says:\n%s", text)
	}
}

// Nor does it put a device aside without a word: in a rack one without `stops` can only take the free flow.
func TestCheckSaysWhatStandsAside(t *testing.T) {
	const says = "the device server has no `stops`, the pressure that stops its air"
	dir := changed(t, "devices/server.yaml", "stops: 200", "")
	if text, _ := run(t, exitcode.Done, "check", "--roost", dir, "chain"); strings.Count(text, says) != 1 {
		t.Errorf("it says:\n%s", text)
	}
	if text, _ := run(t, exitcode.Done, "check", "--roost", roost, "chain"); strings.Contains(text, "of its aisle") {
		t.Errorf("of a plant whose devices all have it:\n%s", text)
	}
}

// One plant has rooms and says so of its times, and a page without a scenario has no outcome.
func TestReport(t *testing.T) {
	text, _ := run(t, exitcode.Done, on("report", hall)...)
	if !strings.Contains(text, "How fast the air of a room warms") || strings.Contains(text, "What happened") ||
		strings.Contains(text, "%!") {
		t.Errorf("a plant alone:\n%s", text)
	}
	text, _ = run(t, exitcode.Done, on("report", hall, story("lost-feed"))...)
	for _, want := range []string{"Open breakers at the end: `b`.", "200 of 200 devices are dark at the end."} {
		if !strings.Contains(text, want) {
			t.Errorf("it does not say %q", want)
		}
	}
	run(t, exitcode.Usage, on("report", hall, story("none"))...)
}

// The verdicts count the breakers of banks too, and a page counts no outlet as a feed.
func TestBanksCountInAVerdict(t *testing.T) {
	heavy := changed(t, "devices/pdu-server.yaml", "busy: 450", "busy: 3000")
	if _, says := run(t, exitcode.Findings, "rest", "--roost", heavy, "pdus"); !strings.Contains(says, "r1-a/bank1") {
		t.Errorf("it says %q", says)
	}
	page, _ := run(t, exitcode.Done, on("report", "pdus", story("lost-pdu"))...)
	for _, want := range []string{"Open breakers at the end: `r1-b/bank1`, `r1-b/bank2`.", "It has 2 feeds,"} {
		if !strings.Contains(page, want) {
			t.Errorf("the page does not say %q", want)
		}
	}
}

func TestShortAndEmptyScenarios(t *testing.T) {
	const head = "apiVersion: updraft/v1\nkind: Scenario\nlasts: "
	got, _ := run(t, exitcode.Done, on("run", "pdus", write(t, head+"1ms\n"), "--json")...)
	if !strings.Contains(strings.ReplaceAll(got, " ", ""), `"happened":[]`) {
		t.Errorf("nothing happened, and it says %.200s", got)
	}
}

// What the tables say of the rarer states.
func TestCellsOfTables(t *testing.T) {
	text := func(rows []table) string {
		var all strings.Builder
		for _, one := range rows {
			if err := one.write(&all); err != nil {
				t.Fatal(err)
			}
		}
		return all.String()
	}
	starts, amps := 90., 12.34
	got := text(tables(plant.Status{
		Feeds: map[string]*plant.FeedStatus{"p": {Live: true, Lines: plant.Lines{Line: "L3", Amps: &amps}},
			"g": {Live: true, Generator: &plant.GeneratorStatus{Starts: &starts}}},
		PDUs: map[string]*plant.PDUStatus{"p": {Banks: []*plant.FeedStatus{{Live: true, Watts: 2500}},
			Outlets: []plant.OutletStatus{{On: false}, {On: true, Of: "x"}}}},
		Capping: map[string]*plant.CappingStatus{"c": {Off: true}},
	}))
	for _, want := range []string{"L3 12.3", "2.5 kW", "1 of 2", "starts in 1m30s"} {
		if !strings.Contains(got, want) {
			t.Errorf("there is no %q in:\n%s", want, got)
		}
	}
	for name, last := range map[string]string{"p ": "1", "c ": "off"} {
		if !slices.ContainsFunc(strings.Split(got, "\n"), func(line string) bool {
			return strings.HasPrefix(line, name) && slices.Contains(strings.Fields(line), last)
		}) {
			t.Errorf("the line of %q has no %q:\n%s", name, last, got)
		}
	}
}

// A part may have the name of another column.
func TestAPartCalledFlow(t *testing.T) {
	dir := changed(t, "devices/pdu-server.yaml", "cpu{1..2}\": {", "watts\": {")
	path := filepath.Join(dir, "devices/pdu-server.yaml")
	text, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(strings.ReplaceAll(string(text), "cpu{1..2}", "watts")), 0o600); err != nil {
		t.Fatal(err)
	}
	got, _ := run(t, exitcode.Done, "run", "--roost", dir, "pdus", story("lost-pdu"), "--series", "csv", "--of", "r1/n1")
	header, _, _ := strings.Cut(got, "\n")
	for _, want := range []string{"r1/n1/watts", "r1/n1/parts/watts"} {
		if !slices.Contains(strings.Split(header, ","), want) {
			t.Errorf("there is no column %s in %s", want, header)
		}
	}
}

// A signal ends a run within the time between two samples.
func TestARunThatIsStopped(t *testing.T) {
	l, err := (&source{roost}).read("pdus", nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithCancel(t.Context())
	stop()
	r := runner{m: l.m, state: l.m.Start(20)}
	if err := r.forward(ctx, 7200, true); !errors.Is(err, context.Canceled) {
		t.Errorf("it ends with %v", err)
	}
}

// A containment that does not hold what its aisle is under at rest is open in that rest, which only check would not show.
func TestCheckSaysWhichContainmentGivesWayAtRest(t *testing.T) {
	loose := changed(t, "halls/hall.yaml", "holds: 4", "holds: 0.5")
	got, _ := run(t, exitcode.Done, "check", "--roost", loose, hall)
	if !strings.Contains(got, "at rest the containment of hall/hot-5 gives way, at 1.05") {
		t.Errorf("it prints:\n%s", got)
	}
	text, _ := run(t, exitcode.Done, "check", "--roost", loose, hall, "--json")
	var is struct{ Burst []plant.Event }
	if err := json.Unmarshal([]byte(text), &is); err != nil || len(is.Burst) != 1 || is.Burst[0].Of != "hall/hot-5" {
		t.Errorf("as JSON it is %+v: %v", is.Burst, err)
	}
	if got, _ := run(t, exitcode.Done, on("check", hall)...); strings.Contains(got, "gives way") {
		t.Errorf("one that holds at rest is told of:\n%s", got)
	}
}
