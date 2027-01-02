// SPDX-License-Identifier: Apache-2.0

package fromroost

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/sineferro/roost/platform/physics"

	"github.com/sineferro/updraft/plant"
)

// WithStep makes the model anew with steps of another length in seconds than the plant's own. A refused one changes nothing.
func (b *Built) WithStep(step float64) error {
	p := b.Plant
	p.Step = &step
	m, err := plant.New(p)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrRefused, err)
	}
	b.Plant, b.Model = p, m
	b.Filled = slices.DeleteFunc(slices.Clone(b.Filled), func(f plant.Filled) bool { return f.Place == "/step" })
	return nil
}

// devicesFilled are the numbers that the files of devices and of platforms leave out, once for each kind.
func (b *builder) devicesFilled() (all []plant.Filled) {
	for _, name := range sorted(b.from.Devices) {
		all = append(all, filledIn("/devices/"+name, b.from.Devices[name])...)
	}
	for _, name := range sorted(b.from.Platforms) {
		all = append(all, filledIn("/platforms/"+name+"/physics", b.from.Platforms[name])...)
	}
	return all
}

// filledIn reads what is taken for each key that d lists from d itself, where the roost has put it.
func filledIn(at string, d *physics.Device) (all []plant.Filled) {
	add := func(thing string, keys []string, is func(key string) float64) {
		for _, key := range keys {
			all = append(all, plant.Filled{Place: at + thing + "/" + key, Is: is(key)})
		}
	}
	streams := func(thing string, s physics.Stream, passes float64) {
		add(thing, s.Filled, func(key string) float64 {
			switch {
			case key == "passes":
				return passes
			case key == "mixes" && len(s.Stages) > 0:
				return s.Stages[0].Mixes
			}
			return member(s, key)
		})
	}
	add("/air", d.Air.Filled, func(key string) float64 {
		switch f := d.Air.Face; {
		case key == "line":
			return d.Air.Line
		case f == nil:
			return 0
		case key == "intake": // as much as the whole passage lets by
			return f.Intake.Full
		default:
			return f.Misreads
		}
	})
	for _, s := range d.Air.Streams {
		streams("/air/streams/"+s.Name, s, 0)
	}
	for _, c := range d.Coolant {
		streams("/coolant/"+c.Name, c.Stream, c.Passes)
	}
	share := func(index int, supply bool) float64 {
		flows := slices.Clone(d.Air.Streams)
		for _, c := range d.Coolant {
			flows = append(flows, c.Stream)
		}
		for _, s := range flows {
			for _, stage := range s.Stages {
				places := stage.Parts
				if supply {
					places = stage.Supplies
				}
				if i := slices.IndexFunc(places, func(p physics.Place) bool { return p.Index == index }); i >= 0 {
					return places[i].Share
				}
			}
		}
		return 0
	}
	for i, p := range d.Parts {
		add("/parts/"+p.Name, p.Filled, func(key string) float64 {
			if key == "share" {
				return share(i, false)
			}
			return member(p, key)
		})
	}
	for _, m := range d.Movers {
		// A curve is no number: defaults names it.
		keys := slices.DeleteFunc(slices.Clone(m.Filled), func(key string) bool { return key == "curve" })
		add("/movers/"+m.Name, keys, func(key string) float64 { return member(m, key) })
	}
	for i, s := range d.Supplies {
		add("/supplies/"+s.Name, s.Filled, func(key string) float64 {
			if key == "share" {
				return share(i, true)
			}
			return member(s, key)
		})
	}
	for _, f := range d.Feeds {
		thing := "/feeds"
		if f.Name != "" {
			thing += "/" + f.Name
		}
		add(thing, f.Filled, func(string) float64 { return f.Share })
	}
	return all
}

// member is the number of a key in the JSON of a thing or of its body, whose names are the keys of the files.
func member(thing any, key string) float64 {
	var all map[string]any
	text, err := json.Marshal(thing)
	if err != nil || json.Unmarshal(text, &all) != nil {
		return 0
	}
	if body, ok := all["body"].(map[string]any); ok && all[key] == nil {
		all = body
	}
	is, _ := all[key].(float64)
	return is
}

// defaults are the lines that say what is taken for the devices and platforms that are worked out here and that their files
// say nothing of: which fans follow the default curve, and which parts that warm have no die.
func (b *builder) defaults() (all []string) {
	add := func(at string, d *physics.Device) {
		if b.from.Outside && !d.Silent {
			return
		}
		var fans, parts []string
		for _, m := range d.Movers {
			if slices.Contains(m.Filled, "curve") {
				fans = append(fans, m.Name)
			}
		}
		for _, p := range d.Parts {
			if p.Body.Stores > 0 && p.Die == 0 {
				parts = append(parts, p.Name)
			}
		}
		if fans != nil {
			all = append(all, fmt.Sprintf("%s/movers/%s/curve: left out, so they follow the default curve, which is invented", at,
				ranged(fans)))
		}
		if parts != nil {
			all = append(all, fmt.Sprintf("%s/parts/%s/die: left out, so their sensors jump with the load", at, ranged(parts)))
		}
	}
	for _, name := range sorted(b.from.Devices) {
		add("/devices/"+name, b.from.Devices[name])
	}
	for _, name := range sorted(b.from.Platforms) {
		add("/platforms/"+name+"/physics", b.from.Platforms[name])
	}
	return all
}

// ranged writes names with those that number one after the other as a range: fan{1..4}, psu.
func ranged(names []string) string {
	type run struct {
		stem        string
		first, last int
	}
	var runs []run
	for _, name := range names {
		stem := strings.TrimRight(name, "0123456789")
		n, err := strconv.Atoi(name[len(stem):])
		if err != nil || strconv.Itoa(n) != name[len(stem):] {
			runs = append(runs, run{stem: name, first: -1})
			continue
		}
		if i := slices.IndexFunc(runs, func(r run) bool { return r.stem == stem && r.first >= 0 && r.last == n-1 }); i >= 0 {
			runs[i].last = n
			continue
		}
		runs = append(runs, run{stem, n, n})
	}
	out := make([]string, len(runs))
	for i, r := range runs {
		switch {
		case r.first < 0:
			out[i] = r.stem
		case r.first == r.last:
			out[i] = r.stem + strconv.Itoa(r.first)
		default:
			out[i] = fmt.Sprintf("%s{%d..%d}", r.stem, r.first, r.last)
		}
	}
	return strings.Join(out, ", ")
}
