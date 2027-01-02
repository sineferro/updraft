// SPDX-License-Identifier: Apache-2.0

// Package plantapi has the bodies of the HTTP API of a plant that runs by itself, as `updraft serve` does, and a client of it.
package plantapi

import (
	"time"

	"github.com/sineferro/libhootl/api/driven"
	"github.com/sineferro/roost/format/plantfile"

	"github.com/sineferro/updraft/edgeapi"
	"github.com/sineferro/updraft/plant"
)

// The modes of a service. A free one goes by its own clock. A driven one moves only by the steps of its parent.
const (
	Free   = driven.Free
	Driven = driven.Driven
)

// Status is the service: which run it is, how it is driven, and whether it can be trusted.
type Status struct {
	Run   string    `json:"run" doc:"Another text each time that the program starts."`
	Mode  string    `json:"mode" doc:"How the time moves." enum:"free,driven"`
	Now   time.Time `json:"now" doc:"The time, by which every change and act is dated."`
	Scale float64   `json:"scale" doc:"Against real time. 0 where it stands, as a driven one does without a line."`
	Seq   uint64    `json:"seq" doc:"The number of the newest change."`
	Valid bool      `json:"valid" doc:"Whether nothing speaks against the run."`
	Why   []string  `json:"why" doc:"Why the run is not valid, in fixed words."`
	// WhyBefore and LostPods are left out where there is nothing to say.
	WhyBefore []string `json:"whyBefore,omitempty" doc:"The words that 'why' had before and has no more, or has again."`
	LostPods  []string `json:"lostPods,omitempty" doc:"The pods that do not answer, by name."`
	StandIns  []string `json:"standIns" doc:"What is assumed, in fixed words."`
	Step      uint64   `json:"step,omitempty" doc:"The number of the last step of a driven one."`
}

// Clock is the time of the service.
type Clock struct {
	Now   time.Time `json:"now" doc:"The time."`
	Scale float64   `json:"scale" doc:"How fast it goes against real time."`
}

// Line says what time it is from now on.
type Line = driven.Line

// Plant is all that goes on in the plant, at one instant.
type Plant struct {
	At     time.Time    `json:"at" doc:"The time that the plant is worked out up to."`
	Seq    uint64       `json:"seq" doc:"The number of the newest change that is in it."`
	Late   bool         `json:"late" doc:"Whether its last step came late."`
	Stands bool         `json:"stands" doc:"Whether it stands still, as its last step could not be worked out."`
	Why    []string     `json:"why" doc:"Why it is not valid, by the words of the status."`
	Old    []Old        `json:"old" doc:"What of it is as it was earlier, as its pod does not answer."`
	Plant  plant.Status `json:"plant" doc:"What goes on in it."`
	Outside
	// Wanted is how many pumps of each loop are to run.
	Wanted   map[string]int     `json:"wanted" doc:"By loop, how many pumps are to run."`
	From     map[plant.From]int `json:"from" doc:"How many numbers of the file come from where."`
	Invented []plant.Filled     `json:"invented" doc:"The numbers that nobody states, and so are invented."`
	Links    []Link             `json:"links,omitempty" doc:"What is known of each device that another program has."`
}

// Link is a device of the plant that another program has, by the calls of package edgeapi.
type Link struct {
	Device string    `json:"device"`
	State  string    `json:"state" enum:"waits,linked,lost"`
	Why    string    `json:"why,omitempty" doc:"Why it is not linked: no-answer, bad-answer, other-driver, no-edge, ..."`
	At     time.Time `json:"at,omitzero" doc:"The time of the plant of what it was last heard to do, which is old if lost."`
	Scale  float64   `json:"scale,omitempty" doc:"How fast its time went then, 0 where it stood."`
}

// Old is a pod that does not answer, and so what the plant tells of it is of an earlier instant.
type Old struct {
	Pod    string    `json:"pod" doc:"Its name."`
	At     time.Time `json:"at" doc:"The instant that it is told as of."`
	Things []string  `json:"things" doc:"What is in it, each as kind and name, as 'device r1/n1'."`
}

// Outside is what the plant has for whoever works out its devices that are outside, and what those last said.
type Outside struct {
	Next map[string]edgeapi.In  `json:"next" doc:"By device outside, what it is given in the next step."`
	Caps map[string]float64     `json:"caps" doc:"By device outside that a program caps, the W that it may draw."`
	Told map[string]edgeapi.Out `json:"told" doc:"By device outside, what the plant goes by."`
}

// Loaded is what there is in a plant that was loaded.
type Loaded struct {
	Feeds    []string           `json:"feeds"`
	PDUs     []string           `json:"pdus"`
	Devices  []string           `json:"devices"`
	Outside  []string           `json:"outside" doc:"The devices that somebody outside says what they do."`
	Rooms    []string           `json:"rooms"`
	Loops    []string           `json:"loops"`
	Capping  []string           `json:"capping"`
	Jobs     []string           `json:"jobs"`
	Probes   []string           `json:"probes"`
	Unused   []string           `json:"unused" doc:"Feeds that nothing hangs on."`
	Unmoving []string           `json:"unmoving" doc:"Fans that move no air."`
	Aside    []string           `json:"aside" doc:"Which devices in racks take the air of the room, as no file has their stops."`
	From     map[plant.From]int `json:"from" doc:"How many numbers of the file come from where."`
	Stated   []plant.Stated     `json:"stated" doc:"The same, by place."`
	Invented []plant.Filled     `json:"invented" doc:"The numbers that nobody states, and so are invented."`
	Carried  bool               `json:"carried" doc:"Whether it goes on from the state of the plant before."`
	Unlinked []string           `json:"unlinked,omitempty" doc:"Links that are let go, as the plant has no such device."`
	Kept     []string           `json:"kept" doc:"The things that go on as they were, each as kind and name, as 'feed a'."`
	New      []string           `json:"new" doc:"Those that were not there, and begin at rest."`
	Gone     []string           `json:"gone" doc:"Those that are no longer there. Their state and their heat are dropped."`
	Other    []string           `json:"other" doc:"Those that are something else now, and begin at rest."`
	Rests    bool               `json:"rests" doc:"Whether it began at rest. false where it comes to none, and for one carried."`
}

