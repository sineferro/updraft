// SPDX-License-Identifier: Apache-2.0

package api_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sineferro/libhootl/clock"
	"github.com/sineferro/roost/format/plantfile"

	"github.com/sineferro/updraft/internal/api"
	"github.com/sineferro/updraft/internal/host"
	"github.com/sineferro/updraft/internal/podapi"
	"github.com/sineferro/updraft/plant/fromroost"
	"github.com/sineferro/updraft/plantapi"
	"github.com/sineferro/updraft/plantapi/planttest"
)

func quiet() *slog.Logger { return slog.New(slog.DiscardHandler) }

// runs serves a handler and runs what is behind it, both until the test ends, and gives its address.
func runs(t *testing.T, h http.Handler, run func(context.Context)) string {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); run(ctx) }()
	t.Cleanup(func() { cancel(); <-done })
	return srv.URL
}

func all() string { return "all" }

func at(t *testing.T, h http.Handler, run func(context.Context)) *plantapi.Client {
	t.Helper()
	c, err := plantapi.Dial(runs(t, h, run), all, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.Close)
	return c
}

func podAt(t *testing.T, p *host.Pod) *podapi.Client {
	t.Helper()
	c, err := podapi.Dial(runs(t, api.PodHandler(p, quiet(), "all"), p.Run), all, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.Close)
	return c
}

// served is a server with what the suite needs from beside its API.
type served struct {
	*plantapi.Client
	h     *host.Host
	base  *clock.Scaled
	again func(*testing.T) planttest.Server
}

func (s served) Restart(t *testing.T) planttest.Server { return s.again(t) }

func (s served) Silence() {
	over := s.base.After(time.Minute)
	s.base.SetScale(1000) //nolint:errcheck // it may be as fast
	<-over
	s.base.SetScale(1) //nolint:errcheck // the same
}

func (s served) Ask(ctx context.Context, question string) ([]byte, error) {
	var got struct{ Data json.RawMessage }
	err := asked(ctx, s.h, question, &got)
	return got.Data, err
}

// serve gives a server and its pods, each with a client of its own.
func serve(t *testing.T, p *plantfile.Plant, driven bool, pods []string) planttest.Server {
	t.Helper()
	base := clock.NewScaled(clock.Real())
	c := host.Config{Base: base, Driven: driven, ParentTimeout: time.Minute, Log: quiet()}
	if p != nil {
		b, err := fromroost.Build(p)
		if err != nil {
			t.Fatal(err)
		}
		c.Plant, c.Filled = &b.Plant, b.Filled
	}
	for _, name := range pods {
		if c.Pods == nil {
			c.Pods = map[string]host.PodServer{}
		}
		c.Pods[name] = podAt(t, host.NewPod(c))
	}
	h, err := host.New(c)
	if err != nil {
		t.Fatal(err)
	}
	return served{at(t, api.Handler(h, quiet(), "all"), h.Run), h, base,
		func(t *testing.T) planttest.Server { return serve(t, p, driven, pods) }}
}

// A hall with pods passes for a whole plant.
func TestConformance(t *testing.T) {
	for name, pods := range map[string][]string{"whole": nil, "in pods": {"hall/p1", "hall/p2"}} {
		t.Run(name, func(t *testing.T) {
			skipped := planttest.Run(t, func(t *testing.T, p *plantfile.Plant, driven bool) planttest.Server {
				return serve(t, p, driven, pods)
			})
			if len(skipped) != 0 {
				t.Errorf("the server refused what it has: %v", skipped)
			}
		})
	}
}

