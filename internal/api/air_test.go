// SPDX-License-Identifier: Apache-2.0

package api

import (
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/sineferro/updraft/plant"
)

// The paths of the air of the example hall close in each place and layer, and with them go the temperatures and the layers of the
// rest of the answer. Probes of all three kinds read what the places do.
func TestGraphQLAir(t *testing.T) {
	p := example(t, "hall")
	p.Probes = map[string]plant.Probe{
		"warm":  {Aisle: "hall/cold-3", RU: 48},
		"above": {Aisle: "hall/cold-3", Reads: "pressure"},
		"moves": {AirHandler: "hall/unit-1", Reads: "flow"},
		"water": {Loop: "plates", Side: "supply"},
	}
	_, ask := serving(t, p, true)
	status, got := ask(http.MethodPost, `{
		room(name: "hall") {floorPressure ceilingPressure layers {number from to temperature}
			flows {from to kind layer flow temperature} probes {name}}
		aisle(name: "hall/cold-3") {pressure layers {temperature}}
		airHandler(name: "hall/unit-1") {flow return}
		probes {name}
		probe(name: "warm") {at side ru reads temperature pressure flow}
		above: probe(name: "above") {reads pressure}
		moves: probe(name: "moves") {reads flow}}`)
	if status != 200 {
		t.Fatalf("%d %s %v", status, got.Reason, got.Errors)
	}
	var data struct {
		Room struct {
			FloorPressure, CeilingPressure *float64
			Layers                         []struct {
				Number, From, To int
				Temperature      float64
			}
			Flows []struct {
				From, To, Kind string
				Layer          *int
				Flow           float64
				Temperature    *float64
			}
			Probes []struct{ Name string }
		}
		Aisle struct {
			Pressure float64
			Layers   []struct{ Temperature float64 }
		}
		AirHandler          struct{ Flow, Return float64 }
		Probes              []struct{ Name string }
		Probe, Above, Moves map[string]any
	}
	b, err := json.Marshal(got.Data)
	if err == nil {
		err = json.Unmarshal(b, &data)
	}
	if err != nil {
		t.Fatal(err)
	}
	room := data.Room
	if room.FloorPressure == nil || !(*room.FloorPressure > 0) || len(room.Layers) != 3 || room.Layers[0].From != 1 ||
		room.Layers[1].From != room.Layers[0].To+1 || room.Layers[2].To != 48 {
		t.Errorf("the floor is at %v, and the layers are %+v", room.FloorPressure, room.Layers)
	}
	left, returned := map[string]float64{}, false
	for _, f := range room.Flows {
		from, to := 0, 0
		if f.Layer != nil {
			from, to = *f.Layer, *f.Layer
		}
		switch f.Kind {
		case "up":
			to++
		case "over":
			from = len(room.Layers)
		}
		place := func(name string, layer int) string {
			if name == "floor" || name == "ceiling" || strings.HasPrefix(name, "airHandler/") {
				layer = 0
			}
			return fmt.Sprint(name, " ", layer)
		}
		left[place(f.From, from)] -= f.Flow
		left[place(f.To, to)] += f.Flow
		if (f.Flow == 0) != (f.Temperature == nil) {
			t.Errorf("%+v", f)
		}
		if f.From == "ceiling" && f.To == "airHandler/unit-1" {
			returned = f.Flow == data.AirHandler.Flow && *f.Temperature == data.AirHandler.Return
		}
	}
	for place, over := range left {
		if math.Abs(over) > 1e-6 {
			t.Errorf("%v m3/s too much in %s", over, place)
		}
	}
	if !returned || len(left) < 50 {
		t.Errorf("the handler is not among %d places, or not as it is told", len(left))
	}
	if len(data.Probes) != 4 || len(room.Probes) != 3 {
		t.Errorf("the plant has the probes %v, and the room %v", data.Probes, room.Probes)
	}
	wantData(t, map[string]any{"probe": data.Probe, "above": data.Above, "moves": data.Moves}, fmt.Sprintf(`{
		"probe": {"at": "hall/cold-3", "side": null, "ru": 48, "reads": "temperature", "temperature": %v, "pressure": null,
			"flow": null},
		"above": {"reads": "pressure", "pressure": %v}, "moves": {"reads": "flow", "flow": %v}}`,
		data.Aisle.Layers[2].Temperature, data.Aisle.Pressure, data.AirHandler.Flow))
}

