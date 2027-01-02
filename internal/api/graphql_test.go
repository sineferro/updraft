// SPDX-License-Identifier: Apache-2.0

package api

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/sineferro/libhootl/api/gqlcall"
	"github.com/sineferro/libhootl/api/operator"
	"github.com/sineferro/libhootl/clock"
	"github.com/sineferro/roost/format/roostdir"

	"github.com/sineferro/updraft/internal/host"
	"github.com/sineferro/updraft/plant"
	"github.com/sineferro/updraft/plant/fromroost"
	"github.com/sineferro/updraft/plantapi"
)

type answerOf struct {
	Data       map[string]any
	Extensions struct {
		Run string
		Seq uint64
	}
	Reason string
	Errors []struct{ Message string }
}

// serving is the API of a plant, and asks a question of it.
func serving(t *testing.T, p *plant.Plant, asks bool) (*host.Host, func(method, query string) (int, answerOf)) {
	t.Helper()
	h, err := host.New(host.Config{Plant: p, Base: clock.Real(), Driven: true, Log: slog.New(slog.DiscardHandler)})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(newServer(h, slog.New(slog.DiscardHandler), asks).handler(operator.Tokens{
		Admin: func() string { return "all" }, Readers: func() []string { return []string{readers} }}))
	t.Cleanup(srv.Close)
	return h, func(method, query string) (int, answerOf) {
		t.Helper()
		body, _ := json.Marshal(map[string]string{"query": query})
		at, sent := srv.URL+gqlcall.Path, io.Reader(strings.NewReader(string(body)))
		if method == http.MethodGet {
			at, sent = at+"?query="+url.QueryEscape(query), nil
		}
		req, _ := http.NewRequestWithContext(t.Context(), method, at, sent)
		req.Header.Set("Authorization", "Bearer "+readers)
		req.Header.Set("Content-Type", "application/json")
		resp, err := srv.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var got answerOf
		if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
			t.Fatal(err)
		}
		return resp.StatusCode, got
	}
}

func wantData(t *testing.T, got map[string]any, want string) {
	t.Helper()
	var w map[string]any
	if err := json.Unmarshal([]byte(want), &w); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, w) {
		b, _ := json.Marshal(got)
		t.Errorf("got %s, want %s", b, want)
	}
}

// example is the plant of that name among the examples, as the service takes it.
func example(t *testing.T, name string) *plant.Plant {
	t.Helper()
	r, err := roostdir.Open("../../examples/roost")
	if err != nil {
		t.Fatal(err)
	}
	resolved, err := r.Plant(name, nil)
	if err != nil {
		t.Fatal(err)
	}
	built, err := fromroost.Build(resolved)
	if err != nil {
		t.Fatal(err)
	}
	return &built.Plant
}

func TestGraphQL(t *testing.T) {
	h, ask := serving(t, spec(t, small), true)
	for _, method := range []string{http.MethodPost, http.MethodGet} {
		status, got := ask(method, `{feed(name: "a") {on {name} devices {name feeds {name devices {name}}}}
			none: feed(name: "x") {name}}`)
		if status != 200 || got.Extensions.Run != h.Status().Run || got.Extensions.Seq != 0 {
			t.Fatalf("%s: %d %+v", method, status, got)
		}
		wantData(t, got.Data, `{"feed":{"on":null,"devices":[{"name":"own","feeds":[{"name":"a","devices":[{"name":"own"}]}]}]},`+
			`"none":null}`)
	}
	// The numbers are those of now, with the number of the last change.
	if _, err := h.Do(feedOff); err != nil {
		t.Fatal(err)
	}
	_, got := ask(http.MethodPost, `{feed(name: "a") {off}}`)
	wantData(t, got.Data, `{"feed":{"off":true}}`)
	if got.Extensions.Seq != 1 {
		t.Errorf("seq %d", got.Extensions.Seq)
	}
	for query, want := range map[string]string{
		`{nothing}`:    "bad-question",
		`mutation {x}`: "bad-question",
		`{` + strings.Repeat("feeds{devices{", 9) + "name" + strings.Repeat("}", 18) + `}`: "too-deep",
		`{` + strings.Repeat("a: feeds{devices{feeds{devices{name}}}} ", 300) + `}`:        "too-much",
	} {
		status, got := ask(http.MethodPost, query)
		if status != 400 || got.Reason != want || len(got.Errors) == 0 {
			t.Errorf("%.40s: %d %+v, want %s", query, status, got, want)
		}
	}
	_, off := serving(t, spec(t, small), false)
	status, got := off(http.MethodPost, `{feeds {name}}`)
	if status != 404 || got.Reason != "graphql-off" || len(got.Errors) != 1 {
		t.Errorf("off: %d %+v", status, got)
	}
}

