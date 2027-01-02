// SPDX-License-Identifier: Apache-2.0

package api

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/sineferro/libhootl/api/eventlog"
	"github.com/sineferro/libhootl/api/operator"

	"github.com/sineferro/updraft/plant"
	"github.com/sineferro/updraft/plantapi"
)

const (
	groupRun       = "Run"
	groupPlant     = "Plant"
	groupActs      = "Acts"
	groupSchedule  = "Schedule"
	groupSnapshots = "Snapshots"

	mostPlant    = 8 << 20 // a plant of 4096 devices takes a small part of it
	mostStep     = 4 << 20
	mostSnapshot = 16 << 20
)

var groups = []*huma.Tag{
	{Name: groupRun, Description: "The service, its time and what happened."},
	{Name: groupPlant, Description: "The plant: what goes on in it, and its steps."},
	{Name: groupActs, Description: "What is done to the plant. Each is done now, or at an instant by `schedule/add`."},
	{Name: groupSchedule, Description: "The acts that are for later."},
	{Name: groupSnapshots, Description: "All that there is at one instant."},
}

type (
	ofBody struct {
		Of string `json:"of" doc:"What it is done to. It may have ranges."`
	}
	toBody struct {
		Of string  `json:"of" doc:"What it is done to. It may have ranges."`
		To float64 `json:"to" doc:"The number."`
	}
	loadBody struct {
		Plant json.RawMessage `json:"plant" doc:"A plant as the roost resolves it, which 'roost plant NAME --json' prints."`
		Step  *float64        `json:"step,omitempty" doc:"The longest step of the model, in seconds, in place of the plant's."`
		Anew  bool            `json:"anew,omitempty" doc:"Begin at rest, whatever ran before."`
	}
	scaleBody struct {
		Scale float64 `json:"scale" doc:"0, or 0.001 to 1000." minimum:"0" maximum:"1000"`
	}
	restored struct {
		At time.Time `json:"at" doc:"The instant that it was restored at."`
	}
)

