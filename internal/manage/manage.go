// SPDX-License-Identifier: Apache-2.0

// Package manage shows the PDUs of a running plant to those who manage PDUs, each at addresses of its own. The plant is the
// only owner of state: a face reads its status and does its acts. A PDU whose controller has no power says nothing.
package manage

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"net/netip"
	"slices"
	"sync"
	"time"

	"github.com/sineferro/libhootl/clock"
	"github.com/sineferro/libhootl/net/snmp"

	"github.com/sineferro/updraft/internal/host"
)

// Plant is what is managed: a host.Host.
type Plant interface {
	Mark() host.Mark
	Look() host.Look
	CheckAll([]host.Timed) error
	DoAll([]host.Timed) (time.Time, error)
}

// maxDatagram is one more than the bytes of the longest request that an agent takes, so that a longer one is known as such.
const maxDatagram = 8192 + 1

// Manager answers for the PDUs of a Config.
type Manager struct {
	config *Config
	plant  Plant
	clock  clock.Clock // of the computer, for the engines of SNMP
	log    *slog.Logger
	things []*thing

	mu        sync.Mutex
	shot      *Shot
	described *described
}

// Open takes the addresses of the things. Where the plant has one, each thing has to be a PDU of it that names a table.
func Open(c *Config, p Plant, log *slog.Logger, by clock.Clock) (*Manager, error) {
	m := &Manager{config: c, plant: p, clock: by, log: log}
	// Whoever is wrong about a user or a community hears of it now, and not at the first request.
	if _, err := newAgent(c, snmp.NewEngine("check", by.Now()), func() snmp.View { return nil }, by); err != nil {
		return nil, fmt.Errorf("SNMP: %w", err)
	}
	if err := m.fits(); err != nil {
		return nil, err
	}
	for _, of := range c.Things {
		conn, err := net.ListenPacket("udp", of.SNMP.String())
		if err != nil {
			m.Close()
			return nil, fmt.Errorf("%s: %w", of.Name, err)
		}
		m.things = append(m.things, &thing{Thing: of, m: m, conn: conn})
	}
	return m, nil
}

// fits says what of the things the plant does not have.
func (m *Manager) fits() error {
	shot := m.Now()
	if len(shot.Model.PDUs()) == 0 && m.described.from == nil {
		return nil // no plant, or none of a roost: one may be loaded
	}
	for _, t := range m.config.Things {
		p := shot.PDUs[t.Name]
		switch {
		case p == nil:
			return fmt.Errorf("things: %s is no PDU of the plant", t.Name)
		case p.Kind.Manage == nil || p.Kind.Manage.SNMP == "":
			return fmt.Errorf("things: the kind of %s names no SNMP table", t.Name)
		case p.table == nil:
			return m.described.wrong[p.Kind.Manage.SNMP]
		}
	}
	return nil
}

func (m *Manager) thing(name string) *thing {
	i := slices.IndexFunc(m.things, func(t *thing) bool { return t.Name == name })
	return m.things[i]
}

// Addresses are those that the things answer SNMP at, by their names.
func (m *Manager) Addresses() map[string]netip.AddrPort {
	all := map[string]netip.AddrPort{}
	for _, t := range m.things {
		if at, is := t.conn.LocalAddr().(*net.UDPAddr); is {
			all[t.Name] = at.AddrPort()
		}
	}
	return all
}

// Serve answers what arrives, each thing one request at a time, until ctx ends or Close is called.
func (m *Manager) Serve(ctx context.Context) {
	defer context.AfterFunc(ctx, m.Close)()
	var wg sync.WaitGroup
	defer wg.Wait()
	for _, t := range m.things {
		wg.Go(func() {
			b := make([]byte, maxDatagram)
			for {
				n, from, err := t.conn.ReadFrom(b)
				if err != nil {
					if ctx.Err() == nil {
						m.log.Error("a PDU is no longer served", "thing", t.Name, "error", err)
					}
					return
				}
				if answer := t.answer(b[:n]); answer != nil {
					// An answer that cannot be sent concerns one client, which asks again.
					_, _ = t.conn.WriteTo(answer, from)
				}
			}
		})
	}
}

// Close gives the addresses back.
func (m *Manager) Close() {
	for _, t := range m.things {
		_ = t.conn.Close()
	}
}
