// SPDX-License-Identifier: Apache-2.0

package command

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"

	"github.com/sineferro/libhootl/cli/exitcode"
	libclock "github.com/sineferro/libhootl/clock"
	"github.com/sineferro/libhootl/files/secret"

	"github.com/sineferro/updraft/internal/host"
	"github.com/sineferro/updraft/internal/manage"
)

// managed serves the PDUs of the file of --manage, until ctx ends. It gives what waits until none is served any more.
func managed(ctx context.Context, c serveConfig, h *host.Host, log *slog.Logger) (wait func(), err error) {
	config, err := manage.Read(c.manage, secret.Files{TakeOpen: c.endpoint.InsecureFiles})
	var m *manage.Manager
	if err == nil {
		m, err = manage.Open(config, h, log, libclock.Real())
	}
	switch {
	case errors.Is(err, secret.ErrOpen):
		return nil, exitcode.Refused.Of(fmt.Errorf("--manage: %w, or give --insecure-files", err))
	case err != nil:
		return nil, exitcode.Usage.Of(fmt.Errorf("--manage: %w", err))
	}
	at := m.Addresses()
	log.Info("PDUs are served by SNMP", "things", len(at))
	for _, name := range slices.Sorted(maps.Keys(at)) {
		for _, thing := range config.Things {
			if thing.Name == name && thing.SNMP.Port() == 0 { // nobody else knows which the system chose
				log.Info("SNMP", "thing", name, "address", at[name].String())
			}
		}
	}
	served := make(chan struct{})
	go func() {
		defer close(served)
		m.Serve(ctx)
	}()
	return func() { <-served }, nil
}
