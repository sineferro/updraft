// SPDX-License-Identifier: Apache-2.0

// Package podapi is what a hall and its pods say to each other, where each is a process of its own, and the client by which a
// hall says it. Both are of one version of updraft, so nobody else may rely on any of it.
package podapi

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"net/http"
	"time"

	"github.com/sineferro/libhootl/api/client"
)

// What a hall says to a pod in a step: see plant.Begin, room.Reply and plant.Done. Undo has the pod be as it was before the step.
const (
	Begin = "begin"
	Reply = "reply"
	End   = "end"
	Undo  = "undo"
)

// For is whom a message is for. A pod takes none that is for another.
type For struct {
	Of   string `json:"of" doc:"The digest of the plant."`
	Hall string `json:"hall" doc:"The run of the hall."`
	Pod  string `json:"pod" doc:"The part of the plant."`
	Load uint64 `json:"load" doc:"The number of the load that the hall goes by, which grows with each of a hall's."`
}

// Load has a pod become one of a plant.
type Load struct {
	For
	Plant string   `json:"plant" doc:"The plant as the hall built it, as JSON."`
	Parts []string `json:"parts" doc:"The parts that the hall has cut it into, its own not counted."`
	Part  []byte   `json:"part" doc:"What it goes on from. Nobody but the two looks into it."`
	Scale float64  `json:"scale" doc:"How fast the time of the hall goes, 0 for one that is driven."`
}

// Round is one message of a hall within a step.
type Round struct {
	For
	Number uint64          `json:"number" doc:"1 after a load, and one more with each message."`
	Step   uint64          `json:"step" doc:"Another number for each step of the hall, which may have several of each message."`
	Do     string          `json:"do" doc:"Which of them it is." enum:"begin,reply,end,undo"`
	Scale  float64         `json:"scale" doc:"As that of a load. It counts from here on."`
	Said   json.RawMessage `json:"said" doc:"What the hall is like for the pod. It is between two of one version."`
}

// Answer is what the pod makes of it.
type Answer struct {
	Number uint64          `json:"number" doc:"That of the message."`
	Said   json.RawMessage `json:"said" doc:"What the pod is like for the hall."`
}

// Hears says that the hall is there, though it may have no step to do.
type Hears struct {
	For
	Scale float64 `json:"scale" doc:"How fast the time of the hall goes, 0 for one that is driven."`
	Over  bool    `json:"over,omitempty" doc:"Whether the hall ends, so that another may take the pod at once."`
}

// Pod is what a pod has.
type Pod struct {
	For
	Seconds float64 `json:"seconds" doc:"How much time of the plant has passed for it."`
	Part    []byte  `json:"part,omitempty" doc:"Itself, to go on from."`
}

const (
	maxAnswer = 24 << 20 // as the API of a pod takes
	longLimit = time.Minute
)

// Client asks a pod. A call whose context has no deadline gets one of ten seconds for Hears, and one of a minute for all else.
type Client struct{ api *client.Client }

// Dial is a client of the pod at an address, as plantapi.Dial is of a plant.
func Dial(address string, token func() string, config *tls.Config) (*Client, error) {
	api, err := client.Dial(client.Config{Address: address, Token: token, TLS: config, MaxAnswer: maxAnswer})
	if err != nil {
		return nil, err
	}
	return &Client{api}, nil
}

// Close ends the connections that no request uses.
func (c *Client) Close() { c.api.Close() }

func (c *Client) post(ctx context.Context, path string, body, answer any) error {
	return c.api.Do(ctx, client.Call{Method: http.MethodPost, Path: "/v0/pod/" + path, Body: body, Limit: longLimit}, answer)
}

// Load has a pod become one of a plant.
func (c *Client) Load(ctx context.Context, l Load) error { return c.post(ctx, "load", l, nil) }

// Round says something to a pod within a step.
func (c *Client) Round(ctx context.Context, r Round) (of Answer, err error) {
	return of, c.post(ctx, "round", r, &of)
}

// Hears says that the hall is there.
func (c *Client) Hears(ctx context.Context, h Hears) error {
	return c.api.Do(ctx, client.Call{Method: http.MethodPost, Path: "/v0/pod/hears", Body: h}, nil)
}

// Pod is what a pod has.
func (c *Client) Pod(ctx context.Context) (of Pod, err error) {
	return of, c.api.Do(ctx, client.Call{Method: http.MethodGet, Path: "/v0/pod", Limit: longLimit}, &of)
}
