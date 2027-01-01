// SPDX-License-Identifier: Apache-2.0

package api_test

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/sineferro/libhootl/clock"
	"github.com/sineferro/roost/format/plantfile"

	"github.com/sineferro/updraft/internal/api"
	"github.com/sineferro/updraft/internal/host"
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

// served is a server with what the suite needs from beside its API.
type served struct {
	*plantapi.Client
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

// serve gives a server with a client of its own.
func serve(t *testing.T, p *plantfile.Plant, driven bool) planttest.Server {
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
	h, err := host.New(c)
	if err != nil {
		t.Fatal(err)
	}
	return served{at(t, api.Handler(h, quiet(), "all"), h.Run), base,
		func(t *testing.T) planttest.Server { return serve(t, p, driven) }}
}

func TestConformance(t *testing.T) {
	if skipped := planttest.Run(t, serve); len(skipped) != 0 {
		t.Errorf("the server refused what it has: %v", skipped)
	}
}
