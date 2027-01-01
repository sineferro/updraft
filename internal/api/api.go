// SPDX-License-Identifier: Apache-2.0

// Package api serves the operator API of a plant that runs by itself. It decides nothing: what is so and what may be done is the
// host's. The table in calls.go is all that it has, and package operator makes the API and its document of that.
package api

import (
	"context"
	"encoding/json/v2"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"reflect"

	"github.com/danielgtaylor/huma/v2"
	"github.com/sineferro/libhootl/api/endpoint"
	"github.com/sineferro/libhootl/api/eventlog"
	"github.com/sineferro/libhootl/api/operator"

	"github.com/sineferro/updraft/internal/host"
	"github.com/sineferro/updraft/plantapi"
)

// Serve answers at the endpoint until ctx ends, and closes it.
func Serve(ctx context.Context, at *endpoint.Server, h *host.Host, log *slog.Logger) error {
	return at.Serve(ctx, (&server{h, log}).handler(at.Tokens()))
}

func (s *server) handler(t operator.Tokens) http.Handler { return s.api().Handler(t) }

// Document is the OpenAPI document of the API.
func Document() any { return (&server{}).api().Document() }

type server struct {
	host *host.Host
	log  *slog.Logger
}

// reasons are the words of the refusals, each with its status and what it says to a client.
var reasons = map[string]operator.Reason{
	"bad-body": {Status: http.StatusBadRequest, Text: "The call is not as it is to be: a member is missing, unknown or of " +
		"another type, or a value is out of its range."},
	"no-plant":  {Status: http.StatusConflict, Text: "There is no plant yet. Load one."},
	"bad-plant": {Status: http.StatusBadRequest, Text: "The plant is wrong. `detail` has the place."},
	"invalid": {Status: http.StatusBadRequest, Text: "There is nothing of that name, or it cannot take the act or the value. " +
		"`detail` says which."},
	"no-entry":      {Status: http.StatusBadRequest, Text: "This run has given no act that number."},
	"past":          {Status: http.StatusBadRequest, Text: "The instant has passed."},
	"no-act":        {Status: http.StatusBadRequest, Text: "There is no such act, or it is none that can wait."},
	"not-snapshot":  {Status: http.StatusBadRequest, Text: "The snapshot is broken, or is none."},
	"other-version": {Status: http.StatusBadRequest, Text: "The snapshot is of another version of the format."},
	"not-pending":   {Status: http.StatusConflict, Text: "The act was done, refused or taken back."},
	"other-site":    {Status: http.StatusConflict, Text: "The snapshot is of another plant, or of one wired another way."},
	"too-many":      {Status: http.StatusConflict, Text: "As many acts wait as may."},
	"conflict":      {Status: http.StatusConflict, Text: "The line is not the last again, nor a newer one."},
	"free":          {Status: http.StatusConflict, Text: "The plant goes by its own clock, and no parent's line."},
	"driven":        {Status: http.StatusConflict, Text: "A parent drives the plant."},
	"not-driven":    {Status: http.StatusConflict, Text: "The plant goes by its own clock."},
	"out-of-step": {Status: http.StatusConflict, Text: "The step is not the last again with the same body, nor the next. " +
		"`expected` has the number of the next."},
}

func refusals(words ...string) (all []operator.Reason) {
	for _, word := range words {
		r := reasons[word]
		r.Word = word
		all = append(all, r)
	}
	return all
}

// refusal is what is refused with: an operator.Refusal, with what only some have.
type refusal struct {
	operator.Refusal
	Expected uint64 `json:"expected,omitzero" doc:"With 'out-of-step': the number that is expected."`
}

func refuse(err error) huma.StatusError {
	if r, is := errors.AsType[*host.Refused](err); is {
		no := operator.Refusal{Status: reasons[r.Word].Status, Reason: r.Word, Detail: r.Detail}
		return refusal{Refusal: no, Expected: r.Expected}
	}
	return operator.Refusal{Status: http.StatusInternalServerError, Reason: operator.InternalError}
}

const about = "The operator API of a plant that updraft runs by itself. Every instant is in RFC 3339 and UTC. " +
	"A member of a body that is null counts as left out. An answer may have members that this document does not.\n\n" +
	"A refusal has a `reason`, in fixed words. A path that the API does not have is answered " +
	"with 404 `no-route`, and a method " +
	"that a path does not take with 405 `no-method`."

func (s *server) api() *operator.API {
	c := s.config()
	c.Calls = s.calls()
	return operator.New(c)
}

func (s *server) config() operator.Config {
	return operator.Config{
		Info: huma.Info{Title: "updraft operator API", Version: "v0", Description: about,
			License: &huma.License{Name: "Apache-2.0", Identifier: "Apache-2.0"}},
		Token:    "The token of the file that `updraft serve` names as `tokenFile`.",
		ReadOnly: "A token of the file of `--read-token-file`.",
		Groups:   groups,
		Names: map[reflect.Type]string{
			reflect.TypeFor[refusal]():                           "Reason",
			reflect.TypeFor[eventlog.Changes[plantapi.Change]](): "Changes",
			reflect.TypeFor[plantapi.Status]():                   "ServiceStatus",
			reflect.TypeFor[plantapi.Plant]():                    "PlantNow",
		},
		Refusal: refusal{},
		Refuse:  refuse,
		Write:   s.write,
	}
}

func (s *server) write(w io.Writer, v any) error {
	err := json.MarshalWrite(w, v, json.Deterministic(true))
	if err != nil {
		s.log.Error("an answer of the API cannot be written as JSON", "error", err)
	}
	return err
}
