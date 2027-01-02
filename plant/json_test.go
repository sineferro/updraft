// SPDX-License-Identifier: Apache-2.0

// The roost's reader of a directory does not build for a browser.
//go:build !js

package plant_test

import (
	"bytes"
	"encoding/json"
	"reflect"
	"testing"

	"github.com/sineferro/roost/format/roostdir"

	"github.com/sineferro/updraft/plant"
	"github.com/sineferro/updraft/plant/fromroost"
)

// A hall sends its pods the plant that it built as JSON, which has to read back what was built.
func readBack(t *testing.T, p plant.Plant) (got plant.Plant) {
	t.Helper()
	b, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if err := d.Decode(&got); err != nil {
		t.Fatal(err)
	}
	return got
}

func wantReadBack(t *testing.T, what string, p plant.Plant) {
	t.Helper()
	if got := readBack(t, p); !reflect.DeepEqual(got, p) {
		t.Errorf("%s: read back differs: %+v", what, got)
	}
}

// A plant of the examples reads back as one that does the same, to the bit. An empty map may come back for a missing one.
func TestExamplesReadBack(t *testing.T) {
	r, err := roostdir.Open("../examples/roost")
	if err != nil {
		t.Fatal(err)
	}
	after := func(p plant.Plant) []byte {
		m, err := plant.New(p)
		if err != nil {
			t.Fatal(err)
		}
		s, out := m.Start(20), plant.Output{}
		for range 100 {
			if s, out, err = m.Step(s, nil, s.Step); err != nil {
				t.Fatal(err)
			}
		}
		b, err := json.Marshal([]any{s, out, m.Filled(), m.Origins()})
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	for _, name := range []string{"chain", "generator", "gpu", "hall", "levels", "pdus", "power"} {
		resolved, err := r.Plant(name, nil)
		if err != nil {
			t.Fatal(err)
		}
		built, err := fromroost.Build(resolved)
		if err != nil {
			t.Fatal(err)
		}
		got := readBack(t, built.Plant)
		if !bytes.Equal(after(got), after(built.Plant)) {
			t.Errorf("%s does another thing once read back", name)
		}
	}
}

// fill gives a value, and all that is within it, something that is not its zero.
func fill(v reflect.Value) {
	switch v.Kind() {
	case reflect.Pointer:
		v.Set(reflect.New(v.Type().Elem()))
		fill(v.Elem())
	case reflect.Struct:
		for i := range v.NumField() {
			fill(v.Field(i))
		}
	case reflect.Map:
		key, value := reflect.New(v.Type().Key()).Elem(), reflect.New(v.Type().Elem()).Elem()
		fill(key)
		fill(value)
		v.Set(reflect.MakeMap(v.Type()))
		v.SetMapIndex(key, value)
	case reflect.Slice:
		v.Set(reflect.MakeSlice(v.Type(), 1, 1))
		fill(v.Index(0))
	case reflect.Array:
		for i := range v.Len() {
			fill(v.Index(i))
		}
	case reflect.String:
		v.SetString("007") // a text that reads as a number unless it is quoted
	case reflect.Bool:
		v.SetBool(true)
	case reflect.Int:
		v.SetInt(3)
	case reflect.Float64:
		v.SetFloat(0.1)
	default:
		panic(v.Type().String())
	}
}

func TestEveryFieldReadsBack(t *testing.T) {
	var p plant.Plant
	fill(reflect.ValueOf(&p).Elem())
	wantReadBack(t, "every field", p)
	wantReadBack(t, "no field", plant.Plant{})
}
