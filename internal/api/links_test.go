// SPDX-License-Identifier: Apache-2.0

package api

import (
	"bytes"
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sineferro/libhootl/api/client"
	"github.com/sineferro/libhootl/api/operator"
	"github.com/sineferro/libhootl/clock"

	"github.com/sineferro/updraft/edgeapi"
	"github.com/sineferro/updraft/internal/host"
	"github.com/sineferro/updraft/internal/link"
	"github.com/sineferro/updraft/plantapi"
)

// answers is a device of one cord that draws 50 W, until it is gone.
type answers struct{ gone atomic.Bool }

func (d *answers) Edge(context.Context) (edgeapi.Edge, error) {
	return edgeapi.Edge{Mode: edgeapi.Driven, Cords: []string{""}}, nil
}

func (d *answers) Step(_ context.Context, s edgeapi.Step) (edgeapi.Stepped, error) {
	if d.gone.Load() {
		return edgeapi.Stepped{}, client.ErrNoAnswer
	}
	return edgeapi.Stepped{Number: s.Number, Mode: edgeapi.Driven, Out: edgeapi.Out{Feeds: []float64{50}}}, nil
}

func (d *answers) Leave(context.Context, string) error { return nil }

func TestGraphQLOfALink(t *testing.T) {
	p := spec(t, "apiVersion: updraft/v1\nkind: Plant\nkinds: {devices: {told: {outside: true, cords: 1}}}\n"+
		"feeds: {a: {}}\ndevices: {x: {kind: told, feeds: [a], air: 22}, y: {kind: told, feeds: [a], air: 22}}\n")
	d := &answers{}
	h, err := host.New(host.Config{Plant: p, Base: clock.Real(), Driven: true, Links: map[string]link.Device{"x": d},
		LinkTimeout: 100 * time.Millisecond, Log: slog.New(slog.DiscardHandler)})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	ran := make(chan struct{})
	go func() { defer close(ran); h.Run(ctx) }()
	t.Cleanup(func() { cancel(); <-ran })
	srv := httptest.NewServer(newServer(h, slog.New(slog.DiscardHandler), true).handler(operator.Tokens{
		Admin: func() string { return "all" }}))
	t.Cleanup(srv.Close)
	ask := func() string {
		req, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, srv.URL+"/v0/graphql",
			strings.NewReader(`{"query": "{devices {name asOf watts link {state why at scale}}}"}`))
		req.Header.Set("Authorization", "Bearer all")
		req.Header.Set("Content-Type", "application/json")
		resp, err := srv.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var b bytes.Buffer
		if _, err := b.ReadFrom(resp.Body); err != nil {
			t.Fatal(err)
		}
		return b.String()
	}
	step := func(n uint64) {
		if _, err := h.Step(plantapi.Step{Number: n, Seconds: 1}); err != nil {
			t.Fatal(err)
		}
	}
	step(1)
	if got := ask(); !strings.Contains(got, `"asOf":null,"watts":50,"link":{"state":"linked","why":null,"at":"`) ||
		!strings.Contains(got, `{"name":"y","asOf":null,"watts":0,"link":null}`) {
		t.Errorf("linked: %s", got)
	}
	d.gone.Store(true)
	step(2)
	step(3)
	if got := ask(); !strings.Contains(got, `"watts":50,"link":{"state":"lost","why":"no-answer"`) ||
		strings.Contains(got, `"name":"x","asOf":null`) {
		t.Errorf("lost: %s", got)
	}
}
