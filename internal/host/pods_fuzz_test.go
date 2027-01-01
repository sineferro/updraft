// SPDX-License-Identifier: Apache-2.0

package host

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/sineferro/updraft/internal/podapi"
	"github.com/sineferro/updraft/plant"
	"github.com/sineferro/updraft/plantapi"
)

// FuzzWhatAHallSays has a pod hear anything in place of its hall. It refuses or answers, and after any of it a load of its own
// brings it back.
func FuzzWhatAHallSays(f *testing.F) {
	h, pods, c := inPods(f)
	steps(f, h, 1)
	part, err := pods[0].pod.Part()
	if err != nil {
		f.Fatal(err)
	}
	begin := []byte(`{"seconds":1,"steps":1,"into":0,"live":[true],"coolant":[]}`)
	reply := []byte(`{"floorPush":20,"floor":22,"room":30,"took":100}`)
	f.Add(begin, reply, reply, part.Part)
	f.Add(begin, []byte(`{"floorPush":1e300,"shared":[{}]}`), []byte(`null`), part.Part)
	f.Add([]byte(`{"seconds":1e9,"steps":1,"live":[false],"coolant":[]}`), reply, []byte(`{"took":-1e308}`), part.Part)
	f.Add([]byte(`{"seconds":1,"live":[],"caps":[1],"told":{"r1/n1":{}}}`), []byte(`[`), reply, []byte(`{"state":{}}`))
	sent := asJSON(f, podded)
	f.Fuzz(func(t *testing.T, begin, reply, end, of []byte) {
		p := NewPod(c)
		whom := podapi.For{Of: "x", Hall: "y", Pod: "p1", Load: 1}
		load := podapi.Load{For: whom, Plant: sent, Parts: []string{"p1", "p2"}, Part: part.Part}
		if err := p.Load(load); err != nil {
			t.Fatal(err)
		}
		for _, say := range []podapi.Round{{Do: podapi.Begin, Said: begin}, {Do: podapi.Reply, Said: reply},
			{Do: podapi.End, Said: end}, {Do: podapi.Begin, Said: begin}} {
			say.For, say.Number = whom, p.Status().Step+1
			a, err := p.Round(say)
			if _, is := errors.AsType[*Refused](err); err != nil && !is {
				t.Errorf("%s: %v", say.Do, err)
			} else if err == nil && !json.Valid(a.Said) {
				t.Errorf("%s is answered with %q", say.Do, a.Said)
			}
		}
		load.Load, load.Part = 2, of
		if err := p.Load(load); err == nil {
			if _, err := p.Part(); err != nil {
				t.Error(err)
			}
		}
		load.Load, load.Part = 3, part.Part
		if err := p.Load(load); err != nil {
			t.Error(err)
		}
	})
}

// liar answers a round with anything.
type liar struct {
	*beside
	do   string
	said []byte
}

func (l *liar) Round(ctx context.Context, r podapi.Round) (podapi.Answer, error) {
	a, err := l.beside.Round(ctx, r)
	if l.do == r.Do {
		a.Said = l.said
	}
	return a, err
}

// FuzzWhatAPodAnswers has a hall hear anything from a pod. Its step is done or refused, and it goes on once the pod is sane.
func FuzzWhatAPodAnswers(f *testing.F) {
	add := func(do, said string) { f.Add(do, []byte(said)) }
	add(podapi.Begin, `{"drawn":[500],"turns":-1,"air":{"port":{"supplied":1,"opening":1,"push":3},"branches":[]}}`)
	add(podapi.Begin, `{"drawn":[1e308],"swings":[[1]],"turns":1e-300,"air":{"port":{"inner":1e300},"branches":[]}}`)
	add(podapi.Reply, `{"port":{"supplied":1e200,"opening":1e200,"push":-1e200,"out":-4,"above":1e308},"branches":[]}`)
	add(podapi.End, `{"air":{"port":{},"branches":[]},"events":[{"at":1,"what":"x","of":"y"}]}`)
	add(podapi.End, `{"outside":[{}],"capping":[{}]}`)
	f.Fuzz(func(t *testing.T, do string, said []byte) {
		var r plant.Report
		if do == podapi.Begin && json.Unmarshal(said, &r) == nil &&
			(r.Turns >= 0 && r.Turns < 0.01 || r.Goes >= 0 && r.Goes < 0.01) {
			t.Skip("it has the hall end a step there, again and again, as it is to")
		}
		h, pods, _ := inPods(t)
		lies := &liar{pods[0], do, said}
		h.pods.all[0].at = lies
		for range 2 {
			_, err := h.Step(plantapi.Step{Number: h.Status().Step + 1, Seconds: 1})
			if _, is := errors.AsType[*Refused](err); err != nil && !is {
				t.Errorf("%v", err)
			}
		}
		if _, err := json.Marshal(h.View().State); err != nil {
			t.Errorf("what it has is not for JSON: %v", err)
		}
	})
}
