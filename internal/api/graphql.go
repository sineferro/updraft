// SPDX-License-Identifier: Apache-2.0

package api

import (
	"context"
	"encoding/json"
	"time"

	"github.com/sineferro/libhootl/api/gqlcall"
	"github.com/sineferro/libhootl/api/operator"

	"github.com/sineferro/updraft/internal/graph"
	"github.com/sineferro/updraft/internal/link"
)

func (s *server) ask(ctx context.Context, text, operation string, variables map[string]any) (json.RawMessage, gqlcall.Moment,
	error) {
	v := s.host.View()
	known := graph.Known{Why: v.Why, Old: map[string]string{}, Links: map[string]graph.Link{}}
	for _, old := range v.Old {
		for _, thing := range old.Things {
			known.Old[thing] = old.At.Format(time.RFC3339Nano)
		}
	}
	for _, l := range v.Links {
		one := graph.Link{State: l.State, Why: l.Why, Scale: l.Scale}
		if !l.At.IsZero() {
			one.At = l.At.Format(time.RFC3339Nano)
		}
		if known.Links[l.Device] = one; l.State != link.Linked && one.At != "" {
			known.Old["device "+l.Device] = one.At // what is told of it is what it was last heard to do
		}
	}
	data, err := s.graph.Ask(ctx, v.Model, v.State, v.Output, known, text, operation, variables)
	return data, gqlcall.Moment{Run: s.host.Status().Run, Now: v.At, Seq: v.Seq}, err
}

// questions is the calls that ask in GraphQL.
func (s *server) questions() []operator.Call {
	c := gqlcall.Config{
		Group: groupPlant, Summary: "Ask what hangs on what",
		Text: "Answers a question in GraphQL about what hangs on what in the plant, and how it is. " +
			"[The schema](schema.graphql) has what can be asked. Nothing can be changed. All of an answer is of one moment, " +
			"which is in `extensions`. A refusal has `errors` as GraphQL has them beside its `reason`.",
		Example: `{"query": "{feed(name: \"a\") {devices {name}}}"}`,
	}
	if s.graph != nil {
		c.Ask = s.ask
	}
	return gqlcall.Calls(c)
}
