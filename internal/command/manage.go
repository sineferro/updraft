// SPDX-License-Identifier: Apache-2.0

package command

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/netip"

	"github.com/sineferro/libhootl/cli/exitcode"
	libclock "github.com/sineferro/libhootl/clock"
	"github.com/sineferro/libhootl/files/secret"

	"github.com/sineferro/updraft/internal/host"
	"github.com/sineferro/updraft/internal/manage"
)

// managed serves the PDUs of the file of --manage, until ctx ends. It gives what waits until none is served any more.
func managed(ctx context.Context, c serveConfig, h *host.Host, log *slog.Logger) (wait func(), err error) {
	files := secret.Files{TakeOpen: c.endpoint.InsecureFiles}
	config, err := manage.Read(c.manage, files)
	var m *manage.Manager
	if err == nil {
		m, err = manage.Open(config, h, files, log, libclock.Real())
	}
	switch {
	case errors.Is(err, secret.ErrOpen):
		return nil, exitcode.Refused.Of(fmt.Errorf("--manage: %w, or give --insecure-files", err))
	case err != nil:
		return nil, exitcode.Usage.Of(fmt.Errorf("--manage: %w", err))
	}
	if c.inventory != "" {
		if err := manage.WriteInventory(c.inventory, m.Inventory()); err != nil {
			m.Close()
			return nil, exitcode.Usage.Of(fmt.Errorf("--manage-inventory: %w", err))
		}
	}
	logAddresses(log, "SNMP", config.Things, m.Addresses(), func(t manage.Thing) netip.AddrPort { return t.SNMP })
	logAddresses(log, "Redfish", config.Things, m.RedfishAddresses(), func(t manage.Thing) netip.AddrPort { return t.Redfish })
	served := make(chan struct{})
	go func() {
		defer close(served)
		m.Serve(ctx)
	}()
	return func() { <-served }, nil
}

// logAddresses says how many PDUs are served by a face, and where those are whose port the system chose.
func logAddresses(log *slog.Logger, face string, things []manage.Thing, at map[string]netip.AddrPort,
	asked func(manage.Thing) netip.AddrPort) {
	if len(at) == 0 {
		return
	}
	log.Info("PDUs are served by "+face, "things", len(at))
	for _, thing := range things {
		if got, is := at[thing.Name]; is && asked(thing).Port() == 0 { // nobody else knows which the system chose
			log.Info(face, "thing", thing.Name, "address", got.String())
		}
	}
}
