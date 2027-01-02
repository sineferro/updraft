// SPDX-License-Identifier: Apache-2.0

package graph

import (
	"context"

	"github.com/sineferro/updraft/plant"
)

type (
	layerNode struct {
		n, from, to int
		temperature float64
	}
	rackLayer struct {
		n  int
		is plant.RackLayerStatus
	}
	airFlow struct {
		q  *question
		is plant.Flow
	}
	probeNode struct{ node }
)

func asProbe(n node) probeNode { return probeNode{n} }

func (r roomNode) status() *plant.RoomStatus { return r.q.is.Rooms[r.name] }
func (r roomNode) FloorPressure() *float64   { return r.status().FloorPressure }
func (r roomNode) CeilingPressure() *float64 { return r.status().CeilingPressure }
func (r roomNode) Layers() []*layerNode      { return r.q.layers(r.status().Units, r.status().Layers) }

// layers are those of air of some temperatures, in a hall of some rack units. A layer has the units whose middle is in it.
func (q *question) layers(units int, temperatures []float64) []*layerNode {
	n, from := 0, 1
	return each(q, temperatures, func(temperature float64) layerNode {
		n++
		to := from
		for to < units && (2*to+1)*len(temperatures) < 2*n*units {
			to++
		}
		made := layerNode{n, from, to, temperature}
		from = to + 1
		return made
	})
}

func (l layerNode) Number() int32        { return int32(l.n) }    //nolint:gosec // the bounds of a room
func (l layerNode) From() int32          { return int32(l.from) } //nolint:gosec // the bounds of a room
func (l layerNode) To() int32            { return int32(l.to) }   //nolint:gosec // the bounds of a room
func (l layerNode) Temperature() float64 { return l.temperature }

func (a aisleNode) Layers() []*layerNode {
	room, _ := a.inRoom()
	return a.q.layers(a.q.is.Rooms[room].Units, a.status().Layers)
}

func (r rackNode) Drop() float64  { return r.q.is.Racks[r.name].Drop }
func (r rackNode) Leaks() float64 { return r.q.is.Racks[r.name].Leaks }
func (r rackNode) Layers() []*rackLayer {
	n := 0
	return each(r.q, r.q.is.Racks[r.name].Layers, func(is plant.RackLayerStatus) rackLayer { n++; return rackLayer{n, is} })
}

func (l rackLayer) Number() int32     { return int32(l.n) } //nolint:gosec // the bounds of a room
func (l rackLayer) Inlet() float64    { return l.is.Inlet }
func (l rackLayer) Takes() float64    { return l.is.Takes }
func (l rackLayer) HotShare() float64 { return l.is.HotShare }
func (l rackLayer) Behind() float64   { return l.is.Behind }
func (l rackLayer) Out() float64      { return l.is.Out }
func (l rackLayer) Gives() float64    { return l.is.Gives }

func (d deviceNode) Outlet() *float64 { return d.status().Outlet }
func (d deviceNode) Speed() *float64  { return d.status().Speed }
func (d deviceNode) Backwards() bool  { return d.status().Backwards }
func (u airHandler) Speed() float64   { return u.status().Speed }
func (l loopNode) Cooled() float64    { return l.status().Cooled }
func (c chillerNode) Up() float64     { return c.is.Up }

func (r roomNode) Flows() []*airFlow {
	all, has := r.q.laid[r.name]
	if !has {
		all = r.q.lay(r.name)
		r.q.laid[r.name] = all
	}
	return each(r.q, all, func(is plant.Flow) airFlow { return airFlow{r.q, is} })
}

func (f airFlow) From() string  { return f.q.Text(f.is.From) }
func (f airFlow) To() string    { return f.q.Text(f.is.To) }
func (f airFlow) Kind() string  { return f.q.Text(f.is.Kind) }
func (f airFlow) Flow() float64 { return f.is.Flow }
func (f airFlow) Layer() *int32 {
	if f.is.Layer == 0 {
		return nil
	}
	return new(int32(f.is.Layer)) //nolint:gosec // the bounds of a room
}
func (f airFlow) Temperature() *float64 {
	if f.is.Flow == 0 {
		return nil
	}
	return new(f.is.Temperature)
}

func (r roomNode) Probes() []*probeNode {
	var all []string
	for _, p := range r.q.all.Probes {
		if p.Room == r.name {
			all = append(all, p.Name)
		}
	}
	return nodes(r.q, all, asProbe)
}
func (root) Probes(ctx context.Context) []*probeNode {
	q := of(ctx)
	return nodes(q, names(q.all.Probes, func(l plant.ProbeLayout) string { return l.Name }), asProbe)
}
func (root) Probe(ctx context.Context, a named) *probeNode {
	return one(of(ctx), of(ctx).probes, a.Name, asProbe)
}

func (p probeNode) status() *plant.ProbeStatus { return p.q.is.Probes[p.name] }
func (p probeNode) At() string                 { return p.q.Text(p.status().At) }
func (p probeNode) Reads() string              { return p.q.Text(p.q.probes[p.name].Reads) }
func (p probeNode) Temperature() *float64      { return p.status().Temperature }
func (p probeNode) Pressure() *float64         { return p.status().Pressure }
func (p probeNode) Flow() *float64             { return p.status().Flow }
func (p probeNode) Side() *string {
	if p.status().Side == "" {
		return nil
	}
	return new(p.q.Text(p.status().Side))
}
func (p probeNode) Ru() *int32 {
	if p.status().RU == 0 {
		return nil
	}
	return new(int32(p.status().RU)) //nolint:gosec // the units of a hall
}