// calls is every call of the API.
func (s *server) calls() []operator.Call {
	all := []operator.Call{
		{
			Method: "GET", Path: "/v0/openapi.json", ID: "openapi", Group: groupRun, Summary: "This document",
			Text: "Gives the OpenAPI document of the API as this program has it.", Readers: true,
			Do: operator.Reference(),
		},
		{
			Method: "GET", Path: "/v0/status", ID: "status", Group: groupRun, Summary: "The service", Readers: true,
			Text: "Gives the run, whether the plant is free or driven, the time and whether the run can be trusted.",
			Do: operator.Gives(func(context.Context, *struct{}) (plantapi.Status, error) {
				return s.host.Status(), nil
			}),
		},
		{
			Method: "GET", Path: "/v0/clock", ID: "clock", Group: groupRun, Summary: "The time", Readers: true,
			Text: "Gives the time and how fast it goes.",
			Do:   operator.Gives(func(context.Context, *struct{}) (plantapi.Clock, error) { return s.host.Clock(), nil }),
		},
		{
			Method: "POST", Path: "/v0/clock/scale", ID: "clock-scale", Group: groupRun, Summary: "Faster, slower or not at all",
			Text: "Sets how fast the time goes against real time. At 0 it stands.", Example: `{"scale": 2}`,
			Refuses: refusals("bad-body", "driven"),
			Do: operator.Gives(func(_ context.Context, in *operator.Body[scaleBody]) (plantapi.Clock, error) {
				err := s.host.Scale(in.Body.Scale)
				return s.host.Clock(), err
			}),
		},
		{
			Method: "POST", Path: "/v0/clock/line", ID: "clock-line", Group: groupRun, Summary: "Set the time by a line",
			Text: "Has a driven plant go by `site + scale x (now - epoch)`, now being the computer's, until the next step " +
				"or line. The first line says where the time begins. From then on the time never goes back: it stands until a " +
				"line that is behind has reached it. The last line may be sent again. Changes of before the first line are " +
				"dated by the time of before it.",
			Example: `{"epoch": "2026-01-01T00:00:00Z", "site": "2026-01-01T00:00:00Z", "scale": 1, "number": 1}`,
			Refuses: refusals("bad-body", "free", "conflict"),
			Do: operator.Gives(func(_ context.Context, in *operator.Body[plantapi.Line]) (plantapi.Clock, error) {
				err := s.host.Line(in.Body)
				return s.host.Clock(), err
			}),
		},
		{
			Method: "GET", Path: "/v0/changes", ID: "changes", Group: groupRun, Summary: "What changed since", Readers: true,
			Text: "Gives the changes after a number, oldest first. At least the newest 10000 are kept. Where `whole` is false, " +
				"read the plant again. Each act that waited has one once it is done or refused, also if it changed nothing.",
			Refuses: refusals("bad-body"),
			Do:      operator.Changes(s.changes),
		},
		{
			Method: "GET", Path: "/v0/plant", ID: "plant", Group: groupPlant, Summary: "What goes on", Readers: true,
			Text: "Gives all that goes on in the plant at one instant, and the number of the newest change. Where pods do not " +
				"answer, `old` says what is of an earlier instant, and of which.",
			Do: operator.Gives(func(context.Context, *struct{}) (plantapi.Plant, error) { return s.host.Plant() }),
		},
		{
			Method: "POST", Path: "/v0/plant/load", ID: "plant-load", Group: groupPlant, Summary: "Another plant",
			Size: mostPlant,
			Text: "Replaces the plant. What the new one has in common with the old one goes on as it was, by name, and what " +
				"is new begins at rest, unless `anew` is true. The state and the heat of what is gone are dropped, and " +
				"each act that waits for it is among the changes as refused. A later " +
				"restart has the plant of the command line, or none.",
			Example: `{"plant": {"apiVersion": "roost/v1", "kind": "Plant"}}`,
			Refuses: refusals("bad-body", "bad-plant", "pod-lost"),
			Do: operator.Gives(func(_ context.Context, in *operator.Body[loadBody]) (plantapi.Loaded, error) {
				return s.host.LoadResolved(in.Body.Plant, in.Body.Step, in.Body.Anew)
			}),
		},
		{
			Method: "POST", Path: "/v0/plant/step", ID: "plant-step", Group: groupPlant, Summary: "A step of a driven plant",
			Size: mostStep,
			Text: "Does the acts, takes in what the devices outside are told to do, and lets the time pass. The last number " +
				"with the same body gets the same answer and nothing is done. A refused step changes nothing.",
			Example: `{"number": 1, "seconds": 1}`,
			Refuses: refusals("no-plant", "bad-body", "invalid", "linked", "not-driven", "out-of-step",
				"pod-lost"),
			Do: operator.Gives(func(_ context.Context, in *operator.Body[plantapi.Step]) (plantapi.Stepped, error) {
				return s.host.Step(in.Body)
			}),
		},
		{
			Method: "POST", Path: "/v0/plant/told", ID: "plant-told", Group: groupPlant, Size: mostStep,
			Summary: "What the devices outside do",
			Text: "Says what devices outside do, from the next step on, and until told anew. A driven plant takes it while " +
				"it goes by a line. Else its steps say it.",
			Example: `{"told": {}}`,
			Refuses: refusals("bad-body", "invalid", "driven", "linked"),
			Do: operator.Does(func(_ context.Context, in *operator.Body[plantapi.Told]) error {
				return s.host.Tell(in.Body.Told)
			}),
		},
		{
			Method: "POST", Path: "/v0/plant/what-if", ID: "plant-what-if", Group: groupPlant, Readers: true,
			Summary: "What would be dark", Size: mostStep,
			Text:    "Says which feeds, devices and pumps would have power after some acts. It changes nothing.",
			Example: `{"acts": [{"do": "feed/off", "of": "a"}]}`,
			Refuses: refusals("no-plant", "bad-body", "invalid"),
			Do: operator.Gives(func(_ context.Context, in *operator.Body[plantapi.WhatIf]) (plantapi.Would, error) {
				return s.host.WhatIf(in.Body.Acts)
			}),
		},
	}
	for _, verb := range plant.Verbs() {
		all = append(all, s.verb(verb))
	}
	return append(append(all, s.rest()...), s.questions()...)
}

// verb is the call of one kind of act.
func (s *server) verb(v plant.Help) operator.Call {
	do, name := string(v.Do), strings.ReplaceAll(string(v.Do), "/", "-")
	text := "Of: " + v.Of + "."
	c := operator.Call{Method: http.MethodPost, Path: "/v0/" + do, ID: name, Group: groupActs, Summary: "Do " + do,
		Example: `{"of": "NAME"}`, Refuses: refusals("no-plant", "bad-body", "invalid", "pod-lost")}
	if v.To == "" {
		c.Do = act(s, func(b ofBody) plantapi.Act { return plantapi.Act{Do: do, Of: b.Of} })
	} else {
		text += " To: " + v.To + "."
		c.Example = `{"of": "NAME", "to": 1}`
		c.Do = act(s, func(b toBody) plantapi.Act { return plantapi.Act{Do: do, Of: b.Of, To: &b.To} })
	}
	c.Text = text
	return c
}

