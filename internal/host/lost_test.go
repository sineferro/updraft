// SPDX-License-Identifier: Apache-2.0

package host

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/sineferro/libhootl/api/eventlog"
	"github.com/sineferro/libhootl/clock"

	"github.com/sineferro/updraft/edgeapi"
	"github.com/sineferro/updraft/internal/podapi"
	"github.com/sineferro/updraft/plantapi"
)

// A plant in pods, with a device outside in the first.
var withOutside = strings.NewReplacer("  aisles:\n    cold: {from",
	"    ext: {from: invented, outside: true, flow: 0.1, stops: 200}\n  aisles:\n    cold: {from",
	"feeds: [a]}}}", "feeds: [a]}, x: {kind: ext, feeds: [a]}}}").Replace(podded)

func tells(watts float64) map[string]edgeapi.Out {
	return map[string]edgeapi.Out{"r1/x": {Feeds: []float64{watts}, Exhaust: watts, Speed: 1}}
}

func watts(t *testing.T, h *Host, of string) float64 {
	t.Helper()
	p, err := h.Plant()
	if err != nil {
		t.Fatal(err)
	}
	return p.Plant.Devices[of].Watts
}

func changesOf(t *testing.T, h *Host) []plantapi.Change {
	t.Helper()
	page, err := h.log.Answer(context.Background(), nil, eventlog.Query{})
	if err != nil {
		t.Fatal(err)
	}
	return page.Events
}

// has says whether there is a change that is as one, but for its number and time.
func has(t *testing.T, h *Host, want plantapi.Change) bool {
	t.Helper()
	return slices.ContainsFunc(changesOf(t, h), func(c plantapi.Change) bool {
		return c.Kind == want.Kind && c.Key == want.Key && c.Of == want.Of && c.ActID == want.ActID && c.Reason == want.Reason
	})
}

// An act that was answered as done is done in the pod too, also if that was gone before it could hear of it.
func TestAnActThatAPodMissed(t *testing.T) {
	for name, anew := range map[string]bool{"it kept what it had": false, "it began anew": true} {
		h, pods, c := inPods(t)
		steps(t, h, 2)
		pods[0].away = true
		if _, err := h.Do(plantapi.Act{Do: "device/off", Of: "r1/n1"}); err != nil {
			t.Fatal(err)
		}
		steps(t, h, 1)
		if pods[0].away = false; anew {
			pods[0].pod = NewPod(c)
		}
		look(h, t.Context())
		steps(t, h, 1)
		if got := watts(t, h, "r1/n1"); got != 0 || !h.Status().Valid {
			t.Errorf("%s: what is off draws %v W, %+v", name, got, h.Status())
		}
	}
}

// loadsLast does what a load says and loses the answer.
type loadsLast struct {
	*beside
	on bool
}

func (l *loadsLast) Load(ctx context.Context, of podapi.Load) error {
	err := l.beside.Load(ctx, of)
	if l.on {
		return errAway
	}
	return err
}

// A restore that one pod does not take is done in none, whether that pod has done it or not.
func TestARestoreIsDoneInAllPodsOrInNone(t *testing.T) {
	for name, does := range map[string]bool{"it is away": false, "its answer is lost": true} {
		h, pods, _ := inPods(t)
		steps(t, h, 2)
		taken, err := h.Snapshot()
		if err != nil {
			t.Fatal(err)
		}
		steps(t, h, 2, load("r{1..2}/n{1..4}", 0))
		idle := watts(t, h, "r2/n1")
		first := &loadsLast{beside: pods[0]}
		h.pods.all[0].at, h.c.Pods["p1"] = first, first
		h.tells()
		first.on, pods[0].away = does, !does
		_, err = h.Restore(taken.Snapshot)
		wantWord(t, name+": a restore", err, PodLost)
		first.on, pods[0].away = false, false
		look(h, t.Context())
		steps(t, h, 2)
		if a, b := watts(t, h, "r1/n1"), watts(t, h, "r2/n1"); a > idle+1 || b > idle+1 || !h.Status().Valid {
			t.Errorf("%s: after a restore that was refused they draw %v and %v W, and %v before", name, a, b, idle)
		}
	}
}