// A hall that waits for its plant hands it to its pods once it has it.
func TestPodsOfALoadedPlant(t *testing.T) {
	c := host.Config{Base: clock.Real(), Driven: true, ParentTimeout: time.Minute, Log: quiet(),
		Pods: map[string]host.PodServer{}}
	pods := map[string]*podapi.Client{}
	for _, name := range []string{"hall/p1", "hall/p2"} {
		p := host.NewPod(c)
		pods[name] = podAt(t, p)
		c.Pods[name] = pods[name]
	}
	h, err := host.New(c)
	if err != nil {
		t.Fatal(err)
	}
	r := at(t, api.Handler(h, quiet(), "all"), h.Run)
	if _, err := r.Load(t.Context(), plantapi.Load{Plant: planttest.Plant(t, "suite")}); err != nil {
		t.Fatal(err)
	}
	of, err := pods["hall/p1"].Pod(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	other := of.For
	other.Hall = "other"
	wantNo(t, pods["hall/p1"].Hears(t.Context(), podapi.Hears{For: other}), "other-hall")
	other = of.For
	other.Pod = "hall/p2"
	wantNo(t, pods["hall/p1"].Hears(t.Context(), podapi.Hears{For: other}), "other-part")
	for name, pod := range pods {
		if of, err := pod.Pod(t.Context()); err != nil || of.Pod != name {
			t.Errorf("%s has %q: %v", name, of.Pod, err)
		}
	}
}

func wantNo(t *testing.T, err error, word string) {
	t.Helper()
	if no, is := errors.AsType[*plantapi.Refusal](err); !is || no.Reason != word || no.Status != http.StatusConflict {
		t.Errorf("%v, want %s", err, word)
	}
}

// lent is a pod that can be away.
type lent struct {
	*podapi.Client
	away atomic.Bool
}

func (l *lent) Round(ctx context.Context, r podapi.Round) (podapi.Answer, error) {
	if l.away.Load() {
		return podapi.Answer{}, context.DeadlineExceeded
	}
	return l.Client.Round(ctx, r)
}

// Of a pod that is lost the plant and the graph say that it is, and as of when they have it.
func TestWhatIsOldOverTheAPI(t *testing.T) {
	c := host.Config{Base: clock.Real(), Driven: true, ParentTimeout: time.Minute, Log: quiet()}
	b, err := fromroost.Build(planttest.Plant(t, "suite"))
	if err != nil {
		t.Fatal(err)
	}
	p1 := &lent{Client: podAt(t, host.NewPod(c))}
	c.Plant, c.Filled, c.Pods = &b.Plant, b.Filled, map[string]host.PodServer{"hall/p1": p1}
	h, err := host.New(c)
	if err != nil {
		t.Fatal(err)
	}
	r, before := at(t, api.Handler(h, quiet(), "all"), h.Run), h.Status().Now
	p1.away.Store(true)
	if _, err := r.Step(t.Context(), plantapi.Step{Number: 1, Seconds: 1}); err != nil {
		t.Fatal(err)
	}
	p, err := r.Plant(t.Context())
	if err != nil || !slices.Equal(p.Why, []string{"pod-lost"}) || len(p.Old) != 1 || p.Old[0].Pod != "hall/p1" ||
		!p.Old[0].At.Equal(before) || !slices.Contains(p.Old[0].Things, "device own/n") {
		t.Errorf("why %v, old %+v: %v", p.Why, p.Old, err)
	}
	if st, err := r.Status(t.Context()); err != nil || !slices.Equal(st.LostPods, []string{"hall/p1"}) {
		t.Errorf("status %+v: %v", st, err)
	}
	var got struct {
		Data struct {
			Why     []string
			Old, Is struct{ AsOf *time.Time }
		}
	}
	v := h.View()
	ask(t, h, `{why old: device(name: "own/n") {asOf} is: device(name: "ext/n") {asOf}}`, &got)
	if d := got.Data; !slices.Equal(d.Why, v.Why) || d.Old.AsOf == nil || !d.Old.AsOf.Equal(before) || d.Is.AsOf != nil {
		t.Errorf("the graph has %+v", d)
	}
}

func ask(t *testing.T, h *host.Host, question string, into any) {
	t.Helper()
	if err := asked(t.Context(), h, question, into); err != nil {
		t.Fatal(err)
	}
}

func asked(ctx context.Context, h *host.Host, question string, into any) error {
	body, err := json.Marshal(map[string]string{"query": question})
	if err != nil {
		return err
	}
	r := httptest.NewRequestWithContext(ctx, http.MethodPost, "/v0/graphql", bytes.NewReader(body))
	r.Header.Set("Authorization", "Bearer all")
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	api.Handler(h, quiet(), "all").ServeHTTP(w, r)
	if w.Code != http.StatusOK {
		return fmt.Errorf("%d %s", w.Code, w.Body)
	}
	return json.Unmarshal(w.Body.Bytes(), into)
}
