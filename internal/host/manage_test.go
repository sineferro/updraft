// SPDX-License-Identifier: Apache-2.0

package host

import (
	"errors"
	"log/slog"
	"slices"
	"testing"
	"time"

	"github.com/sineferro/libhootl/clock"

	"github.com/sineferro/updraft/plantapi"
)

const strips = `apiVersion: updraft/v1
kind: Plant
kinds:
  breakers:
    b: {points: [[1.11, 1100], [1.8, 33]], runsOn: early}
  pdus:
    strip: {outlets: 4, breaker: b, rating: 100}
feeds:
  row: {}
pdus:
  p: {kind: strip, on: row}
`

// managedAt is a driven host of the strips that is asked about its PDUs.
func managedAt(t *testing.T) *Host {
	t.Helper()
	h, err := New(Config{Plant: spec(t, strips), Managed: true, Driven: true, ParentTimeout: time.Hour,
		Base: clock.NewDriven(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)), Log: slog.New(slog.DiscardHandler)})
	if err != nil {
		t.Fatal(err)
	}
	return h
}

// pass steps a driven host by some seconds.
func pass(t *testing.T, h *Host, seconds float64, acts ...plantapi.Act) {
	t.Helper()
	number := h.Status().Step + 1
	if _, err := h.Step(plantapi.Step{Number: number, Seconds: seconds, Acts: acts}); err != nil {
		t.Fatal(err)
	}
}

func outlet(do, of string, after time.Duration) Timed {
	return Timed{After: after, Act: plantapi.Act{Do: do, Of: of}}
}

// on are the outlets of p that are switched on.
func on(t *testing.T, h *Host) (all []bool) {
	t.Helper()
	p, err := h.Plant()
	if err != nil {
		t.Fatal(err)
	}
	for _, o := range p.Plant.PDUs["p"].Outlets {
		all = append(all, o.On)
	}
	return all
}

func TestDoAll(t *testing.T) {
	h := managedAt(t)
	pass(t, h, 1)
	seq := h.Status().Seq
	both := []Timed{outlet("feed/off", "p/1", 0), outlet("feed/off", "p/2", 0)}
	if err := h.CheckAll(both); err != nil || !slices.Equal(on(t, h), []bool{true, true, true, true}) || h.Status().Seq != seq {
		t.Fatalf("a check does something, or fails: %v %v", on(t, h), err)
	}
	at, err := h.DoAll(both)
	if err != nil || !slices.Equal(on(t, h), []bool{false, false, true, true}) {
		t.Fatalf("outlets %v: %v", on(t, h), err)
	}
	// They are the changes that the operator's own acts make, at one instant.
	c := next(t, h, seq)
	if len(c) != 2 || c[0] != (plantapi.Change{Seq: seq + 1, At: at, Kind: plantapi.ChangeAct, Key: "feed/off", Of: "p/1"}) ||
		c[1] != (plantapi.Change{Seq: seq + 2, At: at, Kind: plantapi.ChangeAct, Key: "feed/off", Of: "p/2"}) {
		t.Errorf("changes %+v", c)
	}
}

func TestDoAllLater(t *testing.T) {
	h := managedAt(t)
	pass(t, h, 1)
	at, err := h.DoAll([]Timed{outlet("feed/off", "p/1", 0), outlet("feed/on", "p/1", 5*time.Second),
		outlet("feed/off", "p/2", 5*time.Second)})
	s, _ := h.Schedule()
	if err != nil || len(s.Entries) != 1 || !s.Entries[0].Due.Equal(at.Add(5*time.Second)) || len(s.Entries[0].Acts) != 2 {
		t.Fatalf("schedule %+v: %v", s, err)
	}
	pass(t, h, 4)
	if !slices.Equal(on(t, h), []bool{false, true, true, true}) {
		t.Errorf("after 4 s the outlets are %v", on(t, h))
	}
	pass(t, h, 1)
	if !slices.Equal(on(t, h), []bool{true, false, true, true}) {
		t.Errorf("after 5 s the outlets are %v", on(t, h))
	}
}

