// SPDX-License-Identifier: Apache-2.0

package manage

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
	"time"

	"github.com/sineferro/libhootl/clock"
	"github.com/sineferro/libhootl/net/snmp"
	"github.com/sineferro/roost/format/snmpfile"
	"github.com/sineferro/roost/platform/snmpview"

	"github.com/sineferro/updraft/internal/host"
	"github.com/sineferro/updraft/plant"
	"github.com/sineferro/updraft/plantapi"
)

// numbered says of each act that a table can name, by the name of its call, whether it takes a number.
var numbered = func() map[string]bool {
	all := map[string]bool{}
	for _, v := range plant.Verbs() {
		all[strings.ReplaceAll(string(v.Do), "/", "-")] = v.To != ""
	}
	return all
}()

// timed is what a SET asks for as acts of the plant.
func timed(acts []snmpview.Act) ([]host.Timed, error) {
	all := make([]host.Timed, len(acts))
	for i, a := range acts {
		to, known := numbered[a.Do]
		if !known {
			return nil, fmt.Errorf("there is no act %q", a.Do)
		}
		var body struct {
			Of string   `json:"of"`
			To *float64 `json:"to"`
		}
		d := json.NewDecoder(bytes.NewReader(a.Body))
		d.DisallowUnknownFields()
		if err := d.Decode(&body); err != nil || body.Of == "" || (body.To != nil) != to {
			return nil, fmt.Errorf("%s takes no such body", a.Do)
		}
		verb := strings.Replace(a.Do, "-", "/", 1)
		all[i] = host.Timed{After: a.After, Act: plantapi.Act{Do: verb, Of: body.Of, To: body.To}}
	}
	return all, nil
}

// acting refuses a table that writes what is no act of a plant.
func acting(t *snmpfile.Table) error {
	objects := []snmpfile.Object{}
	for _, o := range t.Objects {
		objects = append(objects, o)
	}
	for _, rows := range t.Tables {
		for _, o := range rows.Columns {
			objects = append(objects, o)
		}
	}
	for _, o := range objects {
		for _, written := range o.Write {
			for _, a := range written {
				body, err := json.Marshal(a.Body)
				if err == nil {
					_, err = timed([]snmpview.Act{{Do: a.Do, Body: body}})
				}
				if err != nil {
					return fmt.Errorf("%s: %w", o.Name, err)
				}
			}
		}
	}
	return nil
}

// operator does what a SET asks for, as the operator's own acts.
type operator struct {
	plant Plant
	// fixed is what the names of the thing's outlets start with where they do not switch, and empty where they do.
	fixed string
}

func (o operator) Check(acts []snmpview.Act) error {
	all, err := timed(acts)
	if err != nil {
		return err
	}
	for _, a := range all {
		if n, of := strings.CutPrefix(a.Act.Of, o.fixed); o.fixed != "" && of && strings.HasPrefix(a.Act.Do, "feed/") {
			if _, err := strconv.Atoi(n); err == nil {
				return fmt.Errorf("outlet %s does not switch: %w", a.Act.Of, snmpview.ErrNotWritable)
			}
		}
	}
	return o.plant.CheckAll(all)
}

func (o operator) Do(acts []snmpview.Act) error {
	all, err := timed(acts)
	if err != nil {
		return err
	}
	_, err = o.plant.DoAll(all)
	return err
}

// thing is a PDU that answers. One goroutine at a time asks it.
type thing struct {
	Thing
	m    *Manager
	conn net.PacketConn // nil where SNMP is not served
	web  *web           // nil where Redfish is not served

	// agent is that of the start of its controller that starts counts, nil before the first.
	agent  *snmp.Agent
	starts uint64
	boots  uint32
	shown  *PDU // of the request that is answered
}

// newAgent makes the agent of an engine.
func newAgent(c *Config, engine snmp.Engine, view func() snmp.View, by clock.Clock) (*snmp.Agent, error) {
	a, err := snmp.New(snmp.Config{View: view, Communities: c.Communities, Users: c.Users, Engine: engine, Clock: by})
	if err != nil {
		return nil, errors.New(strings.TrimPrefix(err.Error(), "snmp: "))
	}
	return a, nil
}

func (t *thing) view() snmp.View {
	does := operator{plant: t.m.plant}
	var cycle time.Duration
	if kind := t.shown.Kind.Manage; kind != nil {
		cycle = cycleOf(kind)
		if !kind.Switched {
			does.fixed = t.Name + "/"
		}
	}
	return t.shown.table.View(snmpview.Thing{Name: t.Name, Document: t.shown.Document(), UpTime: t.shown.Controller.Up,
		Cycle: cycle, Operator: does})
}

// answer is what the thing says to a datagram, or nil. One whose controller has no power says nothing. Power that comes back
// starts it anew, and so its engine with more boots.
func (t *thing) answer(datagram []byte) []byte {
	p := t.m.Now().PDUs[t.Name]
	if p == nil || p.table == nil || !p.Controller.Powered {
		return nil
	}
	if t.agent == nil || t.starts != p.Controller.Starts {
		engine := snmp.NewEngine(t.Name, t.m.clock.Now())
		if t.agent != nil {
			engine.Boots = max(engine.Boots, t.boots+1)
		}
		a, err := newAgent(t.m.config, engine, t.view, t.m.clock)
		if err != nil { // Open has made one of this Config
			t.m.log.Error("a PDU says nothing", "thing", t.Name, "error", err)
			return nil
		}
		t.agent, t.starts, t.boots = a, p.Controller.Starts, engine.Boots
	}
	t.shown = p
	return t.agent.Answer(datagram)
}