// A hall of 480 racks with three layers of air gives all its paths to one question, and not five times over.
func TestAllPathsOfALargeHall(t *testing.T) {
	_, ask := serving(t, spec(t, `apiVersion: updraft/v1
kind: Plant
kinds:
  racks:
    rack: {from: invented, hotShare: 0.1}
  aisles:
    doors: {from: invented, leak: 0.05, opening: 3}
  airHandlers:
    crah: {from: invented, flow: 9, coil: {ua: 60000, flow: 4, water: 500}}
rooms:
  hall:
    from: invented
    volume: 9000
    layers: 3
    floor: {volume: 100}
    push: 100
    aisles:
      c1: {kind: doors, side: cold, volume: 30}
      h1: {kind: doors, side: hot, volume: 30}
    airHandlers:
      crah{1..24}: {kind: crah, set: 20, water: {temperature: 8, flow: 600}}
racks:
  r{1..480}: {kind: rack, room: hall, cold: c1, hot: h1}
`), true)
	const paths = `room(name: "hall") {flows {from to kind layer flow temperature}}`
	status, got := ask(http.MethodPost, "{"+paths+"}")
	if status != 200 {
		t.Fatalf("%d %s %v", status, got.Reason, got.Errors)
	}
	if n := len(got.Data["room"].(map[string]any)["flows"].([]any)); n < 480*14 || n > 7000 {
		t.Errorf("%d paths", n)
	}
	status, got = ask(http.MethodPost, "{a: "+paths+" b: "+paths+" c: "+paths+" d: "+paths+" e: "+paths+"}")
	if status != 400 || got.Reason != "too-much" {
		t.Errorf("five times: %d %s", status, got.Reason)
	}
}

// holds says whether an answer has what a page shows of it: each member of an object, and of a list the entries that the page
// has, in their order.
func holds(answer, page any) bool {
	switch page := page.(type) {
	case map[string]any:
		of, is := answer.(map[string]any)
		for name, v := range page {
			if is = is && holds(of[name], v); !is {
				break
			}
		}
		return is
	case []any:
		of, is := answer.([]any)
		n := 0
		for _, v := range of {
			if n < len(page) && holds(v, page[n]) {
				n++
			}
		}
		return is && n == len(page)
	case float64:
		v, is := answer.(float64)
		return is && math.Abs(v-page) <= 0.005+1e-9
	}
	return answer == page
}

// The answers of the page on the air are what the example hall gives.
func TestTheAnswersOfThePageOnTheAir(t *testing.T) {
	page, err := os.ReadFile("../../docs/guides/air.md")
	if err != nil {
		t.Fatal(err)
	}
	_, ask := serving(t, example(t, "hall"), true)
	questions := strings.Split(string(page), "```graphql\n")[1:]
	answered := 0
	for _, q := range questions {
		q, rest, _ := strings.Cut(q, "```")
		status, got := ask(http.MethodPost, q)
		if status != 200 {
			t.Errorf("%s: %s %v", q, got.Reason, got.Errors)
		}
		_, answer, has := strings.Cut(rest, "```json\n")
		if !has {
			continue
		}
		answer, _, _ = strings.Cut(answer, "```")
		var want any
		if err := json.Unmarshal([]byte(answer), &want); err != nil {
			t.Fatal(err)
		}
		if answered++; !holds(any(got.Data), want) {
			b, _ := json.Marshal(got.Data)
			t.Errorf("%s: the page does not have %.600s", q, b)
		}
	}
	if answered != 3 || len(questions) != 4 {
		t.Errorf("%d questions, %d answered", len(questions), answered)
	}
}
