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

const (
	hall  = "examples/hall.yaml"
	power = "examples/power.yaml"
)

// What the examples print is held in full. After a change that is meant, make reference writes it anew: read the difference.
func TestStories(t *testing.T) {
	for name, args := range map[string][]string{
		"check":                {"check", hall},
		"rest":                 {"rest", hall},
		"lost-feed":            {"run", hall, "examples/lost-feed.yaml"},
		"lost-feed-shed":       {"run", hall, "examples/lost-feed-shed.yaml"},
		"lost-air-handler":     {"run", hall, "examples/lost-air-handler.yaml"},
		"lost-pump":            {"run", hall, "examples/lost-pump.yaml"},
		"power-capped":         {"run", power, "examples/power-capped.yaml"},
		"power-small-supplies": {"run", power, "examples/power-small-supplies.yaml"},
		"power-battery":        {"run", power, "examples/power-battery.yaml"},
		"power-swing":          {"run", power, "examples/power-swing.yaml"},
		"power-steady":         {"run", power, "examples/power-steady.yaml"},
		"chain-rest":           {"rest", "examples/chain.yaml"},
		"lost-chillers":        {"run", "examples/chain.yaml", "examples/lost-chillers.yaml"},
		"lost-chillers-series": {"run", "examples/chain.yaml", "examples/lost-chillers.yaml", "--series", "csv"},
		"lost-utility":         {"run", "examples/generator.yaml", "examples/lost-utility.yaml"},
		"lost-utility-series":  {"run", "examples/generator.yaml", "examples/lost-utility.yaml", "--series", "csv"},
		"lost-pdu":             {"run", "examples/pdus.yaml", "examples/lost-pdu.yaml"},
		"lost-pdu-series":      {"run", "examples/pdus.yaml", "examples/lost-pdu.yaml", "--series", "csv"},
		"check-pdus":           {"check", "examples/pdus.yaml"},
		"report":               {"report", power, "examples/power-small-supplies.yaml"},
		"power-rest":           {"rest", power},
		"lost-pump-series":     {"run", hall, "examples/lost-pump.yaml", "--series", "csv", "--of", "liquid/t1"},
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

// The guide and the README show parts of what the examples print, as they are.
func TestThePagesShowWhatIsPrinted(t *testing.T) {
	shown := 0
	for _, page := range []string{"README.md", "docs/guide.md"} {
		text, err := os.ReadFile(page)
		if err != nil {
			t.Fatal(err)
		}
		for _, block := range strings.Split(string(text), "```console\n")[1:] {
			block, _, _ = strings.Cut(block, "```")
			first, rest, _ := strings.Cut(block, "\n")
			args := strings.Fields(strings.TrimPrefix(first, "$ updraft "))
			got, _ := run(t, exitcode.Done, args...)
			for _, piece := range strings.Split(rest, "...\n") {
				if shown++; !strings.Contains(got, piece) {
					t.Errorf("%s: %v does not print this:\n%s", page, args, piece)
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
	const words = "hall is out of range"
	// With all cold aisles shut no air of the room comes into the floor by an open one.
	text, err := os.ReadFile(hall)
	if err != nil {
		t.Fatal(err)
	}
	shut := write(t, strings.NewReplacer("side: cold, volume: 14}", "side: cold, volume: 14, contained: true}",
		"side: hot, volume: 14, contained: true}", "side: hot, volume: 14}").Replace(string(text)))
	out := write(t, header+"  - {at: 10s, do: airHandler/off, of: \"hall/unit-{1..3}\"}\n")
	printed, _ := run(t, exitcode.Done, "run", shut, out)
	if !strings.Contains(printed, "room/out-of-range") || !strings.Contains(printed, words) {
		t.Errorf("without air this is printed:\n%s", printed)
	}
	if page, _ := run(t, exitcode.Done, "report", shut, out); !strings.Contains(page, words) {
		t.Error("the report does not say it")
	}
	if printed, _ = run(t, exitcode.Done, "run", shut, out, "--json"); !strings.Contains(printed, `"outOfRange":true`) {
		t.Error("the JSON does not have it")
	}
	printed, _ = run(t, exitcode.Done, "run", shut, out, "--series", "json")
	var marks []float64
	for line := range strings.Lines(printed) {
		var at map[string]float64
		if err := json.Unmarshal([]byte(line), &at); err != nil {
			t.Fatal(err)
		}
		marks = append(marks, at["rooms/hall/outOfRange"])
	}
	if !slices.Equal(marks, []float64{0, 1, 1}) {
		t.Errorf("the series has the marks %v", marks)
	}
	if printed, _ = run(t, exitcode.Done, "rest", shut); strings.Contains(printed, words) {
		t.Error("it is said of a hall with air")
	}
}

func TestJSON(t *testing.T) {
	var ended struct {
		Happened []struct {
			At       float64
			What, Of string
			Act      bool
		}
		Status struct {
			Seconds float64
			Feeds   map[string]struct{ Breaker *struct{ Open bool } }
			Devices map[string]struct{ Live bool }
		}
		Numbers map[string]int
		Filled  []struct{ Place string }
	}
	text, _ := run(t, exitcode.Done, "run", hall, "examples/lost-feed.yaml", "--json")
	if err := json.Unmarshal([]byte(text), &ended); err != nil {
		t.Fatal(err)
	}
	opened := ended.Happened[1]
	if first := ended.Happened[0]; first.At != 10 || !first.Act || opened.Act || opened.What != "breaker/opened" ||
		opened.Of != "b" || !(opened.At > 60 && opened.At < 90) {
		t.Errorf("%+v", ended.Happened[:2])
	}
	if st := ended.Status; st.Seconds != 300 || !st.Feeds["b"].Breaker.Open || len(st.Devices) != 200 ||
		st.Devices["row1-1/n1"].Live || ended.Numbers["invented"] == 0 || len(ended.Filled) == 0 {
		t.Errorf("it ended as %.300s", text)
	}
	text, _ = run(t, exitcode.Done, "rest", hall, "--json")
	if !strings.Contains(text, `"rooms":{"hall":{"temperature":`) || !strings.Contains(text, `"filled":[`) {
		t.Errorf("rest prints %.200s", text)
	}
	text, _ = run(t, exitcode.Done, "check", hall, "--json")
	if !strings.Contains(text, `"devices":200`) || !strings.Contains(text, `"place":"/kinds/devices/node/line","is":0.6`) {
		t.Errorf("check prints %.200s", text)
	}
}

func TestSeries(t *testing.T) {
	text, _ := run(t, exitcode.Done, "run", hall, "examples/lost-pump.yaml", "--series", "csv", "--of", "liquid/t1")
	rows, err := csv.NewReader(strings.NewReader(text)).ReadAll()
	if err != nil || len(rows) != 1+110/5+1 || rows[0][0] != "seconds" || rows[len(rows)-1][0] != "110" {
		t.Fatalf("%d rows, %v", len(rows), err)
	}
	text, _ = run(t, exitcode.Done, "run", hall, "examples/lost-pump.yaml", "--series", "json", "--of", "liquid/t1")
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
	story := write(t, "apiVersion: updraft/v1\nkind: Scenario\nlasts: 3s\nevery: 1s\nstartsAt: 25\n")
	text, _ = run(t, exitcode.Done, "run", hall, story, "--series", "json")
	if lines := strings.Count(text, "\n"); lines != 3 || !strings.Contains(text, `"seconds":1}`) {
		t.Errorf("%d lines: %.300s", lines, text)
	}
}

// An act has its own time, whatever the times of the series are, and what is wrong at rest already is told at 0.
func TestWhenThingsHappen(t *testing.T) {
	plant := write(t, "apiVersion: updraft/v1\nkind: Plant\nfeeds: {a: {}}\n"+
		"kinds: {devices: {box: {parts: {all: {busy: 1, stores: 100, toAir: 1, limit: 50}}}}}\n"+
		"devices: {b: {kind: box, feeds: [a], loads: {all: 40}, air: 25}}\n")
	story := write(t, "apiVersion: updraft/v1\nkind: Scenario\nlasts: 20s\nevery: 10s\n"+
		"acts: [{at: 12500ms, do: feed/off, of: a}]\n")
	text, _ := run(t, exitcode.Done, "run", plant, story)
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
	story := func(every string) string {
		return write(t, "apiVersion: updraft/v1\nkind: Scenario\nlasts: 42s\n"+every+
			"acts: [{at: 3500ms, do: pumps/run, of: plates, to: 0}, {at: 20s, do: pumps/run, of: plates, to: 2}]\n")
	}
	lines := func(every string) (at []float64, by map[float64]string) {
		text, _ := run(t, exitcode.Done, "run", hall, story("every: "+every+"\n"), "--series", "json", "--of", "liquid/t1")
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
	want, _ := run(t, exitcode.Done, "run", hall, story(""), "--json")
	_, fine := lines("250ms")
	for _, c := range []struct {
		every  string
		number int
	}{{"250ms", 169}, {"1s", 43}, {"3500ms", 13}, {"7s", 7}} {
		if got, _ := run(t, exitcode.Done, "run", hall, story("every: "+c.every+"\n"), "--json"); got != want {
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
	story := write(t, "apiVersion: updraft/v1\nkind: Scenario\nlasts: 30s\n"+
		"acts: [{at: 1s, do: fan/off, of: \"row2-1/n1/fan{1..3}\"}]\n")
	text, _ := run(t, exitcode.Done, "run", hall, story)
	for _, line := range []string{"\nrow2-1            11.5  22.3     63 % ", "\nrow2-2 to row2-4  11.5  22.3     98 % "} {
		if !strings.Contains(text, line) {
			t.Errorf("%q is not in\n%s", line, text)
		}
	}
}

// A probe that reads nothing has an empty field in the one kind of series, and is not in the other.
func TestASeriesOfAProbeThatIsDark(t *testing.T) {
	story := write(t, "apiVersion: updraft/v1\nkind: Scenario\nlasts: 2s\nevery: 1s\nacts: [{at: 1s, do: feed/off, of: pdu}]\n")
	text, _ := run(t, exitcode.Done, "run", "examples/chain.yaml", story, "--series", "csv")
	rows, err := csv.NewReader(strings.NewReader(text)).ReadAll()
	at := slices.Index(rows[0], "probes/r1-front")
	if err != nil || at < 0 || rows[1][at] == "" || rows[len(rows)-1][at] != "" {
		t.Errorf("%v: column %d of %v", err, at, rows)
	}
	text, _ = run(t, exitcode.Done, "run", "examples/chain.yaml", story, "--series", "json")
	lines := strings.Split(strings.TrimSpace(text), "\n")
	if !strings.Contains(lines[0], `"probes/r1-front":`) || strings.Contains(lines[len(lines)-1], "probes/") {
		t.Errorf("%s", text)
	}
	if text, _ = run(t, exitcode.Done, "run", "examples/chain.yaml", story); !strings.Contains(text, "r1-front     none") {
		t.Errorf("%s", text)
	}
}

// --step is the same as another step in the file, and what the power does has the same times by it.
func TestStepInPlaceOfThatOfTheFile(t *testing.T) {
	const plant = "examples/power.yaml"
	file, err := os.ReadFile(plant)
	if err != nil {
		t.Fatal(err)
	}
	coarse := write(t, strings.Replace(string(file), "kind: Plant\n", "kind: Plant\nstep: 60\n", 1))
	want, _ := run(t, exitcode.Done, "run", coarse, "examples/power-battery.yaml", "--series", "json")
	got, _ := run(t, exitcode.Done, "run", plant, "examples/power-battery.yaml", "--series", "json", "--step", "1m")
	fine, _ := run(t, exitcode.Done, "run", plant, "examples/power-battery.yaml", "--series", "json")
	if got != want || got == fine {
		t.Error("by --step 1m it is not as with a step of 60 in the file")
	}
	happened := func(args ...string) string {
		text, _ := run(t, exitcode.Done, append([]string{"run", plant, "examples/power-battery.yaml"}, args...)...)
		text, _, _ = strings.Cut(text, "\n\n")
		return text
	}
	if a, b := happened(), happened("--step", "1m"); a != b || !strings.Contains(a, "device/dark") {
		t.Errorf("by steps of 1 s and 1 min other things happen, or at other times:\n%s\n%s", a, b)
	}
}

func TestExitCodes(t *testing.T) {
	const head = "apiVersion: updraft/v1\nkind: Plant\n"
	draws := func(watts, more string) string {
		return write(t, head+"feeds: {a: {breaker: c, rating: 100}}\nkinds:\n  breakers: {c: {points: [[1.2, 100], [2, 10]]}}\n"+
			"  devices: {box: {parts: {all: {busy: 1"+more+"}}}}\n"+
			"devices: {b: {kind: box, feeds: [a], loads: {all: "+watts+"}}}\n")
	}
	box := func(more string) string { return draws("150", more) }
	story := write(t, "apiVersion: updraft/v1\nkind: Scenario\nlasts: 1m\nacts: [{at: 1s, do: feed/off, of: x}]\n")
	for _, c := range []struct {
		code exitcode.Code
		says string
		args []string
	}{
		{exitcode.Usage, "no such file", []string{"check", "nowhere.yaml"}},
		{exitcode.Usage, "unknown field: line 3: /things", []string{"rest", write(t, head+"things: 1\n")}},
		{exitcode.Usage, `/feeds/a/on: there is no feed "b"`, []string{"check", write(t, head+"feeds: {a: {on: b}}\n")}},
		{exitcode.Findings, "the breaker of a opens under what it carries", []string{"rest", box("")}},
		{exitcode.Done, "", []string{"rest", draws("100", "")}},
		{exitcode.Findings, "says nothing of what a carries", []string{"rest", draws("105", "")}},
		{exitcode.Findings, "says nothing of what a carries", []string{"rest", draws("250", "")}},
		{exitcode.Findings, "comes to no rest", []string{"rest", box(", stores: 5")}},
		{exitcode.Findings, "comes to no rest", []string{"run", box(", stores: 5"), write(t,
			"apiVersion: updraft/v1\nkind: Scenario\nlasts: 1m\n")}},
		{exitcode.Usage, `/acts/0: feed/off of "x": there is no feed "x"`, []string{"run", hall, story}},
		{exitcode.Usage, "has the wrong kind", []string{"run", hall, hall}},
		{exitcode.Usage, "--series is csv or json", []string{"run", hall, story, "--series", "xml"}},
		{exitcode.Usage, "exclude each other", []string{"run", hall, story, "--series", "csv", "--json"}},
		{exitcode.Usage, "--of is for a --series", []string{"run", hall, story, "--of", "liquid/t1"}},
		{exitcode.Usage, "--step is from 1ms to 1h", []string{"run", hall, story, "--step", "0s"}},
		{exitcode.Usage, "--step is from 1ms to 1h", []string{"run", hall, story, "--step", "2h"}},
		{exitcode.Usage, `there is no device "x"`, []string{"run", hall, story, "--series", "csv", "--of", "x"}},
		{exitcode.Usage, "accepts 1 arg", []string{"check"}},
	} {
		if _, says := run(t, c.code, c.args...); !strings.Contains(says, c.says) {
			t.Errorf("%v says %q, want %q", c.args, says, c.says)
		}
	}
}

// One plant has rooms and says so of its times, and a page without a scenario has no outcome.
func TestReport(t *testing.T) {
	text, _ := run(t, exitcode.Done, "report", hall)
	if !strings.Contains(text, "How fast the air of a room warms") || strings.Contains(text, "What happened") ||
		strings.Contains(text, "%!") {
		t.Errorf("a plant alone:\n%s", text)
	}
	text, _ = run(t, exitcode.Done, "report", hall, "examples/lost-feed.yaml")
	for _, want := range []string{"Open breakers at the end: `b`.", "200 of 200 devices are dark at the end."} {
		if !strings.Contains(text, want) {
			t.Errorf("it does not say %q", want)
		}
	}
	run(t, exitcode.Usage, "report", hall, "examples/none.yaml")
}

// The verdicts count the breakers of banks too, and a page counts no outlet as a feed.
func TestBanksCountInAVerdict(t *testing.T) {
	text, err := os.ReadFile("examples/pdus.yaml")
	if err != nil {
		t.Fatal(err)
	}
	heavy := write(t, strings.Replace(string(text), "busy: 420", "busy: 3000", 1))
	if _, says := run(t, exitcode.Findings, "rest", heavy); !strings.Contains(says, "r1-a/bank1") {
		t.Errorf("it says %q", says)
	}
	page, _ := run(t, exitcode.Done, "report", "examples/pdus.yaml", "examples/lost-pdu.yaml")
	for _, want := range []string{"Open breakers at the end: `r1-b/bank1`, `r1-b/bank2`.", "It has 2 feeds,"} {
		if !strings.Contains(page, want) {
			t.Errorf("the page does not say %q", want)
		}
	}
}

func TestShortAndEmptyScenarios(t *testing.T) {
	const head = "apiVersion: updraft/v1\nkind: Scenario\nlasts: "
	got, _ := run(t, exitcode.Done, "run", "examples/pdus.yaml", write(t, head+"1ms\n"), "--json")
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
	text, err := os.ReadFile("examples/pdus.yaml")
	if err != nil {
		t.Fatal(err)
	}
	plant := write(t, strings.ReplaceAll(string(text), "cpu{1..2}", "watts"))
	got, _ := run(t, exitcode.Done, "run", plant, "examples/lost-pdu.yaml", "--series", "csv", "--of", "r1/n1")
	header, _, _ := strings.Cut(got, "\n")
	for _, want := range []string{"r1/n1/watts", "r1/n1/parts/watts"} {
		if !slices.Contains(strings.Split(header, ","), want) {
			t.Errorf("there is no column %s in %s", want, header)
		}
	}
}

// A signal ends a run within the time between two samples.
func TestARunThatIsStopped(t *testing.T) {
	m, err := read("examples/pdus.yaml")
	if err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithCancel(t.Context())
	stop()
	r := runner{m: m, state: m.Start(20)}
	if err := r.forward(ctx, 7200, true); !errors.Is(err, context.Canceled) {
		t.Errorf("it ends with %v", err)
	}
}
