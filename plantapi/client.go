// SPDX-License-Identifier: Apache-2.0

package plantapi

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/sineferro/libhootl/api/client"

	"github.com/sineferro/updraft/edgeapi"
)

const (
	// MaxAnswer is the most bytes of an answer, and so of a snapshot.
	MaxAnswer = 16 << 20
	// longLimit is for the calls that work out or carry a whole plant, or wait for that.
	longLimit = time.Minute
)

// Refusal is a call that the service refused.
type Refusal = client.Refusal

// Client asks a service. A call whose context has no deadline gets one of a minute, as it may have to wait for a step in which a
// pod hangs, and Status and Clock, which never do, one of ten seconds. A context of clock.WithTimeout has no deadline, so there
// the shorter of the two counts.
type Client struct{ api *client.Client }

// Dial is a client of the service at address, as its ready line has it: unix:/path, http://host:port or https://host:port. It
// does not connect yet. The token is asked for at each request. config is for an https address, nil to trust what the system
// trusts.
func Dial(address string, token func() string, config *tls.Config) (*Client, error) {
	return dial(client.Config{Address: address, Token: token, TLS: config, MaxAnswer: MaxAnswer})
}

func dial(c client.Config) (*Client, error) {
	api, err := client.Dial(c)
	if err != nil {
		return nil, err
	}
	return &Client{api}, nil
}

// Close ends the connections that no request uses.
func (c *Client) Close() { c.api.Close() }

func get[T any](ctx context.Context, c *Client, path string) (of T, err error) {
	return of, c.long(ctx, http.MethodGet, path, nil, &of)
}

func post[T any](ctx context.Context, c *Client, path string, body any) (of T, err error) {
	return of, c.long(ctx, http.MethodPost, path, body, &of)
}

// do is an act whose answer says no more than that it was done.
func (c *Client) do(ctx context.Context, path string, body any) error {
	return c.long(ctx, http.MethodPost, path, body, nil)
}

// long is a call that may have to wait for a step. answer may be nil.
func (c *Client) long(ctx context.Context, method, path string, body, answer any) error {
	return c.api.Do(ctx, client.Call{Method: method, Path: "/v0/" + path, Body: body, Limit: longLimit}, answer)
}

// Status is the service.
func (c *Client) Status(ctx context.Context) (Status, error) {
	return client.Get[Status](ctx, c.api, "/v0/status", nil)
}

// Clock is the time of the service.
func (c *Client) Clock(ctx context.Context) (Clock, error) {
	return client.Get[Clock](ctx, c.api, "/v0/clock", nil)
}

// Scale sets how fast the time of a free service goes.
func (c *Client) Scale(ctx context.Context, scale float64) (Clock, error) {
	return post[Clock](ctx, c, "clock/scale", struct {
		Scale float64 `json:"scale"`
	}{scale})
}

// Line has a driven service go by a line until its next step or line.
func (c *Client) Line(ctx context.Context, l Line) (Clock, error) {
	return post[Clock](ctx, c, "clock/line", l)
}

// Plant is all that goes on in the plant.
func (c *Client) Plant(ctx context.Context) (Plant, error) { return get[Plant](ctx, c, "plant") }

// Load replaces the plant.
func (c *Client) Load(ctx context.Context, l Load) (of Loaded, err error) {
	// The plant as the roost writes it, whatever the client's encoder would make of its tags.
	p, err := json.Marshal(l.Plant)
	if err != nil {
		return of, err
	}
	return of, c.long(ctx, http.MethodPost, "plant/load", struct {
		Plant json.RawMessage `json:"plant"`
		Step  *float64        `json:"step,omitempty"`
		Anew  bool            `json:"anew,omitempty"`
	}{p, l.Step, l.Anew}, &of)
}

// Step is a step of a driven service.
func (c *Client) Step(ctx context.Context, s Step) (of Stepped, err error) {
	return of, c.long(ctx, http.MethodPost, "plant/step", s, &of)
}

// Tell says what devices outside do, of a free plant or of a driven one with a line.
func (c *Client) Tell(ctx context.Context, told map[string]edgeapi.Out) error {
	return c.do(ctx, "plant/told", Told{told})
}

// WhatIf says what would have power after some acts.
func (c *Client) WhatIf(ctx context.Context, acts ...Act) (Would, error) {
	return post[Would](ctx, c, "plant/what-if", WhatIf{acts})
}

type actBody struct {
	Of string   `json:"of"`
	To *float64 `json:"to,omitempty"`
}

// Do does an act now.
func (c *Client) Do(ctx context.Context, a Act) (Done, error) {
	return post[Done](ctx, c, a.Do, actBody{a.Of, a.To})
}

// Later has an act done after a time, and gives its number.
func (c *Client) Later(ctx context.Context, after time.Duration, a Act) (int, error) {
	of, err := post[struct {
		ID int `json:"id"`
	}](ctx, c, "schedule/add", struct {
		Act   string  `json:"act"`
		Body  actBody `json:"body"`
		After string  `json:"after"`
	}{strings.ReplaceAll(a.Do, "/", "-"), actBody{a.Of, a.To}, after.String()})
	return of.ID, err
}

// Schedule is the acts that wait.
func (c *Client) Schedule(ctx context.Context) (Schedule, error) {
	return get[Schedule](ctx, c, "schedule")
}

// Cancel takes back an act that waits.
func (c *Client) Cancel(ctx context.Context, id int) error {
	return c.do(ctx, "schedule/clear", struct {
		ID int `json:"id"`
	}{id})
}

// Changes is what happened after a number, and waits for some as long as wait says, a minute at most.
func (c *Client) Changes(ctx context.Context, after uint64, wait time.Duration) (Changes, error) {
	return client.Changes[Changes](ctx, c.api, "/v0/changes", after, wait)
}

// Changes is a part of what happened.
type Changes struct {
	Run     string   `json:"run"`
	Changes []Change `json:"changes"`
	Seq     uint64   `json:"seq"`
	Whole   bool     `json:"whole"`
}

// Snapshot is all of the plant at one instant.
func (c *Client) Snapshot(ctx context.Context) (of Taken, err error) {
	return of, c.long(ctx, http.MethodPost, "snapshot", nil, &of)
}

// Restore has the plant be as in a snapshot.
func (c *Client) Restore(ctx context.Context, snapshot []byte) error {
	return c.long(ctx, http.MethodPost, "restore", Snapshot{snapshot}, nil)
}

// Check refuses what Restore would refuse.
func (c *Client) Check(ctx context.Context, snapshot []byte) error {
	return c.long(ctx, http.MethodPost, "restore/check", Snapshot{snapshot}, nil)
}
