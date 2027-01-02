// SPDX-License-Identifier: Apache-2.0

package host

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"math"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/sineferro/libhootl/api/eventlog"
	"github.com/sineferro/libhootl/clock"

	"github.com/sineferro/updraft/edgeapi"
	"github.com/sineferro/updraft/internal/podapi"
	"github.com/sineferro/updraft/plant"
	"github.com/sineferro/updraft/plantapi"
	"github.com/sineferro/updraft/room"
)

const podded = `apiVersion: updraft/v1
kind: Plant
kinds:
  devices:
    server:
      from: invented
      parts: {cpu: {idle: 100, busy: 300, stores: 600, within: 0.04, passes: 14, toAir: 1, limit: 90}}
      fans: {fan: {still: 2, turning: 18}}
      air: [{flow: 0.1, stages: [{past: [fan]}, {past: [cpu]}]}]
      stops: 200
  aisles:
    cold: {from: invented, opening: 1}
  airHandlers:
    unit: {from: invented, flow: 6.6, fan: 3500, coil: {watts: 120000, difference: 25, flow: 6.6, water: 300}}
feeds: {a: {}, b: {}, cooling: {}}
rooms:
  hall:
    from: invented
    volume: 900
    floor: {volume: 100, leak: 0.5}
    push: 200
    aisles:
      c1: {kind: cold, side: cold, volume: 30}
      c2: {kind: cold, side: cold, volume: 30}
    airHandlers:
      unit: {kind: unit, set: 22, feed: cooling, water: {temperature: 8, flow: 300}}
racks:
  r1: {room: hall, cold: c1, devices: {"n{1..4}": {kind: server, feeds: [a]}}}
  r2: {room: hall, cold: c2, devices: {"n{1..4}": {kind: server, feeds: [b]}}}
pods:
  p1: {aisle: hall/c1, of: [r1]}
  p2: {aisle: hall/c2, of: [r2]}
`

var errAway = errors.New("nobody there")

// beside is a pod in this process that can be away, or lose answers after it has done what was asked.
type beside struct {
	pod    *Pod
	away   bool
	loses  int // answers to rounds
	rounds int
	loads  int
	reads  int
	enters chan struct{}
	hangs  chan struct{} // if not nil, a round says that it enters and then waits for this to be closed
}

func (b *beside) Load(_ context.Context, l podapi.Load) error {
	if b.away {
		return errAway
	}
	b.loads++
	return refusal(b.pod.Load(l))
}

func (b *beside) Round(_ context.Context, r podapi.Round) (podapi.Answer, error) {
	if b.away {
		return podapi.Answer{}, errAway
	}
	if b.hangs != nil {
		b.enters <- struct{}{}
		<-b.hangs
	}
	b.rounds++
	a, err := b.pod.Round(r)
	if b.loses > 0 {
		b.loses--
		return podapi.Answer{}, errAway
	}
	return a, refusal(err)
}

// refusal is what a client makes of what a pod refuses.
func refusal(err error) error {
	if no, is := errors.AsType[*Refused](err); is {
		return &plantapi.Refusal{Reason: no.Word}
	}
	return err
}

func (b *beside) Hears(_ context.Context, h podapi.Hears) error {
	if b.away {
		return errAway
	}
	return refusal(b.pod.Hears(h))
}

func (b *beside) Pod(context.Context) (podapi.Pod, error) {
	if b.away {
		return podapi.Pod{}, errAway
	}
	b.reads++
	return b.pod.Part()
}

func inPods(t testing.TB) (*Host, []*beside, Config) {
	t.Helper()
	return cut(t, podded, true)
}

// cut is a host of a plant whose pods p1 and p2 are worked out apart.
func cut(t testing.TB, plant string, driven bool) (*Host, []*beside, Config) {
	t.Helper()
	c := Config{Plant: spec(t, plant), Base: clock.NewDriven(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)), Driven: driven,
		ParentTimeout: 10 * time.Second, Log: slog.New(slog.DiscardHandler)}
	both := []*beside{{pod: NewPod(c)}, {pod: NewPod(c)}}
	c.Pods = map[string]PodServer{"p1": both[0], "p2": both[1]}
	h, err := New(c)
	if err != nil {
		t.Fatal(err)
	}
	return h, both, c
}

