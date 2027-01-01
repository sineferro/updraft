// SPDX-License-Identifier: Apache-2.0

// The roost's reader of a directory does not build for a browser.
//go:build !js

package host

import (
	"encoding/json"
	"log/slog"
	"testing"
	"time"

	"github.com/sineferro/libhootl/clock"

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