// A pod that began anew goes by what its devices outside were told last, and not by what was collected last.
func TestAPodThatBeganAnewKnowsWhatWasTold(t *testing.T) {
	h, pods, c := cut(t, withOutside, true)
	send := func(told map[string]edgeapi.Out) {
		t.Helper()
		if _, err := h.Step(plantapi.Step{Number: h.Status().Step + 1, Seconds: 1, Told: told}); err != nil {
			t.Fatal(err)
		}
	}
	send(tells(500))
	h.View()
	send(tells(5000))
	pods[0].pod = NewPod(c)
	send(nil)
	send(tells(6000)) // while it is lost
	look(h, t.Context())
	send(nil)
	if got := watts(t, h, "r1/x"); got != 6000 || !h.Status().Valid {
		t.Errorf("told 6000 W it draws %v, %+v", got, h.Status())
	}
}

// While a step waits for a pod that hangs, the others hear that their hall is there.
func TestAPodThatHangsIsNotInTheWayOfOthers(t *testing.T) {
	h, pods, c := inPods(t)
	steps(t, h, 1)
	pods[0].enters, pods[0].hangs = make(chan struct{}, 9), make(chan struct{})
	ended := make(chan error, 1)
	go func() {
		_, err := h.Step(plantapi.Step{Number: 2, Seconds: 1})
		ended <- err
	}()
	<-pods[0].enters
	c.Base.(*clock.Driven).Advance(c.ParentTimeout - 1)
	heard := make(chan struct{})
	go func() { defer close(heard); h.lookAt(t.Context(), pods[1]) }()
	select {
	case <-heard:
	case <-time.After(10 * time.Second):
		t.Error("it is told after the step only")
	}
	c.Base.(*clock.Driven).Advance(1)
	if pods[1].pod.alone(); !pods[1].pod.Status().Valid {
		t.Errorf("it believes that its hall is gone: %+v", pods[1].pod.Status())
	}
	close(pods[0].hangs)
	if err := <-ended; err != nil {
		t.Error(err)
	}
}

// loadsOn is a pod whose next load waits for on, and then says that it is done.
type loadsOn struct {
	*beside
	on, done chan struct{}
}

func (p loadsOn) Load(ctx context.Context, l podapi.Load) error {
	<-p.on
	defer func() { p.done <- struct{}{} }()
	return p.beside.Load(ctx, l)
}

// The same while a load waits for one, by which the others go already.
func TestAPodThatHangsAtALoad(t *testing.T) {
	h, pods, c := inPods(t)
	now := make(chan struct{})
	close(now)
	hangs, goes := loadsOn{pods[0], make(chan struct{}), make(chan struct{}, 9)}, loadsOn{pods[1], now, make(chan struct{}, 9)}
	h.c.Pods = map[string]PodServer{"p1": hangs, "p2": goes}
	h.pods.all[0].at, h.pods.all[1].at = hangs, goes
	h.tells()
	loaded := make(chan error, 1)
	go func() {
		_, err := h.Load(*spec(t, podded), true)
		loaded <- err
	}()
	<-goes.done
	c.Base.(*clock.Driven).Advance(c.ParentTimeout - 1)
	over := make(chan struct{})
	go func() { defer close(over); h.lookAt(t.Context(), goes) }()
	select {
	case <-over:
	case <-time.After(10 * time.Second):
		t.Error("it is told after the load only")
	}
	c.Base.(*clock.Driven).Advance(1)
	if pods[1].pod.alone(); !pods[1].pod.Status().Valid {
		t.Errorf("it believes that its hall is gone: %+v", pods[1].pod.Status())
	}
	close(hangs.on)
	if err := <-loaded; err != nil {
		t.Error(err)
	}
	if <-over; !h.Status().Valid {
		t.Errorf("after the load: %+v", h.Status())
	}
}

