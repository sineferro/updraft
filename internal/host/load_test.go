// SPDX-License-Identifier: Apache-2.0

// The roost's reader of a directory does not build for a browser.
//go:build !js

package host

import (
	"encoding/json"
	"errors"
	"log/slog"
	"testing"
	"time"

	"github.com/sineferro/libhootl/clock"

	"github.com/sineferro/updraft/plant"
	"github.com/sineferro/updraft/plantapi/planttest"
)

// Whatever is sent as a plant, it is refused or it steps.
func FuzzLoadResolved(f *testing.F) {
	for _, name := range []string{"suite", "other", "small"} {
		text, err := json.Marshal(planttest.Plant(f, name))
		if err != nil {
			f.Fatal(err)
		}
		f.Add(text)
	}
	base := clock.NewDriven(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	f.Fuzz(func(t *testing.T, sent []byte) {
		h, err := New(Config{Base: base, Driven: true, Log: slog.New(slog.DiscardHandler)})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := h.LoadResolved(sent, nil, false); err != nil {
			return
		}
		if v := h.View(); len(v.Model.Devices()) <= 100 {
			if _, _, err := v.Model.Step(v.State, nil, brief); err != nil {
				t.Fatalf("a plant that was taken does not step: %v", err)
			}
		}
	})
}

// Whatever a hall sends as a plant, a pod refuses it, or it is one that steps: no panic, no endless run, and heat that is a
// number.
func FuzzPlantOfAHall(f *testing.F) {
	const head = "apiVersion: updraft/v1\nkind: Plant\n"
	f.Add(asJSON(f, head+"rooms: {r: {volume: 10, structure: {stores: 100, passes: 1}}}\n"+
		"kinds: {devices: {box: {parts: {all: {busy: 1}}}}}\nfeeds: {a: {}}\ndevices: {b: {kind: box, feeds: [a], room: r}}"))
	f.Add(asJSON(f, head+"feeds: {a: {}}\nkinds: {devices: {box: {parts: {all: {busy: 1}}}}}\n"+
		"devices: {b: {kind: box, feeds: [a]}}"))
	f.Add(asJSON(f, head+"kinds: {devices: {o: {outside: true, circuits: 1, flow: 1, stops: 5}}}"))
	f.Fuzz(func(t *testing.T, text string) {
		var p plant.Plant
		if json.Unmarshal([]byte(text), &p) != nil {
			return
		}
		m, err := plant.New(p)
		if err != nil || len(m.Devices()) > 300 || len(m.Loops()) > 20 {
			return
		}
		s, out, err := m.Step(m.Start(startsAt), nil, 0.01)
		if err != nil {
			t.Fatalf("a plant that was taken does not step: %v", err)
		}
		if _, err := m.Status(s, out); err != nil {
			t.Fatal(err)
		}
		if _, _, err = m.Rest(s, nil); err != nil && !errors.Is(err, plant.ErrNoRest) {
			t.Fatal(err)
		}
	})
}
