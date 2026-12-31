// SPDX-License-Identifier: Apache-2.0

package plant

import (
	"errors"
	"fmt"
	"math"
	"slices"

	"github.com/sineferro/updraft/backup"
	"github.com/sineferro/updraft/inside"
	"github.com/sineferro/updraft/overload"
)

// supply is what a supply does beyond what package inside knows of it.
type supply struct {
	name   string
	limit  *overload.Limit // nil for one that never goes off
	holdUp float64         // s at its rating
}

// SupplyState is that of a supply that has a limit, or that goes on for a while without its feed.
type SupplyState struct {
	Limit *overload.State `json:"limit,omitempty"`
	Used  float64         `json:"used,omitempty"` // of what it stores, 1 for all
}

func newSupply(s Supply, name string) (supply, error) {
	made := supply{name: name, holdUp: s.HoldUp}
	if !(s.HoldUp >= 0 && s.HoldUp <= 60) {
		return made, errors.New("holdUp: from 0 to 60 seconds")
	}
	if s.Limits == nil {
		if s.Retries != 0 || s.RetryAfter != 0 || s.Forgets != 0 {
			return made, errors.New("retries, retryAfter, forgets: it has no limits")
		}
		return made, nil
	}
	var err error
	made.limit, err = limitOf(overload.Spec{Times: s.Retries, After: s.RetryAfter, Forgets: s.Forgets}, s.Limits)
	if err != nil {
		return made, fmt.Errorf("limits: %w", err)
	}
	return made, nil
}

func (k *deviceKind) supplyNames() []string {
	names := make([]string, len(k.supplies))
	for i, supply := range k.supplies {
		names[i] = supply.name
	}
	return names
}

// startSupplies returns what the supplies of a kind remember at the start, nil if they remember nothing.
func (k *deviceKind) startSupplies() []SupplyState {
	if !k.guarded {
		return nil
	}
	all := make([]SupplyState, len(k.supplies))
	for i, supply := range k.supplies {
		if supply.limit != nil {
			all[i].Limit = new(supply.limit.Rest(0))
		}
	}
	return all
}

// runs tells whether a supply has power within, so that a fan in it turns, also if a limit has taken it off.
func (d *device) runs(state *DeviceState, n int, live []bool) bool {
	failed := len(state.Failed) > 0 && state.Failed[n]
	return !failed && live[d.feeds[d.kind.cordOf[n]]] || d.gives(state, n, live)
}

// gives tells whether supply n of a device can give power.
func (d *device) gives(state *DeviceState, n int, live []bool) bool {
	fed := live[d.feeds[d.kind.cordOf[n]]]
	if len(state.Failed) > 0 && state.Failed[n] {
		return false
	}
	if !d.kind.guarded {
		return fed
	}
	supply := &state.Supplies[n]
	return (supply.Limit == nil || !supply.Limit.Off) && (fed || d.kind.supplies[n].holdUp > 0 && supply.Used < 1)
}

// together is how far apart supplies may go off or run empty for them to do so at one instant, that of the last, in seconds. Many
// that are nearly alike would else cut a second into as many steps.
const together = 1e-3

// supplyTurns returns after how many seconds the first supply goes off, comes on or runs empty, and up to together later all that
// follow it at once. None may come after latest.
func (m *Model) supplyTurns(s *State, live []bool, out *Output, latest float64) float64 {
	var turns []float64
	first := math.Inf(1)
	for i := range m.devices {
		d, state := &m.devices[i], &s.Devices[i]
		if !d.kind.guarded {
			continue
		}
		for n, supply := range d.kind.supplies {
			load, in := out.Devices[i].Inside.Power.Supplies[n].Load, math.Inf(1)
			if supply.limit != nil {
				in = supply.limit.ChangesIn(*state.Supplies[n].Limit, load)
			}
			if d.gives(state, n, live) && !live[d.feeds[d.kind.cordOf[n]]] {
				in = min(in, supply.lasts(&state.Supplies[n], load))
			}
			if in <= latest {
				turns, first = append(turns, in), min(first, in)
			}
		}
	}
	last := first
	for _, in := range turns {
		if in <= first+together {
			last = max(last, in)
		}
	}
	return last
}

func (p *supply) lasts(state *SupplyState, load float64) float64 {
	return float64((1 - state.Used) * backup.HoldUp(p.holdUp, load))
}

// settleSupplies takes over what h seconds did to the supplies.
func (m *Model) settleSupplies(s *State, live []bool, h float64, out *Output) {
	at := m.Seconds(*s)
	for i := range m.devices {
		d, state := &m.devices[i], &s.Devices[i]
		if !d.kind.guarded {
			continue
		}
		next := slices.Clone(state.Supplies)
		for n, supply := range d.kind.supplies {
			load := out.Devices[i].Inside.Power.Supplies[n].Load
			switch to := &next[n]; {
			case live[d.feeds[d.kind.cordOf[n]]]:
				to.Used = 0
			case d.gives(state, n, live):
				if lasts := supply.lasts(to, load); lasts <= h {
					to.Used = 1
				} else {
					to.Used += float64((1 - to.Used) * (h / lasts))
				}
			default:
				to.Used = 1
			}
			if supply.limit == nil {
				continue
			}
			was := state.Supplies[n].Limit
			now := supply.limit.Step(*was, load, h)
			next[n].Limit = &now
			if was.Off != now.Off {
				out.note(at, map[bool]What{true: SupplyOff, false: SupplyOn}[now.Off], d.name+"/"+supply.name)
			}
		}
		state.Supplies = next
	}
}

// restSupplies puts supplies to where they are after a long time. One that is off stays so.
func (m *Model) restSupplies(s *State, live []bool, out *Output) {
	for i := range m.devices {
		d, state := &m.devices[i], &s.Devices[i]
		if !d.kind.guarded {
			continue
		}
		next := slices.Clone(state.Supplies)
		for n, supply := range d.kind.supplies {
			if next[n].Used = 0; !live[d.feeds[d.kind.cordOf[n]]] {
				next[n].Used = 1
			}
			if supply.limit != nil && !next[n].Limit.Off && out != nil {
				next[n].Limit = new(supply.limit.Rest(out.Devices[i].Inside.Power.Supplies[n].Load))
			}
		}
		state.Supplies = next
	}
}

// darken takes back what a device draws from feeds that have no power, as its supplies then live from what they store.
func (d *device) darken(out *inside.Output, live []bool) {
	if !d.kind.guarded {
		return
	}
	for cord, feed := range d.feeds {
		if !live[feed] {
			out.Edge.Feeds[cord] = 0
		}
	}
}
