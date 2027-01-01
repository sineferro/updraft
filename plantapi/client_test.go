// SPDX-License-Identifier: Apache-2.0

package plantapi_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/sineferro/libhootl/clock"

	"github.com/sineferro/updraft/plantapi"
)

// A later server may say more than this client knows of, in any of its answers and refusals.
func TestAnswersAreOpen(t *testing.T) {
	answers := map[string]string{
		"/v0/status": `{"mode":"free","why":["unheard-of"],"standIns":["unheard-of"],"unheard":{"of":1}}`,
		"/v0/changes": `{"changes":[{"seq":1,"kind":"unheard-of","key":"unheard-of","reason":"unheard-of","unheard":true}],` +
			`"seq":1,"unheard":[]}`,
		"/v0/plant/step": `{"number":1,"events":[{"at":1,"what":"unheard-of","of":"x","unheard":1}],"unheard":1}`,
		"/v0/plant":      `{"plant":{"seconds":1,"unheard":{},"feeds":{"a":{"live":true,"unheard":1}}}}`,
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if answer, has := answers[r.URL.Path]; has {
			io.WriteString(w, answer)
			return
		}
		w.WriteHeader(http.StatusTeapot)
		io.WriteString(w, `{"reason":"unheard-of","unheard":1}`)
	}))
	defer srv.Close()
	c, err := plantapi.Dial(srv.URL, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	ctx := t.Context()
	if st, err := c.Status(ctx); err != nil || st.Mode != plantapi.Free || len(st.Why) != 1 {
		t.Errorf("status %+v: %v", st, err)
	}
	if got, err := c.Changes(ctx, 0, 0); err != nil || len(got.Changes) != 1 || got.Changes[0].Kind != "unheard-of" {
		t.Errorf("changes %+v: %v", got, err)
	}
	if got, err := c.Step(ctx, plantapi.Step{Number: 1, Seconds: 1}); err != nil || len(got.Events) != 1 {
		t.Errorf("step %+v: %v", got, err)
	}
	if got, err := c.Plant(ctx); err != nil || !got.Plant.Feeds["a"].Live {
		t.Errorf("plant %+v: %v", got, err)
	}
	err = c.Check(ctx, nil)
	if no, is := errors.AsType[*plantapi.Refusal](err); !is || no.Reason != "unheard-of" || no.Status != http.StatusTeapot {
		t.Errorf("a refusal: %v", err)
	}
}

// A plant may take longer to load, step or carry than the usual limit of a call, which is ten seconds. So may each call that
// waits for a step, where a pod hangs in that.
func TestLongCallsHaveAMinute(t *testing.T) {
	arrived := make(chan chan struct{}) // one answer for each call, as one that ended may still be waiting here
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		answer := make(chan struct{})
		arrived <- answer
		select {
		case <-answer:
			io.WriteString(w, `{}`)
		case <-r.Context().Done():
		}
	}))
	defer srv.Close()
	base := clock.NewDriven(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	c, err := plantapi.DialBy(srv.URL, base)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	calls := map[string]struct {
		long bool
		do   func(context.Context) error
	}{
		"status":   {false, func(ctx context.Context) error { _, err := c.Status(ctx); return err }},
		"clock":    {false, func(ctx context.Context) error { _, err := c.Clock(ctx); return err }},
		"plant":    {true, func(ctx context.Context) error { _, err := c.Plant(ctx); return err }},
		"act":      {true, func(ctx context.Context) error { _, err := c.Do(ctx, plantapi.Act{Do: "feed/off"}); return err }},
		"tell":     {true, func(ctx context.Context) error { return c.Tell(ctx, nil) }},
		"cancel":   {true, func(ctx context.Context) error { return c.Cancel(ctx, 1) }},
		"load":     {true, func(ctx context.Context) error { _, err := c.Load(ctx, plantapi.Load{}); return err }},
		"step":     {true, func(ctx context.Context) error { _, err := c.Step(ctx, plantapi.Step{}); return err }},
		"snapshot": {true, func(ctx context.Context) error { _, err := c.Snapshot(ctx); return err }},
		"restore":  {true, func(ctx context.Context) error { return c.Restore(ctx, nil) }},
		"check":    {true, func(ctx context.Context) error { return c.Check(ctx, nil) }},
	}
	for name, call := range calls {
		ended := make(chan error, 1)
		go func() { ended <- call.do(t.Context()) }()
		answer := <-arrived
		base.Advance(59 * time.Second)
		if call.long {
			close(answer)
		}
		if err := <-ended; call.long != (err == nil) || !call.long && !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("%s, answered after 59 s: %v", name, err)
		}
	}
}
