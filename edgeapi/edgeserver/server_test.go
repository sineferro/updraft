// SPDX-License-Identifier: Apache-2.0

package edgeserver_test

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/sineferro/libhootl/api/operator"
	"github.com/sineferro/libhootl/clock"
	"github.com/sineferro/libhootl/testing/reference"

	"github.com/sineferro/updraft/edgeapi"
	"github.com/sineferro/updraft/edgeapi/edgeserver"
	"github.com/sineferro/updraft/edgeapi/edgetest"
	"github.com/sineferro/updraft/edgeapi/fake"
)

// behind is the fake as a Device, so that only the rules of the server are tried.
type behind struct {
	fake   *fake.Device
	number uint64 // of the fake's own numbering, which the server's does not reach
	linked []string
	fails  error
}

func (b *behind) Edge() edgeapi.Edge {
	of, err := b.fake.Edge(context.Background())
	if err != nil {
		panic(err)
	}
	of.Driver, of.Number, of.Heard = "", 0, ""
	return of
}

func (b *behind) Step(ctx context.Context, in edgeapi.Step) (edgeapi.Stepped, error) {
	if b.fails != nil {
		return edgeapi.Stepped{}, b.fails
	}
	b.number++
	in.Driver, in.Number = "server", b.number
	return b.fake.Step(ctx, in)
}

func (b *behind) Linked(driver string) { b.linked = append(b.linked, driver) }

type served struct {
	*edgeapi.Client
	url   string
	clock *clock.Driven
}

func (s served) Silence(passed time.Duration) { s.clock.Advance(passed) }

