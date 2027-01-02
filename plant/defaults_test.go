// SPDX-License-Identifier: Apache-2.0

package plant

import (
	"go/ast"
	"go/parser"
	"go/token"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/sineferro/libhootl/testing/reference"
)

// bare is a plant with one of everything, that says no number which may be left out.
func bare() Plant {
	coil := Exchanger{UA: 1000, Flow: 1, Water: 10}
	return Plant{
		Kinds: Kinds{
			Breakers: map[string]BreakerKind{"b": {Points: curve}},
			Devices: map[string]DeviceKind{"d": {
				Parts:    map[string]Part{"p": {Busy: 100, Stores: 1000, Passes: 10}, "q": {Busy: 100, Stores: 1000, Passes: 10}},
				Fans:     map[string]Fan{"f": {Turning: 1}},
				Supplies: map[string]Supply{"s": {Rated: 1000}},
				Air: []Stream{{Flow: 0.1, Stages: []Stage{{Past: []string{"f"}},
					{Past: []string{"p"}, Behind: map[string][]string{"p": {"f"}}}}}},
				Coolant: []Stream{{Flow: 1, Passes: 1, Stages: []Stage{{Past: []string{"q"}}}}},
				Stops:   100,
			}},
			Racks:       map[string]RackKind{"r": {}},
			Doors:       map[string]DoorKind{"door": {Coil: coil, Stores: 1000, Drag: [2]float64{1, 1}}},
			AirHandlers: map[string]AirHandlerKind{"u": {Flow: 1, Coil: coil}},
			Loops: map[string]LoopKind{"l": {Coolant: "water", Volume: 100, Pumps: 1, Pump: Pump{Head: 100, Falls: 50, At: 10},
				Exchanger: coil}},
			UPS:     map[string]UPSKind{"ups": {Rated: 1000, Runtimes: [][2]float64{{1, 100}}, Charge: Charge{Watts: 100}}},
			Capping: map[string]CappingKind{"c": {Delay: new(1.)}},
		},
		Feeds: map[string]Feed{"a": {}},
		Rooms: map[string]Room{"hall": {Volume: 100,
			AirHandlers: map[string]AirHandler{"u1": {Kind: "u", Set: 20, Water: &Water{Temperature: 8, Flow: 10}}}}},
		Racks: map[string]Rack{"r1": {Kind: "r", Room: "hall",
			Devices: map[string]Device{"n": {Kind: "d", Feeds: []string{"a"}, Loops: []string{"cdu"}}}}},
		Devices: map[string]Device{"alone": {Kind: "d", Feeds: []string{"a"}, Loops: []string{"cdu"}}},
		Loops:   map[string]Loop{"cdu": {Kind: "l", Water: Water{Temperature: 12, Flow: 10}, Set: 18}},
		Jobs:    map[string]Job{"j": {Of: []string{"alone"}, High: 1, Period: 1}},
	}
}

// The comments of a Plant name the numbers that New fills in. Each is what New takes.
func TestCommentsNameWhatIsFilledIn(t *testing.T) {
	comments := commentsOf(t, "spec.go")
	type words struct{ of, are string }
	inWords := map[string]words{ // of numbers that a comment does not have as such
		"BreakerKind.TestedFrom": {"BreakerKind.TestedFrom", "`[0, 1]` if it is left out"},
		"Loop.Held":              {"Loop.Held", "The full speed if it is left out"},
		"Supply.Efficiency":      {"Supply.Efficiency", "No loss if it is left out"},
		"Structure.Stores":       {"Room.Structure", "Nothing if it is left out"},
		"AirHandlerKind.Stores":  {"AirHandlerKind.Stores", "If it is left out, 60 s of"},
	}
	said := regexp.MustCompile(`(?:^|[ ,])([0-9.]+)(?: for air and ([0-9.]+) for coolant)? if it is left out`)
	met := map[string]bool{}
	chilled := chain()
	chilled.Kinds.Loops["chilled"].Chillers.Ramp = nil
	for _, f := range slices.Concat(model(t, bare()).Filled(), model(t, chilled).Filled(),
		model(t, layered(bare(), 3)).Filled()) {
		field := fieldAt(t, f.Place)
		met[field] = true
		if in, ok := inWords[field]; ok {
			if !strings.Contains(comments[in.of], in.are) {
				t.Errorf("%s: %v is filled in, and the comment of %s does not have %q", f.Place, f.Is, in.of, in.are)
			}
			continue
		}
		numbers := said.FindStringSubmatch(comments[field])
		if numbers == nil {
			t.Errorf("%s: %v is filled in, and the comment of %s names no number", f.Place, f.Is, field)
			continue
		}
		says := numbers[1]
		if strings.Contains(f.Place, "/coolant/") && numbers[2] != "" {
			says = numbers[2]
		}
		if number, err := strconv.ParseFloat(says, 64); err != nil || number != f.Is {
			t.Errorf("%s: %v is filled in, and the comment of %s says %s", f.Place, f.Is, field, says)
		}
	}
	// And none of them is said that is not filled in. What a count or a 0 is taken for
	// is not told as filled in.
	untold := []string{"DeviceKind.Cords", "DeviceKind.Units",
		"DeviceKind.Misreads", "RackKind.Units", "Supply.Cord", "Supply.HoldUp", "UPSKind.Transfer"}
	for field, comment := range comments {
		if said.MatchString(comment) && !met[field] && !slices.Contains(untold, field) {
			t.Errorf("%s: its comment names a number, and nothing is filled in: %s", field, comment)
		}
	}
}

// commentsOf returns the comments of the fields of all structs in a file, by type and field.
func commentsOf(t *testing.T, file string) map[string]string {
	t.Helper()
	parsed, err := parser.ParseFile(token.NewFileSet(), file, nil, parser.ParseComments)
	if err != nil {
		t.Fatal(err)
	}
	all := map[string]string{}
	ast.Inspect(parsed, func(n ast.Node) bool {
		if spec, ok := n.(*ast.TypeSpec); ok {
			if of, ok := spec.Type.(*ast.StructType); ok {
				for _, f := range of.Fields.List {
					for _, name := range f.Names {
						all[spec.Name.Name+"."+name.Name] = reference.Text(f.Doc)
					}
				}
			}
		}
		return true
	})
	return all
}

// fieldAt follows a place as /kinds/racks/plain/leak through the types of a Plant, and returns the last field on the way.
func fieldAt(t *testing.T, place string) (field string) {
	t.Helper()
	of := reflect.TypeFor[Plant]()
	for key := range strings.SplitSeq(strings.TrimPrefix(place, "/"), "/") {
		for of.Kind() == reflect.Pointer {
			of = of.Elem()
		}
		switch of.Kind() {
		case reflect.Map, reflect.Slice, reflect.Array:
			of = of.Elem()
		case reflect.Struct:
			found := false
			for f := range of.Fields() {
				if name, _, _ := strings.Cut(f.Tag.Get("yaml"), ","); name == key && name != "" {
					field, of, found = of.Name()+"."+f.Name, f.Type, true
					break
				}
			}
			if !found {
				t.Fatalf("%s: %s has no %s", place, of, key)
			}
		default:
			t.Fatalf("%s: there is nothing below %s", place, field)
		}
	}
	return field
}