// A pod that is gone before its first answer holds up nothing. It is worked out from what it began with.
func TestAPodThatNeverAnswered(t *testing.T) {
	h, pods, _ := inPods(t)
	whole, _ := hostOf(t, podded, true)
	pods[0].away = true
	steps(t, h, 3)
	steps(t, whole, 3)
	got, want := h.View().Output.Feeds[0].Drawn, whole.View().Output.Feeds[0].Drawn
	if why := h.Status().Why; !slices.Equal(why, []string{PodLost}) || got < want*0.99 || got > want*1.01 {
		t.Errorf("why %v, and the feed gives %v W of %v", why, got, want)
	}
}

// A pod whose answers are not its own is lost, and the plant goes on.
func TestAPodThatAnswersNonsense(t *testing.T) {
	h, pods, _ := inPods(t)
	steps(t, h, 1)
	h.pods.all[0].at = &liar{pods[0], podapi.Begin, []byte("{}")}
	steps(t, h, 1)
	if st := h.Status(); !slices.Equal(st.Why, []string{PodLost}) || !slices.Equal(st.LostPods, []string{"p1"}) {
		t.Errorf("status %+v", st)
	}
}

// A process is one pod of one hall.
func TestAPodIsOfOneHall(t *testing.T) {
	h, pods, c := inPods(t)
	steps(t, h, 1)
	c.Pods = map[string]PodServer{"p1": &beside{pod: pods[0].pod}, "p2": &beside{pod: pods[0].pod}}
	if _, err := New(c); err == nil || !errors.Is(err, ErrTaken) {
		t.Errorf("another hall takes it: %v", err)
	}
	steps(t, h, 1)
	if !h.Status().Valid {
		t.Errorf("the first hall has %+v", h.Status())
	}
	alone := NewPod(c)
	c.Pods = map[string]PodServer{"p1": &beside{pod: alone}, "p2": &beside{pod: alone}}
	if _, err := New(c); err == nil || errors.Is(err, ErrTaken) {
		t.Errorf("one process for two pods: %v", err)
	}
	// One that is not heard any more has lost it, and is told so if it comes back.
	c.Pods = map[string]PodServer{"p1": pods[0], "p2": pods[1]}
	c.Base.(*clock.Driven).Advance(c.ParentTimeout)
	other, err := New(c)
	if err != nil {
		t.Fatal(err)
	}
	steps(t, h, 1)
	look(h, t.Context())
	if why := h.Status().Why; !slices.Equal(why, []string{NoParent, PodLost}) && !slices.Equal(why, []string{PodLost}) {
		t.Errorf("the first hall has %v", why)
	}
	if steps(t, other, 1); !other.Status().Valid {
		t.Errorf("the second has %+v", other.Status())
	}
}

// A hall that ends lets go of its pods, so the next one has them at once.
func TestAHallThatEndsLetsGo(t *testing.T) {
	h, _, c := inPods(t)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	h.Run(ctx)
	if _, err := New(c); err != nil {
		t.Error(err)
	}
}

// A load that comes late, after another or after rounds, does nothing.
func TestALoadThatComesLate(t *testing.T) {
	h, pods, c := inPods(t)
	p := NewPod(c)
	whom := podapi.For{Of: "x", Hall: "y", Pod: "p1", Load: 3}
	part, err := pods[0].pod.Part()
	if err != nil {
		t.Fatal(err)
	}
	first := podapi.Load{For: whom, Plant: h.pods.plant, Parts: h.pods.parts, Part: part.Part}
	if err := p.Load(first); err != nil {
		t.Fatal(err)
	}
	was := p.run
	if err := p.Load(first); err != nil || p.run != was {
		t.Errorf("the same load again made it anew: %v", err)
	}
	first.Load = 2
	wantWord(t, "an older one", p.Load(first), OtherPart)
	whom.Load = 2
	wantWord(t, "a message by an older one", p.Hears(podapi.Hears{For: whom}), OtherPart)
}

