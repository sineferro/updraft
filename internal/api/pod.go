// SPDX-License-Identifier: Apache-2.0

package api

import (
	"context"
	"log/slog"
	"reflect"

	"github.com/danielgtaylor/huma/v2"
	"github.com/sineferro/libhootl/api/endpoint"
	"github.com/sineferro/libhootl/api/operator"

	"github.com/sineferro/updraft/internal/host"
	"github.com/sineferro/updraft/internal/podapi"
	"github.com/sineferro/updraft/plantapi"
)

const mostPod = mostPlant + mostSnapshot

// ServePod answers for a pod at the endpoint until ctx ends, and closes it.
func ServePod(ctx context.Context, at *endpoint.Server, p *host.Pod, log *slog.Logger) error {
	return at.Serve(ctx, (&podServer{p, log}).api().Handler(at.Tokens()))
}

// PodDocument is the OpenAPI document of a pod.
func PodDocument() any { return (&podServer{}).api().Document() }

type podServer struct {
	pod *host.Pod
	log *slog.Logger
}

func (s *podServer) api() *operator.API {
	c := (&server{log: s.log}).config()
	c.Info = huma.Info{Title: "updraft pod API", Version: "v0", License: c.Info.License,
		Description: "What a hall asks of a pod that `updraft serve --as-pod` runs. What a hall and a pod tell each other " +
			"in `said` and `part` is between two programs of one version, and no part of the contract.\n\n" + refusalsAbout}
	c.Groups = []*huma.Tag{groups[0], {Name: groupPod, Description: "The pod, and its rounds with its hall."}}
	c.Calls = s.calls()
	c.Refusal, c.Names[reflect.TypeFor[numbered]()] = numbered{}, "Reason" // it answers no questions
	return operator.New(c)
}

const groupPod = "Pod"

func (s *podServer) calls() []operator.Call {
	return []operator.Call{
		{
			Method: "GET", Path: "/v0/openapi.json", ID: "openapi", Group: groupRun, Summary: "This document",
			Text: "Gives the OpenAPI document of the API as this program has it.", Readers: true,
			Do: operator.Reference(),
		},
		{
			Method: "GET", Path: "/v0/status", ID: "status", Group: groupRun, Summary: "The service", Readers: true,
			Text: "Gives the run and whether it can be trusted. `no-parent` says that the hall is not heard.",
			Do:   operator.Gives(func(context.Context, *struct{}) (plantapi.Status, error) { return s.pod.Status(), nil }),
		},
		{
			Method: "GET", Path: "/v0/changes", ID: "changes", Group: groupRun, Summary: "What changed since", Readers: true,
			Text:    "Gives the changes after a number, oldest first: what was loaded, events, `hall-lost` and `hall-back`.",
			Refuses: refusals("bad-body"),
			Do:      operator.Changes(s.pod.Changes),
		},
		{
			Method: "GET", Path: "/v0/pod", ID: "pod", Group: groupPod, Summary: "What the pod has",
			Text: "Gives the pod as it is after its last step. Of an empty one the name is empty.",
			Do:   operator.Gives(func(context.Context, *struct{}) (podapi.Pod, error) { return s.pod.Part() }),
		},
		{
			Method: "POST", Path: "/v0/pod/load", ID: "pod-load", Group: groupPod, Summary: "Become a pod", Size: mostPod,
			Text: "Has this be a pod of a plant, and go on from a part. The next message has the number 1. The last load again " +
				"does nothing. A pod takes one hall at a time: another is refused until that says that it ends, or is not " +
				"heard any more.",
			Example: `{"of": "1", "hall": "RUN", "pod": "hall/p1", "load": 1, "plant": "{}", "parts": ["hall/p1"], ` +
				`"part": "e30=", "scale": 1}`,
			Refuses: refusals("bad-body", "bad-plant", "not-snapshot", "other-hall", "other-part"),
			Do: operator.Does(func(_ context.Context, in *operator.Body[podapi.Load]) error {
				return s.pod.Load(in.Body)
			}),
		},
		{
			Method: "POST", Path: "/v0/pod/round", ID: "pod-round", Group: groupPod, Summary: "A message within a step",
			Size: mostStep,
			Text: "Takes what the hall says: `begin`, then `reply` as often as need be, then `end`. Nothing is done for good " +
				"before `end`, and `undo` takes back all of one step. The last number with the same body gets the same answer.",
			Example: `{"of": "1", "hall": "RUN", "pod": "hall/p1", "load": 1, "number": 1, "step": 1, "do": "begin", ` +
				`"scale": 1, "said": {"seconds": 1}}`,
			Refuses: refusals("bad-body", "invalid", "no-pod", "out-of-step", "other-hall", "other-part"),
			Do: operator.Gives(func(_ context.Context, in *operator.Body[podapi.Round]) (podapi.Answer, error) {
				return s.pod.Round(in.Body)
			}),
		},
		{
			Method: "POST", Path: "/v0/pod/hears", ID: "pod-hears", Group: groupPod, Summary: "The hall is there",
			Text:    "Says that the hall is there though it has no step to do, and how fast its time goes, or that it ends.",
			Example: `{"of": "1", "hall": "RUN", "pod": "hall/p1", "load": 1, "scale": 1}`,
			Refuses: refusals("bad-body", "no-pod", "other-hall", "other-part"),
			Do: operator.Does(func(_ context.Context, in *operator.Body[podapi.Hears]) error {
				return s.pod.Hears(in.Body)
			}),
		},
	}
}