// Load is a plant as the roost resolves it. It goes on from the state of the plant that runs, unless it is to begin anew.
type Load struct {
	Plant *plantfile.Plant `json:"plant"`
	Step  *float64         `json:"step,omitempty"` // of the model, in seconds, in place of the plant's
	Anew  bool             `json:"anew,omitempty"`
}

// Act is something that is done to the plant, as an act of updraft.
type Act struct {
	Do string   `json:"do" doc:"What is done, as 'feed/off'."`
	Of string   `json:"of" doc:"What it is done to. It may have ranges."`
	To *float64 `json:"to,omitempty" doc:"The number that some acts take."`
}

// Step is one step of a driven plant. The acts come first, then the time passes.
type Step struct {
	Number  uint64  `json:"number" doc:"From 1, one more than the last. The last again is answered as before." minimum:"1"`
	Seconds float64 `json:"seconds" doc:"How long the step is." minimum:"0.000001" maximum:"86400"`
	Acts    []Act   `json:"acts,omitempty" maxItems:"10000"`

	Told map[string]edgeapi.Out `json:"told,omitempty" doc:"By device outside, what it does. It holds until told anew."`
}

// Stepped is what came of a step, and what each device outside is given in the next.
type Stepped struct {
	Number  uint64    `json:"number"`
	Now     time.Time `json:"now"`
	Seconds float64   `json:"seconds" doc:"The time of the plant, by which 'events' are dated."`
	Seq     uint64    `json:"seq"`
	Outside
	Feeds  map[string]bool `json:"feeds" doc:"Which feeds have power."`
	Pumps  map[string]int  `json:"pumps" doc:"By loop, how many pumps run."`
	Events []plant.Event   `json:"events" doc:"What happened in the step."`
}

// Told is what the devices outside a plant that is not stepped do.
type Told struct {
	Told map[string]edgeapi.Out `json:"told" doc:"By device outside. It holds until told anew."`
}

// WhatIf asks what would be dark after some acts.
type WhatIf struct {
	Acts []Act `json:"acts" maxItems:"10000"`
}

// Would is what would have power.
type Would struct {
	Feeds   map[string]bool `json:"feeds"`
	Devices map[string]bool `json:"devices"`
	Pumps   map[string]int  `json:"pumps" doc:"By loop, how many pumps would run."`
}

// Done is when an act was done.
type Done struct {
	At time.Time `json:"at" doc:"The instant that it was done at."`
}

// The kinds of changes.
const (
	ChangeAct      = "act"
	ChangeEvent    = "event"
	ChangeLoaded   = "loaded"
	ChangeRestored = "restored"
	ChangeRefused  = "refused"
	ChangeLate     = "late"
	ChangeStands   = "stands"
	ChangePodLost  = "pod-lost" // of a hall, as the next one
	ChangePodBack  = "pod-back"
	ChangeHallLost = "hall-lost" // of a pod, as the next one
	ChangeHallBack = "hall-back"
	ChangeNoParent = "no-parent" // of a driven plant
	ChangeLinkLost = "link-lost" // a linked device is not heard, as the next one that it is again
	ChangeLinkBack = "link-back"
	ChangeApart    = "apart" // the time of a linked device goes at another speed than that of the plant, on or off
)

// The keys of stands, no-parent and apart, which tell both that it begins and that it is over.
const (
	On  = "on"
	Off = "off"
)

// Change is one thing that happened.
type Change struct {
	Seq    uint64    `json:"seq" doc:"Its number."`
	At     time.Time `json:"at" doc:"When."`
	Kind   string    `json:"kind" doc:"act, event, loaded, restored, refused, late, stands, no-parent, pod-lost, pod-back, ..."`
	Key    string    `json:"key,omitempty" doc:"The verb of an act, what happened in the plant, or on or off."`
	Of     string    `json:"of,omitempty" doc:"What it happened to."`
	To     *float64  `json:"to,omitempty" doc:"The number of an act."`
	ActID  int       `json:"actId,omitempty" doc:"The number of an act that was scheduled."`
	Reason string    `json:"reason,omitempty" doc:"Why an act that waited was refused."`
	// Of the event aisle/burst alone.
	Pressure float64 `json:"pressure,omitempty" doc:"Pa against the room under which a containment gave way."`
}

// Entry is an act that waits.
type Entry struct {
	ID   int       `json:"id"`
	Due  time.Time `json:"due"`
	Acts []Act     `json:"acts"`
}

// Schedule is the acts that wait.
type Schedule struct {
	Now     time.Time `json:"now"`
	Entries []Entry   `json:"entries" doc:"The next one first."`
}

// Snapshot is all of the plant at one instant. Only the program reads what is in it.
type Snapshot struct {
	Snapshot []byte `json:"snapshot"`
}

// Taken is a snapshot as it was taken.
type Taken struct {
	Snapshot []byte    `json:"snapshot"`
	At       time.Time `json:"at"`
	Seq      uint64    `json:"seq" doc:"The number of the newest change that is in it."`
}