// What is done between two steps is done at the instant that it says, and the plant has come to that.
func TestActsAndSnapshotsAreOfOneInstant(t *testing.T) {
	h, base := freeAt(t)
	from := h.Now()
	if err := h.Scale(1000); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Later(from.Add(95*time.Second), off()); err != nil {
		t.Fatal(err)
	}
	base.Advance(90 * time.Millisecond)
	at, err := h.Do(plantapi.Act{Do: "feed/off", Of: "a"})
	if v := h.View(); err != nil || !at.Equal(from.Add(90*time.Second)) || !v.At.Equal(at) || v.Model.Seconds(v.State) != 90 {
		t.Errorf("done at %v, and the plant is at %v: %v", at.Sub(from), v.At.Sub(from), err)
	}
	base.Advance(2 * time.Millisecond)
	taken, err := h.Snapshot()
	if err != nil || !taken.At.Equal(from.Add(92*time.Second)) || !h.View().At.Equal(taken.At) {
		t.Errorf("taken at %v of a plant at %v: %v", taken.At.Sub(from), h.View().At.Sub(from), err)
	}
	if at, err = h.Restore(taken.Snapshot); err != nil || waits(t, h)[0].Due.Sub(at) != 3*time.Second {
		t.Errorf("what had 3 s left has %v: %v", waits(t, h)[0].Due.Sub(at), err)
	}
}

// Each reason that begins and ends is a change both times, and is told as one that was.
func TestReasonsAreToldBothTimes(t *testing.T) {
	h, base := hostOf(t, tiny, true)
	ctx, cancel := context.WithCancel(t.Context())
	h.parent = drivenParent(base)
	over := make(chan struct{})
	go func() { defer close(over); h.Run(ctx) }()
	t.Cleanup(func() { cancel(); <-over })
	if err := base.BlockUntil(1, 10*time.Second); err != nil {
		t.Fatal(err)
	}
	base.Advance(10 * time.Second)
	c := next(t, h, 0)[0]
	if c.Kind != NoParent || c.Key != plantapi.On || h.Status().Valid {
		t.Errorf("%+v, %+v", c, h.Status())
	}
	steps(t, h, 1)
	c = next(t, h, 1)[0]
	if st := h.Status(); c.Kind != NoParent || c.Key != plantapi.Off || !st.Valid ||
		!slices.Equal(st.WhyBefore, []string{NoParent}) {
		t.Errorf("%+v, %+v", c, st)
	}
}

// The parent is not missed while it waits for the answer to its own step.
func TestAParentThatWaitsIsNotMissed(t *testing.T) {
	h, pods, c := inPods(t)
	h.parent = drivenParent(c.Base.(*clock.Driven))
	pods[0].enters, pods[0].hangs = make(chan struct{}, 9), make(chan struct{})
	ended := make(chan error, 1)
	go func() {
		_, err := h.Step(plantapi.Step{Number: 1, Seconds: 1})
		ended <- err
	}()
	<-pods[0].enters
	c.Base.(*clock.Driven).Advance(time.Minute)
	if st := h.Status(); !st.Valid {
		t.Errorf("status %+v", st)
	}
	close(pods[0].hangs)
	if err := <-ended; err != nil {
		t.Error(err)
	}
}

// What is told of a pod that is lost says of which instant it is.
func TestWhatIsOldSaysSo(t *testing.T) {
	h, pods, _ := inPods(t)
	steps(t, h, 2)
	seen := h.View().At
	steps(t, h, 2)
	pods[0].away = true
	steps(t, h, 1)
	p, err := h.Plant()
	if err != nil || len(p.Old) != 1 || p.Old[0].Pod != "p1" || !p.Old[0].At.Equal(seen) ||
		!slices.Contains(p.Old[0].Things, "device r1/n1") || slices.Contains(p.Old[0].Things, "device r2/n1") ||
		!slices.Contains(p.Old[0].Things, "aisle hall/c1") {
		t.Errorf("old is %+v, seen last at %v: %v", p.Old, seen, err)
	}
	pods[0].away = false
	look(h, t.Context())
	if p, err = h.Plant(); err != nil || len(p.Old) != 0 {
		t.Errorf("once it is back: %+v: %v", p.Old, err)
	}
}