// act is a call that does what of makes of its body.
func act[B any](s *server, of func(B) plantapi.Act) operator.Doer {
	return operator.Act(func(_ context.Context, in *operator.Body[B]) (plantapi.Done, error) {
		at, err := s.host.Do(of(in.Body))
		return plantapi.Done{At: at}, err
	}, func(_ context.Context, at time.Time, in *operator.Body[B]) (operator.Due, error) {
		id, err := s.host.Later(at, of(in.Body))
		return operator.Due{ID: id, Due: at}, err
	})
}

// rest is the calls of the schedule and of snapshots.
func (s *server) rest() []operator.Call {
	return []operator.Call{
		{
			Method: "GET", Path: "/v0/schedule", ID: "schedule", Group: groupSchedule, Summary: "What waits", Readers: true,
			Text: "Gives the acts that wait, the next one first. A free plant does each at its instant, and a driven one " +
				"in the step that reaches it. One for what is in a pod that is lost waits on until that is back.",
			Refuses: refusals("no-plant"),
			Do:      operator.Gives(func(context.Context, *struct{}) (plantapi.Schedule, error) { return s.host.Schedule() }),
		},
		{
			Method: "POST", Path: "/v0/schedule/add", ID: "schedule-add", Group: groupSchedule,
			Summary: "Have an act done at an instant",
			Text: "Has an act be done `at` an instant or `after` a time. `act` is its path with dashes, " +
				"`body` what that takes.",
			Example: `{"act": "feed-off", "body": {"of": "a"}, "after": "10s"}`,
			Refuses: refusals("no-plant", "bad-body", "past", "no-act", "invalid", "too-many"),
			Do:      operator.Schedules(s.now),
		},
		{
			Method: "POST", Path: "/v0/schedule/clear", ID: "schedule-clear", Group: groupSchedule, Summary: "Take acts back",
			Text: "Takes back an act that waits, by its `id`, or `all` of them.", Example: `{"id": 1}`,
			Refuses: refusals("no-plant", "bad-body", "no-entry", "not-pending"),
			Do:      operator.Clears(s.cancel, s.clear),
		},
		{
			Method: "POST", Path: "/v0/snapshot", ID: "snapshot", Group: groupSnapshots, Summary: "Take a snapshot",
			Text:    "Gives the state of the plant and the acts that wait. Keep it as it is.",
			Refuses: refusals("no-plant", "pod-lost"),
			Do:      operator.Gives(func(context.Context, *struct{}) (plantapi.Taken, error) { return s.host.Snapshot() }),
		},
		{
			Method: "POST", Path: "/v0/restore", ID: "restore", Group: groupSnapshots, Summary: "Become a snapshot",
			Text: "Makes the plant as it was. The time goes on from where it is.", Size: mostSnapshot,
			Example: `{"snapshot": "e30="}`,
			Refuses: refusals("no-plant", "bad-body", "not-snapshot", "other-version", "other-site", "pod-lost"),
			Do: operator.Gives(func(_ context.Context, in *operator.Body[plantapi.Snapshot]) (restored, error) {
				at, err := s.host.Restore(in.Body.Snapshot)
				return restored{at}, err
			}),
		},
		{
			Method: "POST", Path: "/v0/restore/check", ID: "restore-check", Group: groupSnapshots, Readers: true,
			Summary: "Whether a snapshot would be taken", Size: mostSnapshot,
			Text: "Refuses what `restore` would refuse, and changes nothing.", Example: `{"snapshot": "e30="}`,
			Refuses: refusals("no-plant", "bad-body", "not-snapshot", "other-version", "other-site", "pod-lost"),
			Do: operator.Does(func(_ context.Context, in *operator.Body[plantapi.Snapshot]) error {
				return s.host.Check(in.Body.Snapshot)
			}),
		},
	}
}

// Of a server without a host only the document is asked for, which calls none of these.
func (s *server) now() time.Time      { return s.host.Now() }
func (s *server) cancel(id int) error { return s.host.Cancel(id) }
func (s *server) clear()              { s.host.Clear() }

func (s *server) changes(ctx context.Context, q eventlog.Query) (eventlog.Changes[plantapi.Change], error) {
	return s.host.Changes(ctx, q)
}