func serve(t testing.TB, d edgeserver.Device) served {
	c := clock.NewDriven(time.Unix(0, 0))
	server := edgeserver.New(edgeserver.Config{Device: d, Clock: c})
	t.Cleanup(server.Close)
	web := httptest.NewServer(server.Handler(operator.Tokens{Admin: func() string { return "t" }}))
	t.Cleanup(web.Close)
	client, err := edgeapi.Dial(web.URL, func() string { return "t" }, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(client.Close)
	return served{client, web.URL, c}
}

func device(t testing.TB, driven bool) *behind {
	f := fake.New(driven)
	t.Cleanup(f.Close)
	return &behind{fake: f}
}

func TestTheServerKeepsTheContract(t *testing.T) {
	for name, driven := range map[string]bool{"driven": true, "free": false} {
		t.Run(name, func(t *testing.T) {
			skipped := edgetest.Run(t, func(t testing.TB) edgetest.Server { return serve(t, device(t, driven)) })
			if len(skipped) != 0 {
				t.Errorf("left out %q", skipped)
			}
		})
	}
}

func step(number uint64) edgeapi.Step {
	return edgeapi.Step{Driver: "p", Number: number, Seconds: 1, Power: []bool{true, true},
		In: edgeapi.In{Air: edgeapi.Air{Temperature: 20, Sensor: 20}, Coolant: []edgeapi.Coolant{{Temperature: 30}}}}
}

func word(err error) string {
	if no, is := errors.AsType[*edgeapi.Refusal](err); is {
		return no.Reason
	}
	return ""
}

// A machine that has no edge says so on every call but the one that lets go.
func TestAMachineWithoutAnEdge(t *testing.T) {
	s := serve(t, nil)
	if _, err := s.Edge(t.Context()); word(err) != edgeapi.NoEdge {
		t.Errorf("edge: %v", err)
	}
	if _, err := s.Step(t.Context(), step(1)); word(err) != edgeapi.NoEdge {
		t.Errorf("step: %v", err)
	}
}

// The device hears who drives it. Its failure is not told, and takes no seat.
func TestTheDeviceHearsOfItsDriver(t *testing.T) {
	d := device(t, true)
	s := serve(t, d)
	d.fails = errors.New("a secret of the device")
	_, err := s.Step(t.Context(), step(1))
	if no, is := errors.AsType[*edgeapi.Refusal](err); !is || no.Status != 500 || strings.Contains(no.Detail, "secret") {
		t.Errorf("a broken device: %v", err)
	}
	d.fails = edgeapi.Refuse(edgeapi.NoEdge, "")
	if _, err := s.Step(t.Context(), step(1)); word(err) != edgeapi.NoEdge {
		t.Errorf("a refusal of the device: %v", err)
	}
	d.fails = nil
	if _, err := s.Step(t.Context(), step(1)); err != nil {
		t.Fatal(err)
	}
	if err := s.Leave(t.Context(), "p"); err != nil {
		t.Fatal(err)
	}
	if want := []string{"p", "", "p", "", "p", ""}; !slices.Equal(d.linked, want) {
		t.Errorf("linked was told %q", d.linked)
	}
}

func post(ctx context.Context, t testing.TB, url, body string) (int, string) {
	r, err := http.NewRequestWithContext(ctx, http.MethodPost, url+"/v0/edge/step", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	r.Header.Set("Authorization", "Bearer t")
	r.Header.Set("Content-Type", "application/json")
	got, err := http.DefaultClient.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	defer got.Body.Close()
	b, err := io.ReadAll(got.Body)
	if err != nil {
		t.Fatal(err)
	}
	return got.StatusCode, string(b)
}

const good = `{"driver":"p","number":1,"seconds":1,"power":[true,true],` +
	`"air":{"temperature":20,"sensor":20,"told":false,"flow":0},"coolant":[{"temperature":30,"told":false,"flow":0}]}`

// A body is closed and bounded, and what is wrong in it is named by its place.
func TestABodyIsRefusedAtItsPlace(t *testing.T) {
	s := serve(t, device(t, true))
	for body, place := range map[string]string{
		strings.Replace(good, `"seconds":1`, `"seconds":1,"more":2`, 1):                    "member",
		strings.Replace(good, `"sensor":20`, `"sensor":1e999`, 1):                          "",
		strings.Replace(good, `"sensor":20`, `"sensor":5000`, 1):                           "air.sensor",
		strings.Replace(good, `[{"temperature":30,"told":false,"flow":0}]`, `[]`, 1):       "coolant",
		`{"driver":"` + strings.Repeat("x", edgeapi.MaxBody) + `","number":1}`:             "",
		strings.Replace(good, `"driver":"p"`, `"driver":"`+strings.Repeat("x", 65)+`"`, 1): "driver",
	} {
		status, answer := post(t.Context(), t, s.url, body)
		if status != http.StatusBadRequest && status != http.StatusRequestEntityTooLarge || !strings.Contains(answer, place) {
			t.Errorf("%.80s: %d %s", body, status, answer)
		}
	}
	if status, answer := post(t.Context(), t, s.url, good); status != http.StatusOK {
		t.Errorf("the good one: %d %s", status, answer)
	}
}

func FuzzStep(f *testing.F) {
	f.Add(good)
	f.Add(strings.Replace(good, `"number":1`, `"number":18446744073709551615`, 1))
	f.Add(`{"air":{"layers":[{"share":1}]}}`)
	f.Fuzz(func(t *testing.T, body string) {
		d := fake.New(true)
		defer d.Close()
		server := edgeserver.New(edgeserver.Config{Device: &behind{fake: d}})
		defer server.Close()
		r := httptest.NewRequest(http.MethodPost, "/v0/edge/step", strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer t")
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		server.Handler(operator.Tokens{Admin: func() string { return "t" }}).ServeHTTP(w, r)
		if w.Code >= 500 {
			t.Errorf("%d %s for %q", w.Code, w.Body, body)
		}
	})
}

// What the server adds to the calls of a program is in the reference.
func TestReference(t *testing.T) {
	server := edgeserver.New(edgeserver.Config{})
	defer server.Close()
	b, err := json.Marshal(server.Document(), json.Deterministic(true), jsontext.WithIndent("  "))
	if err != nil {
		t.Fatal(err)
	}
	reference.Matches(t, "edge-api.json", string(b)+"\n")
}