// A load that takes a pod back says so, and one that drops an act that waited too.
func TestALoadTellsWhatItEnds(t *testing.T) {
	h, pods, _ := inPods(t)
	id, err := h.Later(h.Now().Add(time.Hour), load("r1/n1", 0.5))
	if err != nil {
		t.Fatal(err)
	}
	pods[0].away = true
	steps(t, h, 1)
	pods[0].away = false
	if _, err := h.Load(*spec(t, podded), false); err != nil || !h.Status().Valid || len(waits(t, h)) != 1 {
		t.Fatalf("%+v: %v", h.Status(), err)
	}
	if !has(t, h, plantapi.Change{Kind: plantapi.ChangePodBack, Of: "p1"}) {
		t.Errorf("changes %v", kinds(h))
	}
	if _, err := h.Load(*spec(t, tiny), true); err != nil {
		t.Fatal(err)
	}
	if !has(t, h, plantapi.Change{Kind: plantapi.ChangeRefused, ActID: id, Reason: "invalid"}) {
		t.Errorf("changes %+v", changesOf(t, h))
	}
}

// A pod that is lost is told as lost once, however often a load tries it.
func TestALoadThatALostPodDoesNotTake(t *testing.T) {
	h, pods, _ := inPods(t)
	pods[0].away = true
	steps(t, h, 1)
	for range 2 {
		_, err := h.Load(*spec(t, podded), false)
		wantWord(t, "a load", err, PodLost)
	}
	if got := slices.DeleteFunc(kinds(h), func(kind string) bool { return kind != plantapi.ChangePodLost+" p1" }); len(got) != 1 {
		t.Errorf("changes %v", kinds(h))
	}
	pods[0].away = false
	look(h, t.Context())
	pods[0].away = true
	look(h, t.Context())
	if got := slices.DeleteFunc(kinds(h), func(kind string) bool { return kind != plantapi.ChangePodLost+" p1" }); len(got) != 2 {
		t.Errorf("lost once more: changes %v", kinds(h))
	}
}

// An act that waits for what is in a pod that is lost is done once that is back. One that changes nothing is told as done too.
func TestActsThatWaitForAPodThatIsLost(t *testing.T) {
	h, pods, _ := inPods(t)
	var ids [3]int
	for i, a := range []plantapi.Act{load("r1/n1", 0.5), load("r1/n1", 0.25), {Do: "feed/on", Of: "b"}} {
		var err error
		if ids[i], err = h.Later(h.Now().Add(2*time.Second), a); err != nil {
			t.Fatal(err)
		}
	}
	steps(t, h, 1)
	pods[0].away = true
	steps(t, h, 2)
	if !has(t, h, plantapi.Change{Kind: plantapi.ChangeAct, Key: "feed/on", Of: "b", ActID: ids[2]}) || len(waits(t, h)) != 2 {
		t.Errorf("changes %+v, and %d wait", changesOf(t, h), len(waits(t, h)))
	}
	pods[0].away = false
	look(h, t.Context())
	steps(t, h, 1)
	if got := h.View().State.Devices[0].Loads[0]; got != 0.25 || len(waits(t, h)) != 0 ||
		!has(t, h, plantapi.Change{Kind: plantapi.ChangeAct, Key: "load", Of: "r1/n1", ActID: ids[1]}) {
		t.Errorf("its load is %v, changes %+v", got, changesOf(t, h))
	}
}

