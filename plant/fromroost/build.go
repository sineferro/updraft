// SPDX-License-Identifier: Apache-2.0

// Package fromroost makes a plant of package plant from one that the roost has resolved. The names of all things in it are
// those of the roost, a thing in a rack being rack/slot and the open side of a row row/front or row/rear. It changes names,
// units and shapes, works out nothing that the roost has, and fills in nothing that the roost has a default for.
package fromroost

import (
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/sineferro/roost/format/plantfile"

	"github.com/sineferro/updraft/plant"
)

// ErrRefused means that the equations cannot work out the plant. The error says where in the roost that is.
var ErrRefused = errors.New("updraft cannot work out this plant")

// mains is the name of the feed that has what the roost says hangs on the mains, where a plant has to name a feed. No other
// thing may have it.
const mains = "always_on"

// A cubic metre in a minute in m3/s, and a litre; a millimetre in m.
const (
	minute     = 1. / 60
	litre      = 1. / 60000
	millimetre = 1000
)

// airflow is m3/s of what the roost has in m3/min.
func airflow(perMinute float64) float64 { return float64(perMinute * minute) }

// perMinute is l/min of what the roost has in m3/s, which it made from l/min: rounded, so that it is that number again.
func perMinute(flow float64) float64 {
	v, _ := strconv.ParseFloat(strconv.FormatFloat(float64(flow/litre), 'g', 15, 64), 64)
	return v
}

// Counted is something that Build says of units of the roost, and of how many.
type Counted struct {
	Text  string `json:"text"`
	Units int    `json:"units"`
}

func (c Counted) String() string { return fmt.Sprintf("%s (units: %d)", c.Text, c.Units) }

// Built is a plant that was made.
type Built struct {
	// Plant is what Model is of.
	Plant plant.Plant
	Model *plant.Model
	// Filled are the numbers that nobody states, at their places: in the files of the roost, and then in Plant. Those of a
	// device or of a platform are there once for all machines of it, flows in m3/s.
	Filled []plant.Filled
	// Paired says which circuits of a platform or a device hang on which loops, where there are several of both, each once.
	Paired []Counted
	// Uncooled says which loops serve what has no circuit of coolant, each once.
	Uncooled []Counted
	// Aside says of which devices the air does not pass their rack, as no file says what pressure stops it, each once.
	Aside []string
	// Defaults says, once for each file of a device or a platform, which fans follow the default curve and which parts have no
	// die.
	Defaults []string
}

func refused(at string, format string, args ...any) error {
	return fmt.Errorf("%s: %w: %s", at, ErrRefused, fmt.Sprintf(format, args...))
}

type builder struct {
	from   *plantfile.Plant
	linked map[string]bool // units that another program has
	out    plant.Plant
	// places has, by a place in out that an error may name, the place in the roost.
	places   map[string]string
	kinds    map[string]string // by what makes a kind of device its name
	racks    map[string]*rack
	paired   map[string]int // units, by what is said of them
	uncooled map[string]int
	aside    map[string]bool
}

// Build makes the plant. The units that linked names are outside, as another program has them. It refuses what the equations
// cannot work out, with ErrRefused.
func Build(from *plantfile.Plant, linked ...string) (*Built, error) {
	if from == nil {
		return nil, refused("/", "there is no plant")
	}
	b := &builder{from: from, places: map[string]string{}, kinds: map[string]string{}, racks: map[string]*rack{},
		paired: map[string]int{}, uncooled: map[string]int{}, aside: map[string]bool{}, linked: map[string]bool{}}
	for _, name := range linked {
		if _, is := from.Units[name]; !is {
			return nil, refused("/stands", "%s is linked, and the plant has no such unit", name)
		}
		b.linked[name] = true
	}
	for _, step := range []func() error{b.plant, b.halls, b.stands, b.units, b.pods, b.serving, b.mains} {
		if err := step(); err != nil {
			return nil, err
		}
	}
	idle := b.idleHeights()
	model, err := plant.New(b.out)
	if err != nil {
		return nil, fmt.Errorf("%w: %s", ErrRefused, b.there(err.Error()))
	}
	filled := make([]plant.Filled, 0, len(from.Filled))
	for _, f := range from.Filled {
		if at := "/" + strings.TrimPrefix(f.Place, "/"); !idle[at] {
			filled = append(filled, plant.Filled{Place: at, Is: f.Is})
		}
	}
	filled = slices.Concat(filled, b.physicsFilled(), b.devicesFilled(), model.Filled())
	return &Built{Plant: b.out, Model: model, Filled: filled,
		Paired: counted(b.paired), Uncooled: counted(b.uncooled), Aside: sorted(b.aside),
		Defaults: b.defaults()}, nil
}

// physicsFilled are the numbers that the files of halls and racks leave out.
func (b *builder) physicsFilled() (all []plant.Filled) {
	add := func(at string, filled []plantfileFilled) {
		for _, f := range filled {
			all = append(all, plant.Filled{Place: at + "/" + f.Place, Is: f.Is})
		}
	}
	for _, name := range sorted(b.from.Halls) {
		h := b.from.Halls[name]
		if h.Room != nil && h.Room.Physics != nil {
			add("/halls/"+h.Layout+"/physics", h.Room.Physics.Filled)
		}
	}
	for _, name := range sorted(b.from.Racks) {
		r := b.from.Racks[name]
		if r.Physics != nil {
			add("/racks/"+name+"/physics", r.Physics.Filled)
		}
		if r.Door != nil && r.Door.Physics != nil {
			add("/racks/"+name+"/door", r.Door.Physics.Filled)
		}
	}
	return all
}

// placed is a place in the plant that an error of plant.New names.
var placed = regexp.MustCompile(`/(kinds|racks|devices|rooms|pods)/[^: ]*`)

// there puts the places of the roost in what plant.New says.
func (b *builder) there(text string) string {
	return placed.ReplaceAllStringFunc(text, func(at string) string {
		for end := len(at); end > 0; end = strings.LastIndexByte(at[:end], '/') {
			if to, ok := b.places[at[:end]]; ok {
				return to + at[end:]
			}
		}
		return at
	})
}

// mains adds the feed that stands for the mains, if anything has to name it.
func (b *builder) mains() error {
	needed := false
	name := func(all []string) []string {
		all = slices.Clone(all)
		for i := range all {
			if all[i] == "" {
				all[i], needed = mains, true
			}
		}
		return all
	}
	for _, r := range b.out.Racks {
		for slot, d := range r.Devices {
			d.Feeds = name(d.Feeds)
			r.Devices[slot] = d
		}
	}
	for n, d := range b.out.Devices {
		d.Feeds = name(d.Feeds)
		b.out.Devices[n] = d
	}
	for n, l := range b.out.Loops {
		if len(l.Feeds) > 0 {
			l.Feeds = name(l.Feeds)
		}
		if len(l.ChillerFeeds) > 0 {
			l.ChillerFeeds = name(l.ChillerFeeds)
		}
		b.out.Loops[n] = l
	}
	if !needed {
		return nil
	}
	_, feed := b.out.Feeds[mains]
	if _, pdu := b.out.PDUs[mains]; feed || pdu {
		return refused("/feeds/"+mains, "the name stands for the mains here")
	}
	if b.out.Feeds == nil {
		b.out.Feeds = map[string]plant.Feed{}
	}
	b.out.Feeds[mains] = plant.Feed{}
	return nil
}

func sorted[V any](m map[string]V) []string { return slices.Sorted(maps.Keys(m)) }

func counted(units map[string]int) (all []Counted) {
	for _, text := range sorted(units) {
		all = append(all, Counted{text, units[text]})
	}
	return all
}
