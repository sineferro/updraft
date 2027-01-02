// SPDX-License-Identifier: Apache-2.0

package manage

import (
	"encoding/json"
	"fmt"
	"sync"
	"time"

	"github.com/sineferro/roost/format/plantfile"
	"github.com/sineferro/roost/platform/snmpview"

	"github.com/sineferro/updraft/internal/host"
	"github.com/sineferro/updraft/plant"
)

// Shot is all PDUs of a plant at one instant, which every face shows. Nothing of it changes.
type Shot struct {
	host.Mark
	PDUs map[string]*PDU
}

// PDU is one of a Shot.
type PDU struct {
	Name   string
	Feed   *plant.FeedStatus
	Status *plant.PDUStatus
	// Probes are those that are plugged into it.
	Probes map[string]*plant.ProbeStatus
	// Own and Kind are what the roost says of it, zero for a plant that did not come of one.
	Own        plantfile.PDU
	Kind       plantfile.PDUKind
	Controller host.Controller

	table *snmpview.Table // of SNMP, nil for none
	once  sync.Once
	// document is what table reads.
	document any

	at        time.Time // of the Shot
	made      sync.Once
	resources *resources // of Redfish
}

// Document is the JSON of the PDU, as decoded into an any: its name, its feed, itself and its probes.
func (p *PDU) Document() any {
	p.once.Do(func() {
		b, err := json.Marshal(struct {
			Name   string                        `json:"name"`
			Feed   *plant.FeedStatus             `json:"feed"`
			PDU    *plant.PDUStatus              `json:"pdu"`
			Probes map[string]*plant.ProbeStatus `json:"probes"`
		}{p.Name, p.Feed, p.Status, p.Probes})
		if err == nil { // a status is one that JSON holds, as GET plant gives it
			_ = json.Unmarshal(b, &p.document)
		}
	})
	return p.document
}

// described is what of the plant of one roost stays the same from instant to instant.
type described struct {
	from *plantfile.Plant
	own  map[string]plantfile.PDU // by the names that ranges stand for
	// tables are by their names in the roost, and wrong says why one cannot be used.
	tables map[string]*snmpview.Table
	wrong  map[string]error
}

func describe(from *plantfile.Plant) *described {
	d := &described{from: from, own: map[string]plantfile.PDU{}, tables: map[string]*snmpview.Table{}, wrong: map[string]error{}}
	if from == nil {
		return d
	}
	for written, pdu := range from.PDUs {
		names, err := plant.Expand(written)
		if err != nil {
			continue // no plant was made of such a name
		}
		for _, name := range names {
			d.own[name] = pdu
		}
	}
	for name, t := range from.SNMP {
		err := acting(t)
		if err == nil {
			d.tables[name], err = snmpview.New(t)
		}
		if err != nil {
			delete(d.tables, name)
			d.wrong[name] = fmt.Errorf("the SNMP table %s: %w", name, err)
		}
	}
	return d
}

// take makes a Shot of what the plant shows. It is called where shot is older than the plant.
func (m *Manager) take() {
	look := m.plant.Look()
	if m.described == nil || m.described.from != look.From {
		m.described = describe(look.From)
		for _, err := range m.described.wrong {
			m.log.Error("no PDU is shown by it", "error", err)
		}
	}
	// What the first plant does not have is refused by Open.
	loaded := m.shot != nil && m.shot.Model != look.Model
	m.shot = &Shot{Mark: look.Mark, PDUs: map[string]*PDU{}}
	st, err := look.View.Model.Status(look.View.State, look.View.Output)
	if err != nil {
		m.log.Error("no PDU can be shown", "error", err)
		return
	}
	for i, name := range look.View.Model.PDUs() {
		p := &PDU{Name: name, Feed: st.Feeds[name], Status: st.PDUs[name], Probes: map[string]*plant.ProbeStatus{},
			Own: m.described.own[name], Controller: look.Controllers[i], at: look.At}
		for _, probe := range p.Status.Probes {
			p.Probes[probe] = st.Probes[probe]
		}
		if from := look.From; from != nil {
			p.Kind = from.Kinds.PDUs[p.Own.Kind]
		}
		if p.Kind.Manage != nil {
			p.table = m.described.tables[p.Kind.Manage.SNMP]
		}
		m.shot.PDUs[name] = p
	}
	if !loaded {
		return
	}
	for _, t := range m.config.Things {
		if err := m.unfit(m.shot, t); err != nil {
			m.log.Error("a PDU says nothing", "thing", t.Name, "error", err)
		}
	}
}

// Now is the Shot of the instant that the plant is at. All who ask in one step of the plant get the same.
func (m *Manager) Now() *Shot {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.shot == nil || m.shot.Mark != m.plant.Mark() {
		m.take()
	}
	return m.shot
}