func TestGraphQLByGet(t *testing.T) {
	h, _ := serving(t, spec(t, small), true)
	s := newServer(h, slog.New(slog.DiscardHandler), true)
	srv := httptest.NewServer(s.handler(operator.Tokens{Admin: func() string { return "all" }}))
	t.Cleanup(srv.Close)
	const two = `query one($of: String!) {feed(name: $of) {name}} query other {feeds {name}}`
	for variables, c := range map[string]struct {
		status int
		data   string
		reason string
	}{`{"of": "b"}`: {200, `{"feed":{"name":"b"}}`, ""}, `{`: {400, "", "bad-body"}} {
		q := url.Values{"query": {two}, "operationName": {"one"}, "variables": {variables}}
		req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, srv.URL+gqlcall.Path+"?"+q.Encode(), nil)
		req.Header.Set("Authorization", "Bearer all")
		resp, err := srv.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		var got struct {
			Data   json.RawMessage
			Reason string
		}
		err = json.NewDecoder(resp.Body).Decode(&got)
		resp.Body.Close()
		if err != nil || resp.StatusCode != c.status || got.Reason != c.reason || string(got.Data) != c.data {
			t.Errorf("%s: %d %s, %v", variables, resp.StatusCode, got.Data, err)
		}
	}
}

// Every kind of edge leads there and back.
func TestGraphQLEdges(t *testing.T) {
	_, ask := serving(t, example(t, "hall"), true)
	_, got := ask(http.MethodPost, `{
		rack(name: "row4-1") {room {name} cold {name contained room {name}} hot {name hot} doorLoop {name} doorFeed {name}}
		aisle(name: "hall/cold-3") {breathing {name cold {name}} blowing {name}}
		airHandler(name: "hall/unit-2") {room {name} feed {name airHandlers {name} pumps {number loop {name}}} loop {name}}
		loop(name: "plates") {pumps {number feed {name}} devices {name loops {name}} cooledBy {name} cools {name} doors {name}}
		doors: loop(name: "chilled") {doors {name doorLoop {name}}}
		device(name: "liquid/t1") {rack {name devices {name}} room {name} feeds {name}}}`)
	at := func(path ...any) any {
		var v any = got.Data
		for _, p := range path {
			switch p := p.(type) {
			case string:
				v = v.(map[string]any)[p]
			case int:
				v = v.([]any)[p]
			}
		}
		return v
	}
	for _, c := range []struct {
		got, want any
	}{
		{at("rack", "room", "name"), "hall"}, {at("rack", "cold", "name"), "hall/cold-3"},
		{at("rack", "cold", "contained"), true}, {at("rack", "cold", "room", "name"), "hall"},
		{at("rack", "hot", "name"), "hall/row4/rear"}, {at("rack", "hot", "hot"), true},
		{at("rack", "doorLoop", "name"), "chilled"}, {at("rack", "doorFeed"), nil},
		{at("aisle", "breathing", 0, "name"), "row3-1"}, {at("aisle", "breathing", 0, "cold", "name"), "hall/cold-3"},
		{len(at("aisle", "breathing").([]any)), 8}, {len(at("aisle", "blowing").([]any)), 0},
		{at("airHandler", "room", "name"), "hall"}, {at("airHandler", "feed", "name"), "cooling"},
		{at("airHandler", "loop"), nil},
		{len(at("airHandler", "feed", "airHandlers").([]any)), 3}, {len(at("airHandler", "feed", "pumps").([]any)), 4},
		{at("airHandler", "feed", "pumps", 0, "loop", "name"), "chilled"},
		{at("loop", "pumps", 1, "number"), 2.0}, {at("loop", "pumps", 1, "feed", "name"), "cooling"},
		{at("loop", "devices", 0, "name"), "liquid/t1"}, {at("loop", "devices", 0, "loops", 0, "name"), "plates"},
		{at("loop", "cooledBy"), nil}, {len(at("doors", "doors").([]any)), 12},
		{at("doors", "doors", 0, "doorLoop", "name"), "chilled"},
		{at("device", "rack", "name"), "liquid"}, {len(at("device", "rack", "devices").([]any)), 8},
		{at("device", "feeds", 1, "name"), "b"},
	} {
		if c.got != c.want {
			t.Errorf("got %v, want %v", c.got, c.want)
		}
	}
}

