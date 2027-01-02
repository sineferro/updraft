// SPDX-License-Identifier: Apache-2.0

package edgeapi_test

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/sineferro/updraft/edgeapi"
)

// The three calls, their token, the refusal with the number to go on with, and an answer that is too long.
func TestTheClientAsksThreeCalls(t *testing.T) {
	var asked []string
	long := false
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		asked = append(asked, r.Method+" "+r.URL.Path+" "+r.Header.Get("Authorization"))
		switch {
		case long:
			io.WriteString(w, `{"run":"`+strings.Repeat("x", edgeapi.MaxAnswer)+`"}`) //nolint:errcheck // a test
		case r.Method == http.MethodGet:
			io.WriteString(w, `{"run":"r","more":1}`) //nolint:errcheck // a test
		case r.URL.Path == "/v0/edge/leave" && string(body) == `{"driver":"p"}`:
			w.WriteHeader(http.StatusNoContent)
		default:
			w.WriteHeader(http.StatusConflict)
			io.WriteString(w, `{"reason":"out-of-step","expected":7}`) //nolint:errcheck // a test
		}
	}))
	defer s.Close()
	c, err := edgeapi.Dial(s.URL, func() string { return "t" }, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if of, err := c.Edge(t.Context()); err != nil || of.Run != "r" {
		t.Errorf("edge: %+v %v", of, err)
	}
	_, err = c.Step(t.Context(), step(t))
	if no, is := errors.AsType[*edgeapi.Refusal](err); !is || no.Reason != edgeapi.OutOfStep || no.Expected != 7 {
		t.Errorf("step: %v", err)
	}
	if err := c.Leave(t.Context(), "p"); err != nil {
		t.Errorf("leave: %v", err)
	}
	want := []string{"GET /v0/edge Bearer t", "POST /v0/edge/step Bearer t", "POST /v0/edge/leave Bearer t"}
	if !slices.Equal(asked, want) {
		t.Errorf("asked %q", asked)
	}
	long = true
	if _, err := c.Edge(t.Context()); err == nil {
		t.Error("an answer over the bound is taken")
	}
}
