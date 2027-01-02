// SPDX-License-Identifier: Apache-2.0

package edgeapi

import (
	"context"
	"crypto/tls"
	"net/http"
	"time"

	"github.com/sineferro/libhootl/api/client"
)

// longLimit is for a step that a device has to work out.
const longLimit = time.Minute

// Client asks the server of a device. A call whose context has no deadline gets one, of a minute for a step and of ten seconds
// for the others. A refusal is a *Refusal. The client does not check what it is answered: see Edge.Check and Stepped.Check.
type Client struct{ api *client.Client }

// Dial is a client of the server at address, as its ready line has it: unix:/path, http://host:port or https://host:port. It
// does not connect yet. The token is asked for at each request. config is for an https address, nil to trust what the system
// trusts.
func Dial(address string, token func() string, config *tls.Config) (*Client, error) {
	api, err := client.Dial(client.Config{Address: address, Token: token, TLS: config, MaxAnswer: MaxAnswer})
	if err != nil {
		return nil, err
	}
	return &Client{api}, nil
}

// Close ends the connections that no request uses.
func (c *Client) Close() { c.api.Close() }

// Edge is what the device is, and who drives it.
func (c *Client) Edge(ctx context.Context) (Edge, error) {
	return client.Get[Edge](ctx, c.api, "/v0/edge", nil)
}

// Step gives the device what it is given from now on.
func (c *Client) Step(ctx context.Context, s Step) (of Stepped, err error) {
	return of, c.api.Do(ctx, client.Call{Method: http.MethodPost, Path: "/v0/edge/step", Body: s, Limit: longLimit}, &of)
}

// Leave lets go of the device, which keeps its last values.
func (c *Client) Leave(ctx context.Context, driver string) error {
	return c.api.Do(ctx, client.Call{Method: http.MethodPost, Path: "/v0/edge/leave", Body: Leave{driver}}, nil)
}