// An aisle says in a question why it stands open, as the status does.
func TestGraphQLAnOpenAisle(t *testing.T) {
	h, ask := serving(t, example(t, "hall"), true)
	said := func() string {
		t.Helper()
		_, got := ask(http.MethodPost, `{hot: aisle(name: "hall/hot-5") {opened {by pressure}}
			cold: aisle(name: "hall/cold-3") {opened {by pressure}}}`)
		text, err := json.Marshal(got.Data)
		if err != nil || len(got.Errors) != 0 {
			t.Fatal(err, got.Errors)
		}
		return string(text)
	}
	if got, want := said(), `{"cold":{"opened":null},"hot":{"opened":null}}`; got != want {
		t.Errorf("shut they say %s", got)
	}
	if _, err := h.Do(plantapi.Act{Do: "aisle/open", Of: "hall/cold-3"}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Do(plantapi.Act{Do: "fan/speed", Of: "row{5..6}-{1..4}/n{1..8}", To: new(1.0)}); err != nil {
		t.Fatal(err)
	}
	for range 5 {
		if _, err := h.Step(plantapi.Step{Number: h.Status().Step + 1, Seconds: 1}); err != nil {
			t.Fatal(err)
		}
	}
	var got struct {
		Hot, Cold struct{ Opened plant.Opening }
	}
	if err := json.Unmarshal([]byte(said()), &got); err != nil {
		t.Fatal(err)
	}
	if got.Cold.Opened != (plant.Opening{By: "act"}) || got.Hot.Opened.By != "burst" || !(got.Hot.Opened.Pressure > 4) {
		t.Errorf("they say %+v", got)
	}
}

// Every field of the schema has a value that can be given, on the plants that have one of each kind.
func TestGraphQLAllFields(t *testing.T) {
	for _, name := range []string{"chain", "generator", "gpu", "pdus", "power"} {
		_, ask := serving(t, example(t, name), true)
		status, got := ask(http.MethodPost, everything)
		if status != 200 || len(got.Errors) != 0 {
			t.Errorf("%s: %d %s %v", name, status, got.Reason, got.Errors)
		}
	}
}

const everything = `{
	rooms {name temperature floorPressure ceilingPressure layers {number from to temperature}
		flows {from to kind layer flow temperature}
		probes {name at side ru reads temperature pressure flow}
		aisles {name opened {by pressure} layers {number from to temperature}} airHandlers {name flow supply return watts speed}
		racks {name behind out door drop leaks layers {number inlet takes hotShare behind out gives}} devices {name}}
	probes {name at side ru reads temperature pressure flow}
	aisles: rooms {aisles {hot temperature pressure}}
	feeds {name live watts off on {name} other {name} feeds {name} doors {name}
		chillers {number runs live feed {name} loop {name}}
		breaker {open load opensEarly opensLate} ups {gives} generator {runs} pdu {name}}
	devices {name live watts inlet outlet speed backwards room {name} rack {name} link {state why at scale}}
	pdus {name feed {name pdu {name}} outlets {number on live watts of pdu {name}}}
	upses {feed {name} gives onBattery charge bridges}
	generators {feed {name} runs starts}
	loops {name supply return flow watts set cooled cooledBy {name} cools {name} pumps {runs live} chillers {number up}
		airHandlers {name}}
}`

// The questions that the guide puts are answered.
func TestTheQuestionsOfTheGuide(t *testing.T) {
	guide, err := os.ReadFile("../../docs/guide.md")
	if err != nil {
		t.Fatal(err)
	}
	_, ask := serving(t, example(t, "hall"), true)
	questions := strings.Split(string(guide), "```graphql\n")[1:]
	if len(questions) != 2 {
		t.Fatalf("%d questions", len(questions))
	}
	for _, q := range questions {
		q, _, _ = strings.Cut(q, "```")
		if status, got := ask(http.MethodPost, q); status != 200 {
			t.Errorf("%s: %s %v", q, got.Reason, got.Errors)
		}
	}
}

// A refused question has errors beside its reason, which the document of the API has to allow.
func TestARefusedQuestionIsAsTheDocumentSays(t *testing.T) {
	h, _ := serving(t, spec(t, small), true)
	s := newServer(h, slog.New(slog.DiscardHandler), true)
	srv := httptest.NewServer(s.handler(operator.Tokens{Admin: func() string { return "all" }}))
	t.Cleanup(srv.Close)
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, srv.URL+gqlcall.Path+"?query=%7Bnothing%7D", nil)
	req.Header.Set("Authorization", "Bearer all")
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var got map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil || got["errors"] == nil {
		t.Fatalf("%v: %v", got, err)
	}
	b, _ := json.Marshal(Document())
	var doc struct {
		Components struct {
			Schemas map[string]struct{ Properties map[string]any }
		}
	}
	if err := json.Unmarshal(b, &doc); err != nil {
		t.Fatal(err)
	}
	for member := range got {
		if doc.Components.Schemas["Reason"].Properties[member] == nil {
			t.Errorf("the answer has %q, which the document does not", member)
		}
	}
}
