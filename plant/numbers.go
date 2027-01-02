// SPDX-License-Identifier: Apache-2.0

package plant

import (
	"fmt"
	"maps"
	"math"
	"reflect"
	"slices"
	"strings"
)

// Filled is a number that a plant left out and New chose. All of them are invented.
type Filled struct {
	Place string  `json:"place"` // as /kinds/racks/plain/leak
	Is    float64 `json:"is"`
}

// filler notes what New fills in.
type filler struct{ filled map[string]float64 }

// or returns a number, or what to take without one.
func (f *filler) or(place string, given *float64, without float64) float64 {
	if given != nil {
		return *given
	}
	f.filled[place] = without
	return without
}

func (f *filler) list() []Filled {
	all := make([]Filled, 0, len(f.filled))
	for _, place := range sorted(f.filled) {
		all = append(all, Filled{place, f.filled[place]})
	}
	return all
}

var words = []From{Measured, DataSheet, Published, Fitted, ReadOff, Invented}

// origins refuses a number that is none, and counts those that a plant states, by where they come from. A number counts once,
// however many things its range stands for. Numbers of a place that are a choice, as a load or a set point, have no
// origin and are not counted.
func origins(p Plant) (map[From]int, []Stated, error) {
	var groups []Stated
	if err := count(reflect.ValueOf(p), "", nil, &groups); err != nil {
		return nil, nil, err
	}
	all := map[From]int{}
	for _, g := range groups {
		for from, n := range g.By {
			all[from] += n
		}
	}
	return all, groups, nil
}

// Stated is how many numbers of a kind, a feed or a room come from where.
type Stated struct {
	Place string       `json:"place"` // as /kinds/devices/node
	By    map[From]int `json:"by"`
}

var ofOrigin = reflect.TypeFor[Origin]()

// group is an Origin with what of its exceptions was met.
type group struct {
	Origin
	place string
	met   map[string]bool
	by    map[From]int
}

func count(v reflect.Value, at string, in *group, counted *[]Stated) error {
	switch v.Kind() {
	case reflect.Pointer:
		if v.IsNil() {
			return nil
		}
		return count(v.Elem(), at, in, counted)
	case reflect.Map:
		for _, key := range sortedKeys(v) {
			if err := count(v.MapIndex(key), at+"/"+key.String(), in, counted); err != nil {
				return err
			}
		}
	case reflect.Slice, reflect.Array:
		for i := range v.Len() {
			if err := count(v.Index(i), at, in, counted); err != nil {
				return err
			}
		}
	case reflect.Float64:
		if !sane(v.Float()) {
			return fmt.Errorf("%s: %s", at, insane)
		}
		if in == nil || v.Float() == 0 {
			return nil
		}
		from := in.From
		for _, key := range byLength(in.Except) {
			if place := strings.TrimPrefix(at, in.place); place == "/"+key || strings.HasSuffix(place, "/"+key) {
				from, in.met[key] = in.Except[key], true
			}
		}
		if from == "" {
			from = Unstated
		}
		in.by[from]++
	case reflect.Struct:
		return countStruct(v, at, in, counted)
	}
	return nil
}

func countStruct(v reflect.Value, at string, in *group, counted *[]Stated) error {
	if v.Type() == reflect.TypeFor[AirHandler]() { // what it is set to is a choice
		in = nil
	}
	if v.Type() == reflect.TypeFor[Curve]() && v.Interface().(Curve).Default {
		in = nil
	}
	own := false
	for f := range v.Type().Fields() {
		if f.Type == ofOrigin {
			in, own = &group{Origin: v.FieldByIndex(f.Index).Interface().(Origin), place: at, met: map[string]bool{},
				by: map[From]int{}}, true
		}
	}
	if own {
		for _, from := range append(slices.Collect(maps.Values(in.Except)), in.From) {
			if from != "" && !slices.Contains(words, from) {
				return fmt.Errorf("%s/from: %q, expected %s", at, from, everything)
			}
		}
	}
	for f := range v.Type().Fields() {
		if f.Type == ofOrigin {
			continue
		}
		key, _, _ := strings.Cut(f.Tag.Get("yaml"), ",")
		if err := count(v.FieldByIndex(f.Index), at+"/"+key, in, counted); err != nil {
			return err
		}
	}
	if own {
		for _, key := range sorted(in.Except) {
			if !in.met[key] {
				return fmt.Errorf("%s/except: no number here is %q", at, key)
			}
		}
		if len(in.by) > 0 {
			*counted = append(*counted, Stated{at, in.by})
		}
	}
	return nil
}

// byLength has the longest name last, which says the most.
func byLength(entries map[string]From) []string {
	names := sorted(entries)
	slices.SortStableFunc(names, func(a, b string) int { return len(a) - len(b) })
	return names
}

func sortedKeys(v reflect.Value) []reflect.Value {
	keys := v.MapKeys()
	slices.SortFunc(keys, func(a, b reflect.Value) int { return Natural(a.String(), b.String()) })
	return keys
}

const insane = "a number is 0, or from 1e-15 to 1e15 above or below it"

// sane tells whether a number can be squared and divided by with an answer that is one.
func sane(all ...float64) bool {
	for _, x := range all {
		if x = math.Abs(x); !(x == 0 || x >= 1e-15 && x <= 1e15) {
			return false
		}
	}
	return true
}