// One act that cannot be done leaves all of them undone.
func TestDoAllOrNone(t *testing.T) {
	h := managedAt(t)
	pass(t, h, 1)
	first := outlet("feed/off", "p/1", 0)
	full := func() {
		for range mostWaiting {
			if _, err := h.Later(h.Now().Add(time.Hour), off2()); err != nil {
				t.Fatal(err)
			}
		}
	}
	for _, c := range []struct {
		name  string
		setup func()
		acts  []Timed
		word  string
	}{
		{"an act now that is none", nil, []Timed{first, outlet("feed/off", "p/9", 0)}, "invalid"},
		{"one for later that is none", nil, []Timed{first, outlet("feed/on", "p/9", time.Second)}, "invalid"},
		{"no room for what is for later", full, []Timed{first, outlet("feed/on", "p/1", time.Second)}, "too-many"},
	} {
		if c.setup != nil {
			c.setup()
		}
		waiting, _ := h.Schedule()
		_, err := h.DoAll(c.acts)
		wantRefused(t, c.name, err, c.word)
		wantRefused(t, c.name+", checked", h.CheckAll(c.acts), c.word)
		after, _ := h.Schedule()
		if !slices.Equal(on(t, h), []bool{true, true, true, true}) || len(after.Entries) != len(waiting.Entries) {
			t.Errorf("%s: outlets %v, %d wait", c.name, on(t, h), len(after.Entries))
		}
	}
}

func off2() plantapi.Act { return plantapi.Act{Do: "feed/off", Of: "p/2"} }

