// SPDX-License-Identifier: Apache-2.0

package api

import (
	"log/slog"
	"net/http"

	"github.com/sineferro/libhootl/api/operator"

	"github.com/sineferro/updraft/internal/host"
)

// PodHandler is the API of a pod.
func PodHandler(p *host.Pod, log *slog.Logger, token string) http.Handler {
	return (&podServer{p, log}).api().Handler(operator.Tokens{Admin: func() string { return token }})
}

// Handler is the API of a host, for a test from outside the package.
func Handler(h *host.Host, log *slog.Logger, token string) http.Handler {
	return newServer(h, log, true).handler(operator.Tokens{Admin: func() string { return token }})
}