// What was told holds over a load, also if no step came between.
func TestALoadKeepsWhatWasTold(t *testing.T) {
	h, base := hostOf(t, two, false)
	if err := h.Tell(map[string]edgeapi.Out{"x": draws(5000)}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Load(*spec(t, two), false); err != nil {
		t.Fatal(err)
	}
	base.Advance(time.Second)
	h.pace()
	if got := watts(t, h, "x"); got != 5000 {
		t.Errorf("told 5000 W it draws %v", got)
	}
}

// The status waits for nobody, also not between two pods that come back.
func TestTheStatusWaitsForNobody(t *testing.T) {
	h, pods, _ := inPods(t)
	pods[0].away, pods[1].away = true, true
	steps(t, h, 1)
	pods[0].away, pods[1].away = false, false
	h.mu.Lock()
	h.pods.takeBack(t.Context(), 0, h.pods.all[0])
	got := make(chan plantapi.Status, 1)
	go func() { got <- h.Status() }()
	select {
	case st := <-got:
		if !slices.Equal(st.LostPods, []string{"p2"}) || !slices.Equal(st.Why, []string{PodLost}) {
			t.Errorf("status %+v", st)
		}
	case <-time.After(10 * time.Second):
		t.Error("it waits")
	}
	h.mu.Unlock()
}

// What would refuse a restore refuses a check.
func TestACheckWithoutAPod(t *testing.T) {
	h, pods, _ := inPods(t)
	taken, err := h.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	pods[0].away = true
	steps(t, h, 1)
	wantWord(t, "a check", h.Check(taken.Snapshot), PodLost)
}

// hung answers nothing until who asks gives up.
type hung struct {
	*beside
	enters chan struct{}
}

func (p hung) Round(ctx context.Context, _ podapi.Round) (podapi.Answer, error) {
	p.enters <- struct{}{}
	<-ctx.Done()
	return podapi.Answer{}, ctx.Err()
}

// A hall that is to end does not wait for a pod that hangs.
func TestAHallEndsWhileAPodHangs(t *testing.T) {
	h, pods, _ := inPods(t)
	h.c.PodTimeout = time.Hour
	entered := make(chan struct{}, 9)
	h.pods.all[0].at = hung{pods[0], entered}
	ctx, cancel := context.WithCancel(t.Context())
	over, ended := make(chan struct{}), make(chan error, 1)
	go func() { defer close(over); h.Run(ctx) }()
	go func() {
		_, err := h.Step(plantapi.Step{Number: 1, Seconds: 1})
		ended <- err
	}()
	<-entered
	cancel()
	<-over
	<-ended
}

// A pod that goes on alone says how fast.
func TestAPodAloneSaysHowFastItGoes(t *testing.T) {
	_, pods, c := cut(t, podded, false)
	p := pods[0].pod
	if err := p.Hears(podapi.Hears{For: p.of, Scale: 5}); err != nil {
		t.Fatal(err)
	}
	c.Base.(*clock.Driven).Advance(c.ParentTimeout)
	p.alone()
	if st := p.Status(); st.Valid || st.Scale != 5 {
		t.Errorf("status %+v", st)
	}
}

// A pod that a newly loaded plant has no use for is told that its hall is over for it, also if that load comes to nothing.
func TestAPodThatIsNotUsedIsLetGo(t *testing.T) {
	onlyFirst := strings.Replace(podded, "  p2: {aisle: hall/c2, of: [r2]}\n", "", 1)
	h, pods, _ := inPods(t)
	steps(t, h, 1)
	one := &heardOver{beside: pods[1]}
	h.pods.all[1].at, h.c.Pods["p2"] = one, one
	h.tells()
	if _, err := h.Load(*spec(t, onlyFirst), true); err != nil {
		t.Fatal(err)
	}
	if one.over != 1 {
		t.Errorf("a pod that is no more used heard %d times that it is over", one.over)
	}
	pods[0].away = true
	if _, err := h.Load(*spec(t, podded), true); err == nil {
		t.Fatal("a load with a pod that is away was done")
	}
	if one.over != 2 {
		t.Errorf("a pod of a load that came to nothing heard %d times that it is over", one.over)
	}
}

// heardOver counts how often a pod hears that its hall is over.
type heardOver struct {
	*beside
	over int
}

func (p *heardOver) Hears(ctx context.Context, h podapi.Hears) error {
	if h.Over {
		p.over++
	}
	return p.beside.Hears(ctx, h)
}