// look has the hall ask each pod once whether it is there.
func look(h *Host, ctx context.Context) {
	for _, at := range h.c.Pods {
		h.lookAt(ctx, at)
	}
}

func steps(t testing.TB, h *Host, n int, acts ...plantapi.Act) {
	t.Helper()
	for range n {
		if _, err := h.Step(plantapi.Step{Number: h.Status().Step + 1, Seconds: 1, Acts: acts}); err != nil {
			t.Fatal(err, err.(*Refused).Detail)
		}
	}
}

func load(of string, to float64) plantapi.Act { return plantapi.Act{Do: "load", Of: of, To: &to} }

func wantWord(t *testing.T, what string, err error, word string) {
	t.Helper()
	if r, is := errors.AsType[*Refused](err); !is || r.Word != word {
		t.Errorf("%s: %v, want %s", what, err, word)
	}
}

func kinds(h *Host) (all []string) {
	page, err := h.log.Answer(context.Background(), nil, eventlog.Query{})
	if err != nil {
		return nil
	}
	for _, c := range page.Events {
		all = append(all, strings.TrimSpace(c.Kind+" "+c.Of))
	}
	return all
}

func asText(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestALostPodIsToldGoneOnWithoutAndTakenBack(t *testing.T) {
	h, pods, _ := inPods(t)
	steps(t, h, 1)
	pods[0].away = true
	steps(t, h, 3)
	st := h.Status()
	if st.Valid || !slices.Equal(st.Why, []string{PodLost}) || !slices.Equal(kinds(h), []string{"pod-lost p1"}) {
		t.Errorf("status %+v, changes %v", st, kinds(h))
	}
	if p, err := h.Plant(); err != nil || len(p.Plant.Devices) != 8 || !(p.Plant.Devices["r1/n1"].Watts > 90) {
		t.Errorf("the pod that is lost is not shown as it was: %v, %v", p.Plant.Devices["r1/n1"], err)
	}
	_, err := h.Do(load("r1/n1", 0.5))
	wantWord(t, "an act on what is in the pod", err, PodLost)
	if _, err := h.Do(load("r2/n1", 0.5)); err != nil {
		t.Errorf("an act on what is in the other: %v", err)
	}
	_, err = h.Snapshot()
	wantWord(t, "a snapshot", err, PodLost)

	look(h, t.Context())
	if h.Status().Valid {
		t.Error("it is back while it is away")
	}
	pods[0].away = false
	look(h, t.Context())
	if st := h.Status(); !st.Valid || !slices.Contains(kinds(h), "pod-back p1") {
		t.Errorf("status %+v, changes %v", st, kinds(h))
	}
	was := pods[0].rounds
	steps(t, h, 2, load("r1/n1", 0.5))
	if _, err := h.Snapshot(); err != nil || pods[0].rounds == was || !h.Status().Valid {
		t.Errorf("after it came back: %v, %+v", err, h.Status())
	}
}

// A pod that began anew has nothing. It goes on from what the hall saw last.
func TestAPodThatBeganAnew(t *testing.T) {
	h, pods, c := inPods(t)
	steps(t, h, 2, load("r1/n1", 0.5))
	before, err := h.Plant()
	if err != nil {
		t.Fatal(err)
	}
	pods[0].pod = NewPod(c)
	steps(t, h, 1)
	if h.Status().Valid {
		t.Error("a pod without a plant took a step")
	}
	look(h, t.Context())
	steps(t, h, 1)
	after, err := h.Plant()
	if err != nil || !h.Status().Valid {
		t.Fatalf("%+v: %v", h.Status(), err)
	}
	if got, want := after.Plant.Devices["r1/n1"].Watts, before.Plant.Devices["r1/n1"].Watts; got < want-1 || got > want+1 {
		t.Errorf("it draws %v W, and drew %v", got, want)
	}
}

// An answer that got lost is asked for again, and nothing is done twice.
func TestALostAnswerChangesNothing(t *testing.T) {
	h, _, _ := inPods(t)
	other, pods, _ := inPods(t)
	steps(t, h, 1, load("r1/n1", 0.5))
	steps(t, other, 1, load("r1/n1", 0.5))
	for range 4 {
		pods[0].loses = 1
		steps(t, h, 1)
		steps(t, other, 1)
	}
	if a, b := asText(t, h.View().State), asText(t, other.View().State); a != b || !other.Status().Valid {
		t.Errorf("with answers that were lost it is\n%s\nand without\n%s", b, a)
	}
}

func TestASnapshotOfAHallHasItsPods(t *testing.T) {
	h, _, _ := inPods(t)
	steps(t, h, 3, load("r1/n{1..4}", 0.5))
	taken, err := h.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	steps(t, h, 5)
	want := asText(t, h.View().State)
	steps(t, h, 3, load("r1/n{1..4}", 0))
	if _, err := h.Restore(taken.Snapshot); err != nil {
		t.Fatal(err)
	}
	steps(t, h, 5)
	if got := asText(t, h.View().State); got != want {
		t.Errorf("gone on from the snapshot it is\n%s\nand was\n%s", got, want)
	}
	other, _, _ := inPods(t)
	if _, err := other.Restore(taken.Snapshot); err != nil {
		t.Fatal(err)
	}
	steps(t, other, 5)
	if got := asText(t, other.View().State); got != want {
		t.Error("another hall goes on otherwise from the same snapshot")
	}
}

// A step that is refused leaves the pods as they were, acts and all.
func TestARefusedStepIsUndoneInPods(t *testing.T) {
	h, _, _ := inPods(t)
	steps(t, h, 2)
	want := asText(t, h.View().State)
	for _, acts := range [][]plantapi.Act{nil, {load("r1/n1", 0.5)}} {
		_, err := h.Step(plantapi.Step{Number: 3, Seconds: 1, Acts: acts, Told: map[string]edgeapi.Out{"nobody": {}}})
		wantWord(t, "a step for a device that is not there", err, "invalid")
		if got := asText(t, h.View().State); got != want || !h.Status().Valid {
			t.Errorf("after %d acts it is\n%s\nand was\n%s", len(acts), got, want)
		}
	}
	steps(t, h, 1)
	other, _, _ := inPods(t)
	steps(t, other, 3)
	if got, want := h.View().State, other.View().State; !reflect.DeepEqual(got.Devices, want.Devices) {
		t.Error("the pods kept something of a step that was refused")
	}
}

func TestPodsThatAHostRefuses(t *testing.T) {
	_, pods, c := inPods(t)
	for says, with := range map[string]map[string]PodServer{
		`no such pod or room: "p3"`: {"p1": pods[0], "p2": pods[1], "p3": pods[1]},
		"do not answer, or r":       {"p1": pods[0], "p2": &beside{away: true}},
	} {
		c.Pods = with
		if _, err := New(c); err == nil || !strings.Contains(err.Error(), says) {
			t.Errorf("want %q, got %v", says, err)
		}
	}
}

// A load that a pod does not take is as if it had not been.
func TestALoadWithoutAPod(t *testing.T) {
	h, pods, _ := inPods(t)
	steps(t, h, 2)
	pods[1].away = true
	_, err := h.Load(*spec(t, strings.Replace(podded, "volume: 900", "volume: 800", 1)), false)
	wantWord(t, "a load", err, PodLost)
	pods[1].away = false
	look(h, t.Context())
	steps(t, h, 2)
	if st := h.Status(); !st.Valid || st.Step != 4 {
		t.Errorf("%+v", st)
	}
	// One without pods is worked out here.
	if _, err := h.Load(*spec(t, tiny), true); err != nil {
		t.Fatal(err)
	}
	was := pods[0].rounds
	if steps(t, h, 1); pods[0].rounds != was {
		t.Error("a plant without pods asked one")
	}
}

func TestAPodWithoutItsHall(t *testing.T) {
	for _, scale := range []float64{0, 2} {
		h, pods, c := inPods(t)
		steps(t, h, 1)
		p, base := pods[0].pod, c.Base.(*clock.Driven)
		p.Hears(podapi.Hears{For: p.of, Scale: scale})
		p.alone()
		if !p.Status().Valid {
			t.Error("its hall was there just now")
		}
		base.Advance(c.ParentTimeout)
		p.alone()
		if st := p.Status(); !slices.Equal(st.Why, []string{NoParent}) {
			t.Errorf("status %+v", st)
		}
		for range 3 {
			base.Advance(p.alone())
		}
		want := 1.
		if scale > 0 {
			want = 4
		}
		if got, err := p.Part(); err != nil || got.Seconds != want {
			t.Errorf("at a scale of %v it is at %v s, want %v: %v", scale, got.Seconds, want, err)
		}
		// The hall finds a pod that is elsewhere, and takes it back.
		steps(t, h, 1)
		if scale > 0 {
			look(h, t.Context())
		}
		steps(t, h, 1)
		if st := p.Status(); !st.Valid || !h.Status().Valid || st.Seq == 0 {
			t.Errorf("the pod has %+v and the hall %+v", st, h.Status())
		}
		got, err := p.Part()
		if err != nil || got.Seconds != 3 {
			t.Errorf("the pod is at %v s: %v", got.Seconds, err)
		}
	}
}

// A round that is refused does not say that the hall is there.
func TestARefusedRoundIsNotHeard(t *testing.T) {
	h, pods, c := inPods(t)
	steps(t, h, 1)
	p := pods[0].pod
	c.Base.(*clock.Driven).Advance(c.ParentTimeout)
	p.alone()
	for _, in := range []podapi.Round{{For: p.of, Number: 99, Do: podapi.End}, {Number: p.Status().Step + 1, Do: podapi.End}} {
		if _, err := p.Round(in); err == nil || !slices.Equal(p.Status().Why, []string{NoParent}) {
			t.Errorf("%+v: %v, %+v", in, err, p.Status())
		}
	}
	steps(t, h, 1)
	if !p.Status().Valid {
		t.Errorf("after a round that was taken: %+v", p.Status())
	}
}

func TestRoundsAreNumbered(t *testing.T) {
	_, _, c := inPods(t)
	p := NewPod(c)
	_, err := p.Round(podapi.Round{Number: 1, Do: podapi.End})
	wantWord(t, "a round before a load", err, "no-pod")
	h, pods, _ := inPods(t)
	steps(t, h, 1)
	p = pods[0].pod
	next := p.Status().Step + 1
	_, err = p.Round(podapi.Round{For: p.of, Number: next + 1, Do: podapi.End, Said: json.RawMessage("{}")})
	if r, is := errors.AsType[*Refused](err); !is || r.Word != "out-of-step" || r.Expected != next {
		t.Errorf("a number too high: %+v", err)
	}
	_, err = p.Round(podapi.Round{For: p.of, Number: next, Do: podapi.End, Said: json.RawMessage("{}")})
	wantWord(t, "an end without a beginning", err, "invalid")
	_, err = p.Round(podapi.Round{For: p.of, Number: next, Do: "other", Said: json.RawMessage("{}")})
	wantWord(t, "another word", err, "bad-body")
}

// A step with pods takes calls, so a hall that is behind works off one piece at a time, and lets go of its lock between them.
func TestAHallThatIsBehindLetsOthersIn(t *testing.T) {
	h, pods, c := cut(t, podded, false)
	base := c.Base.(*clock.Driven)
	began := h.at
	was := pods[0].rounds
	base.Advance(40 * time.Second)
	h.pace()
	if at, asked := h.at.Sub(began), pods[0].rounds-was; at != time.Second || asked == 0 || asked > 4 {
		t.Errorf("in one go it went on by %v, with %d rounds", at, asked)
	}
	for range 39 {
		h.pace()
	}
	if at := h.at.Sub(began); at != 40*time.Second {
		t.Errorf("it came to %v", at)
	}
}

// An act goes with the next step, and no pod is read or loaded for it. It comes to the same as where all was brought
// together first.
func TestAnActGoesWithTheStep(t *testing.T) {
	h, pods, _ := inPods(t)
	other, _, _ := inPods(t)
	steps(t, h, 2)
	steps(t, other, 2)
	for _, act := range []plantapi.Act{load("r1/n1", 0.5), load("r2/n{1..4}", 0.2), {Do: "feed/off", Of: "b"},
		{Do: "airHandler/off", Of: "hall/unit"}, load("r{1..2}/n2", 0.7), {Do: "device/off", Of: "r1/n3"}} {
		was := [2]beside{*pods[0], *pods[1]}
		steps(t, h, 1, act)
		for i, pod := range pods {
			if pod.loads != was[i].loads || pod.reads != was[i].reads {
				t.Errorf("%v: p%d is read or loaded for it", act, i+1)
			}
		}
		other.View() // brings all of it to the hall first
		steps(t, other, 1, act)
		steps(t, h, 2)
		steps(t, other, 2)
	}
	// Who looks right after an act sees all of the plant, and not only what the act has touched.
	other.View()
	for _, h := range []*Host{h, other} {
		if _, err := h.Do(load("r1/n1", 0.1)); err != nil {
			t.Fatal(err)
		}
	}
	if got, want := asText(t, h.View().State), asText(t, other.View().State); got != want || !h.Status().Valid {
		t.Errorf("it came to\n%s\nand with all told to\n%s", got, want)
	}
}

// A pod works out what its plant is once, and anew for another plant.
func TestAPodKeepsItsPlant(t *testing.T) {
	h, pods, _ := inPods(t)
	p := pods[0].pod
	was := p.split
	taken, err := h.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.Restore(taken.Snapshot); err != nil || pods[0].loads != 2 || p.split != was {
		t.Errorf("after a restore and %d loads it has worked out its plant again: %v", pods[0].loads, err)
	}
	if _, err := h.Load(*spec(t, strings.Replace(podded, "busy: 300", "busy: 200", 1)), true); err != nil {
		t.Fatal(err)
	}
	steps(t, h, 1)
	if got := h.View().Output.Devices[0].Out.Feeds[0]; p.split == was || got > 250 {
		t.Errorf("of another plant it draws %v W", got)
	}
}

// A step that fails once the pods have gone on is taken back in them, acts and all. One that does not hear of it is made anew.
func TestAStepThatFailsLateIsUndone(t *testing.T) {
	h, pods, _ := inPods(t)
	steps(t, h, 2)
	h.pods.began(0)
	was := h.running
	if _, err := h.apply([]plant.Act{{Do: plant.Load, Of: "r1/n1", To: new(0.)}}, h.at, 0); err != nil {
		t.Fatal(err)
	}
	s, out, err := h.step(1)
	if err != nil {
		t.Fatal(err)
	}
	h.state, h.out = s, out
	pods[0].away = true // and so does not hear that the step came to nothing
	h.undo(was)
	if got := h.anyLost(); !slices.Equal(got, []string{"p1"}) {
		t.Errorf("these are elsewhere: %v", got)
	}
	pods[0].away = false
	look(h, t.Context())
	steps(t, h, 1)
	other, _, _ := inPods(t)
	steps(t, other, 3)
	got, want := h.View(), other.View()
	if a, b := got.Output.Devices[0].Out.Feeds[0], want.Output.Devices[0].Out.Feeds[0]; a < b-1 || a > b+1 ||
		got.State.Steps != want.State.Steps || len(h.anyLost()) != 0 {
		t.Errorf("it draws %v W at step %d, want %v at %d", a, got.State.Steps, b, want.State.Steps)
	}
}

// While a pod hangs in the middle of a step, who asks how the hall is gets an answer.
func TestAHallAnswersWhileAPodHangs(t *testing.T) {
	h, pods, _ := inPods(t)
	steps(t, h, 2)
	enters, hangs := make(chan struct{}, 9), make(chan struct{})
	pods[0].enters, pods[0].hangs = enters, hangs
	ended := make(chan error, 1)
	go func() {
		_, err := h.Step(plantapi.Step{Number: 3, Seconds: 1})
		ended <- err
	}()
	<-enters
	if st := h.Status(); st.Step != 2 || !st.Valid || h.Clock().Now != st.Now || len(st.StandIns) != 1 {
		t.Errorf("status %+v", st)
	}
	if _, err := h.Changes(t.Context(), eventlog.Query{}); err != nil {
		t.Errorf("changes: %v", err)
	}
	close(hangs)
	if err := <-ended; err != nil || h.Status().Step != 3 {
		t.Errorf("%v, %+v", err, h.Status())
	}
}

// A pod learns by the step itself that it has ended the line of its hall. So it does not go on alone if that is lost then. And a
// hall that goes by a line goes on without a pod, and takes it back.
func TestPodsOfAHallOnALine(t *testing.T) {
	h, pods, c := inPods(t)
	base := c.Base.(*clock.Driven)
	goes := func(seconds int) {
		t.Helper()
		for range seconds {
			base.Advance(time.Second / 2)
			h.pace()
		}
	}
	if err := h.Line(plantapi.Line{Number: 1, Epoch: base.Now(), Site: base.Now(), Scale: 2}); err != nil {
		t.Fatal(err)
	}
	goes(3)
	if got := pods[0].pod.scale; got != 2 || !h.Status().Valid {
		t.Errorf("the pod goes by %v, and the hall has %+v", got, h.Status())
	}
	pods[0].away = true
	goes(3)
	if st := h.Status(); !slices.Equal(st.Why, []string{PodLost}) || h.View().State.Steps != 6 {
		t.Errorf("without the pod: %+v at step %d", st, h.View().State.Steps)
	}
	pods[0].away = false
	look(h, t.Context())
	goes(2)
	if part, err := pods[0].pod.Part(); err != nil || part.Seconds != 8 || !h.Status().Valid {
		t.Errorf("with the pod back: %+v, which is at %v s: %v", h.Status(), part.Seconds, err)
	}
	steps(t, h, 1)
	p := pods[0].pod
	if p.scale != 0 {
		t.Errorf("after a step the pod still goes by %v", p.scale)
	}
	base.Advance(c.ParentTimeout)
	for range 3 {
		base.Advance(p.alone())
	}
	if part, err := p.Part(); err != nil || part.Seconds != 9 {
		t.Errorf("alone it went on to %v s: %v", part.Seconds, err)
	}
}

// A hall with layers of air that is worked out in parts, as they tell each other, has in each layer what the whole one has.
func TestLayersCrossBetweenHallAndPods(t *testing.T) {
	layered := strings.Replace(podded, "    volume: 900\n", "    volume: 900\n    layers: 3\n", 1)
	apart, _, c := cut(t, layered, true)
	c.Pods, c.Plant = nil, spec(t, layered)
	c.Plant.Pods = nil
	whole, err := New(c)
	if err != nil {
		t.Fatal(err)
	}
	for _, h := range []*Host{apart, whole} {
		steps(t, h, 1, load("r1/n{1..4}", 1))
		steps(t, h, 60)
	}
	got, want := apart.View().State.Rooms[0].Air, whole.View().State.Rooms[0].Air
	all := func(a room.State) []float64 { return append(a.Layers(), a.Aisles...) }
	g, w := all(got), all(want)
	if !apart.Status().Valid || len(w) != 9 || len(g) != len(w) {
		t.Fatalf("%+v: temperatures by layer %v, of the whole %v", apart.Status(), g, w)
	}
	for i := range w {
		if math.Abs(g[i]-w[i]) > 1e-3 {
			t.Errorf("temperature %d by layer is %v, in the whole hall %v", i, g[i], w[i])
		}
	}
	if slices.Max(w[:3])-slices.Min(w[:3]) < 0.1 {
		t.Errorf("the layers of the room are %v", w[:3])
	}
}