// A PDU is up for as long as its controller has had power, whether somebody looked meanwhile or not.
func TestControllersUp(t *testing.T) {
	h := managedAt(t)
	want := func(what string, powered bool, up time.Duration, starts uint64) {
		t.Helper()
		got := h.Look().Controllers
		if len(got) != 1 || got[0] != (Controller{Powered: powered, Up: up, Starts: starts}) {
			t.Errorf("%s: %+v", what, got)
		}
	}
	want("at the start", true, 0, 0)
	pass(t, h, 10)
	want("after 10 s", true, 10*time.Second, 0)
	pass(t, h, 5, plantapi.Act{Do: "breaker/open", Of: "p"})
	want("with its breaker open", true, 15*time.Second, 0)
	saved, err := h.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.Do(plantapi.Act{Do: "feed/off", Of: "row"}); err != nil {
		t.Fatal(err)
	}
	if got := h.Look().Controllers[0]; got.Powered {
		t.Errorf("in the dark: %+v", got)
	}
	pass(t, h, 5)
	pass(t, h, 1, plantapi.Act{Do: "feed/on", Of: "row"})
	pass(t, h, 2)
	want("3 s after power is back", true, 3*time.Second, 1)
	// A schedule's act is seen at its instant.
	if _, err := h.Later(h.Look().At.Add(time.Second), plantapi.Act{Do: "feed/off", Of: "row"}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Later(h.Look().At.Add(2*time.Second), plantapi.Act{Do: "feed/on", Of: "row"}); err != nil {
		t.Fatal(err)
	}
	pass(t, h, 5)
	want("3 s after a scheduled return", true, 3*time.Second, 2)
	// A snapshot does not hold since when a controller is up: after a restore it is up since the plant began.
	if _, err := h.Restore(saved.Snapshot); err != nil {
		t.Fatal(err)
	}
	want("restored", true, 15*time.Second, 2)
}

// A plant that is loaded leaves what it keeps up, and starts what is new at that instant.
func TestControllersLoad(t *testing.T) {
	h := managedAt(t)
	pass(t, h, 10)
	more := spec(t, strips+"  q: {kind: strip, on: row}\n")
	for _, anew := range []bool{false, true} {
		if _, err := h.Load(*more, anew); err != nil {
			t.Fatal(err)
		}
		got := h.Look().Controllers
		up := []time.Duration{10 * time.Second, 0}
		if anew {
			up[0] = 0
		}
		if len(got) != 2 || got[0].Up != up[0] || got[1].Up != up[1] {
			t.Errorf("anew %v: %+v", anew, got)
		}
	}
}

// A host that nobody asks about its PDUs keeps nothing about them.
func TestControllersNotKept(t *testing.T) {
	h, err := New(Config{Plant: spec(t, strips), Base: clock.NewDriven(time.Time{}), Log: slog.New(slog.DiscardHandler)})
	if err != nil || h.up != nil || len(h.Look().Controllers) != 0 {
		t.Errorf("%v %v", h.up, err)
	}
}

func wantRefused(t *testing.T, what string, err error, word string) {
	t.Helper()
	if r, is := errors.AsType[*Refused](err); !is || r.Word != word {
		t.Errorf("%s: %v, want %s", what, err, word)
	}
}

// Those who wait hear of a controller that loses its power or has it again, and of no other act.
func TestPowerChanged(t *testing.T) {
	h := managedAt(t)
	told := func(changed <-chan struct{}) bool {
		select {
		case <-changed:
			return true
		default:
			return false
		}
	}
	for _, c := range []struct {
		do, of string
		want   bool
	}{
		{"feed/off", "p/1", false}, {"feed/off", "row", true}, {"feed/on", "row", true}, {"feed/on", "p/1", false},
	} {
		changed := h.PowerChanged()
		if _, err := h.Do(plantapi.Act{Do: c.do, Of: c.of}); err != nil {
			t.Fatal(err)
		}
		if told(changed) != c.want {
			t.Errorf("%s %s: told %t", c.do, c.of, !c.want)
		}
	}
}

// A later switch of an outlet takes back the "on" that a power cycle still has for it, and nothing else that waits.
func TestALaterSwitchEndsAPowerCycle(t *testing.T) {
	cycle := func(of string) []Timed {
		return []Timed{outlet("feed/off", of, 0), outlet("feed/on", of, 5*time.Second)}
	}
	two := append(cycle("p/1"), cycle("p/2")...)
	for _, c := range []struct {
		name  string
		later Timed
		want  []bool
	}{
		{"off", outlet("feed/off", "p/1", 0), []bool{false, true, true, true}},
		{"of all of the PDU", outlet("feed/off", "p", 0), []bool{false, false, true, true}},
		{"of another outlet", outlet("feed/off", "p/3", 0), []bool{true, true, false, true}},
	} {
		h := managedAt(t)
		pass(t, h, 1)
		for _, acts := range [][]Timed{two, {c.later}} {
			if _, err := h.DoAll(acts); err != nil {
				t.Fatal(err)
			}
		}
		pass(t, h, 5)
		if got := on(t, h); !slices.Equal(got, c.want) {
			t.Errorf("%s: outlets %v, want %v", c.name, got, c.want)
		}
	}
}

// A second cycle puts off the "on" of the first, and the operator's own schedule is not the PDU's to end. Both hold after a
// restore too.
func TestWhatAPowerCycleLeavesToWait(t *testing.T) {
	h := managedAt(t)
	pass(t, h, 1)
	if _, err := h.Later(h.Now().Add(time.Hour), off2()); err != nil {
		t.Fatal(err)
	}
	cycle := []Timed{outlet("feed/off", "p/1", 0), outlet("feed/on", "p/1", 5*time.Second)}
	for range 2 {
		if _, err := h.DoAll(cycle); err != nil {
			t.Fatal(err)
		}
	}
	if s, _ := h.Schedule(); len(s.Entries) != 2 {
		t.Fatalf("schedule %+v", s)
	}
	taken, err := h.Snapshot()
	if err == nil {
		_, err = h.Restore(taken.Snapshot)
	}
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.DoAll([]Timed{outlet("feed/on", "p", 0)}); err != nil {
		t.Fatal(err)
	}
	if s, _ := h.Schedule(); len(s.Entries) != 1 || s.Entries[0].Acts[0].Do != off2().Do {
		t.Fatalf("schedule %+v", s)
	}
}
