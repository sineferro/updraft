// SPDX-License-Identifier: Apache-2.0

package host

import (
	"bytes"
	"slices"

	"github.com/sineferro/roost/format/plantfile"

	"github.com/sineferro/updraft/plant/fromroost"
	"github.com/sineferro/updraft/plantapi"
)

// LoadResolved replaces the plant by one that the roost has resolved, as its JSON, which may come from anyone. step is the
// longest step of the model in seconds in place of the plant's, or nil. It goes on as Load does.
func (h *Host) LoadResolved(resolved []byte, step *float64, anew bool) (plantapi.Loaded, error) {
	fail := func(err error) (plantapi.Loaded, error) { return plantapi.Loaded{}, refused("bad-plant", err) }
	p, err := plantfile.Decode(bytes.NewReader(resolved))
	if err != nil {
		return fail(err)
	}
	// A linked device that the new plant does not have is let go by the load.
	b, err := fromroost.Build(p, slices.DeleteFunc(h.Links(), func(name string) bool { _, is := p.Units[name]; return !is })...)
	if err != nil {
		return fail(err)
	}
	if step != nil {
		if err := b.WithStep(*step); err != nil {
			return fail(err)
		}
	}
	l, err := h.load(b.Model, &b.Plant, p, b.Filled, anew)
	l.Aside = append([]string{}, b.Aside...)
	return l, err
}
