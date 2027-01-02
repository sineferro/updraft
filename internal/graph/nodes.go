// SPDX-License-Identifier: Apache-2.0

package graph

import (
	"context"
	"strings"

	"github.com/sineferro/libhootl/api/gqlguard"

	"github.com/sineferro/updraft/plant"
)

type root struct{}

// node is a thing of the plant by its name.
type node struct {
	q    *question
	name string
}

func (n node) Name() string { return n.q.Text(n.name) }

type (
	roomNode   struct{ node }
	aisleNode  struct{ node }
	airHandler struct{ node }
	rackNode   struct{ node }
	deviceNode struct{ node }
	feedNode   struct{ node }
	pduNode    struct{ node }
	upsNode    struct{ node }
	genNode    struct{ node }
	loopNode   struct{ node }
	breaker    struct{ is *plant.BreakerStatus }
	outlet     struct {
		node // of the PDU
		n    int
		is   plant.OutletStatus
	}
	pumpNode struct {
		node // of the loop
		n    int
		is   plant.PumpStatus
	}
	chillerNode struct {
		node // of the loop
		n    int
		is   plant.ChillerStatus
	}
)

type named struct{ Name string }

func of(ctx context.Context) *question { return gqlguard.About[*question](ctx) }

// one is the node of a name, nil for "" and for a name that is none of them.
func one[V, N any](q *question, all map[string]V, name string, as func(node) N) *N {
	if _, has := all[name]; !has || !q.Visit(1) {
		return nil
	}
	n := as(node{q, name})
	return &n
}

func each[S, N any](q *question, all []S, as func(S) N) []*N {
	if !q.Visit(len(all)) {
		return nil
	}
	made := make([]*N, len(all))
	for i, s := range all {
		n := as(s)
		made[i] = &n
	}
	return made
}

func nodes[N any](q *question, names []string, as func(node) N) []*N {
	return each(q, names, func(name string) N { return as(node{q, name}) })
}

func names[L any](all []L, name func(L) string) []string {
	made := make([]string, len(all))
	for i, l := range all {
		made[i] = name(l)
	}
	return made
}

func asRoom(n node) roomNode { return roomNode{n} }

// openingNode is why an aisle stands open, which is no thing with a name.
type openingNode struct{ is plant.Opening }

func (o openingNode) By() string { return o.is.By }

func (o openingNode) Pressure() *float64 {
	if o.is.Pressure == 0 {
		return nil
	}
	return &o.is.Pressure
}

func asAisle(n node) aisleNode       { return aisleNode{n} }
func asAirHandler(n node) airHandler { return airHandler{n} }
func asRack(n node) rackNode         { return rackNode{n} }
func asDevice(n node) deviceNode     { return deviceNode{n} }
func asFeed(n node) feedNode         { return feedNode{n} }
func asPDU(n node) pduNode           { return pduNode{n} }
func asLoop(n node) loopNode         { return loopNode{n} }

func (root) Why(ctx context.Context) []string {
	q := of(ctx)
	all := make([]string, len(q.Why))
	for i, word := range q.Why {
		all[i] = q.Text(word)
	}
	return all
}

// asOf is the instant of what is told of a thing, nil for that of the answer.
func (n node) asOf(kind string) *string {
	at, old := n.q.Old[kind+" "+n.name]
	if !old {
		return nil
	}
	at = n.q.Text(at)
	return &at
}

func (r roomNode) AsOf() *string   { return r.asOf("room") }
func (a aisleNode) AsOf() *string  { return a.asOf("aisle") }
func (u airHandler) AsOf() *string { return u.asOf("airHandler") }
func (r rackNode) AsOf() *string   { return r.asOf("rack") }
func (d deviceNode) AsOf() *string { return d.asOf("device") }

type linkNode struct {
	q  *question
	is Link
}

// Link is null for a device that the plant works out, or is told of.
func (d deviceNode) Link() *linkNode {
	is, linked := d.q.Links[d.name]
	if !linked {
		return nil
	}
	return &linkNode{d.q, is}
}

func (l linkNode) State() string  { return l.q.Text(l.is.State) }
func (l linkNode) Scale() float64 { return l.is.Scale }
func (l linkNode) Why() *string   { return l.text(l.is.Why) }
func (l linkNode) At() *string    { return l.text(l.is.At) }

func (l linkNode) text(s string) *string {
	if s == "" {
		return nil
	}
	s = l.q.Text(s)
	return &s
}

func (root) Rooms(ctx context.Context) []*roomNode {
	q := of(ctx)
	return nodes(q, names(q.all.Rooms, func(l plant.RoomLayout) string { return l.Name }), asRoom)
}
func (root) Room(ctx context.Context, a named) *roomNode {
	return one(of(ctx), of(ctx).rooms, a.Name, asRoom)
}
func (root) Aisle(ctx context.Context, a named) *aisleNode {
	return one(of(ctx), of(ctx).aisles, a.Name, asAisle)
}
func (root) AirHandler(ctx context.Context, a named) *airHandler {
	return one(of(ctx), of(ctx).units, a.Name, asAirHandler)
}
func (root) Racks(ctx context.Context) []*rackNode {
	q := of(ctx)
	return nodes(q, names(q.all.Racks, func(l plant.RackLayout) string { return l.Name }), asRack)
}
func (root) Rack(ctx context.Context, a named) *rackNode {
	return one(of(ctx), of(ctx).racks, a.Name, asRack)
}
func (root) Devices(ctx context.Context) []*deviceNode {
	q := of(ctx)
	return nodes(q, names(q.all.Devices, func(l plant.DeviceLayout) string { return l.Name }), asDevice)
}
func (root) Device(ctx context.Context, a named) *deviceNode {
	return one(of(ctx), of(ctx).devices, a.Name, asDevice)
}
func (root) Feeds(ctx context.Context) []*feedNode {
	q := of(ctx)
	return nodes(q, names(q.all.Feeds, func(l plant.FeedLayout) string { return l.Name }), asFeed)
}
func (root) Feed(ctx context.Context, a named) *feedNode {
	return one(of(ctx), of(ctx).feeds, a.Name, asFeed)
}
func (root) Pdus(ctx context.Context) []*pduNode {
	q := of(ctx)
	var all []string
	for _, f := range q.all.Feeds {
		if q.is.PDUs[f.Name] != nil {
			all = append(all, f.Name)
		}
	}
	return nodes(q, all, asPDU)
}
func (root) Pdu(ctx context.Context, a named) *pduNode {
	return one(of(ctx), of(ctx).is.PDUs, a.Name, asPDU)
}
func (root) Upses(ctx context.Context) []*upsNode {
	q := of(ctx)
	var all []string
	for _, f := range q.all.Feeds {
		if q.is.Feeds[f.Name].UPS != nil {
			all = append(all, f.Name)
		}
	}
	return nodes(q, all, func(n node) upsNode { return upsNode{n} })
}
func (root) Generators(ctx context.Context) []*genNode {
	q := of(ctx)
	var all []string
	for _, f := range q.all.Feeds {
		if q.is.Feeds[f.Name].Generator != nil {
			all = append(all, f.Name)
		}
	}
	return nodes(q, all, func(n node) genNode { return genNode{n} })
}
func (root) Loops(ctx context.Context) []*loopNode {
	q := of(ctx)
	return nodes(q, names(q.all.Loops, func(l plant.LoopLayout) string { return l.Name }), asLoop)
}
func (root) Loop(ctx context.Context, a named) *loopNode {
	return one(of(ctx), of(ctx).loops, a.Name, asLoop)
}

func (r roomNode) Temperature() float64 { return r.q.is.Rooms[r.name].Temperature }
func (r roomNode) Aisles() []*aisleNode {
	return nodes(r.q, names(r.q.rooms[r.name].Aisles, func(l plant.AisleLayout) string { return l.Name }), asAisle)
}
func (r roomNode) AirHandlers() []*airHandler {
	all := r.q.rooms[r.name].AirHandlers
	return nodes(r.q, names(all, func(l plant.AirHandlerLayout) string { return l.Name }), asAirHandler)
}
func (r roomNode) Racks() []*rackNode { return nodes(r.q, r.q.stands[r.name], asRack) }
func (r roomNode) Devices() []*deviceNode {
	all := append([]string(nil), r.q.loose[r.name]...)
	for _, rack := range r.q.stands[r.name] {
		all = append(all, r.q.holds[rack]...)
	}
	return nodes(r.q, all, asDevice)
}

// inRoom splits the name of something in a room.
func (n node) inRoom() (room, name string) {
	room, name, _ = strings.Cut(n.name, "/")
	return room, name
}

func (a aisleNode) status() *plant.AisleStatus {
	room, name := a.inRoom()
	return a.q.is.Rooms[room].Aisles[name]
}
func (a aisleNode) Room() *roomNode {
	room, _ := a.inRoom()
	return one(a.q, a.q.rooms, room, asRoom)
}
func (a aisleNode) Hot() bool            { return a.q.aisles[a.name].Hot }
func (a aisleNode) Contained() bool      { return a.q.aisles[a.name].Contained }
func (a aisleNode) Temperature() float64 { return a.status().Temperature }
func (a aisleNode) Pressure() float64    { return a.status().Pressure }
func (a aisleNode) Opened() *openingNode {
	if is := a.status().Opened; is != nil {
		return &openingNode{*is}
	}
	return nil
}
func (a aisleNode) Breathing() []*rackNode { return nodes(a.q, a.q.breathes[a.name], asRack) }
func (a aisleNode) Blowing() []*rackNode   { return nodes(a.q, a.q.blows[a.name], asRack) }

func (u airHandler) status() *plant.AirHandlerStatus {
	room, name := u.inRoom()
	return u.q.is.Rooms[room].AirHandlers[name]
}
func (u airHandler) Room() *roomNode {
	room, _ := u.inRoom()
	return one(u.q, u.q.rooms, room, asRoom)
}
func (u airHandler) Flow() float64   { return u.status().Flow }
func (u airHandler) Supply() float64 { return u.status().Supply }
func (u airHandler) Return() float64 { return u.status().Return }
func (u airHandler) Watts() float64  { return u.status().Watts }
func (u airHandler) Feed() *feedNode { return one(u.q, u.q.feeds, u.q.units[u.name].Feed, asFeed) }
func (u airHandler) Loop() *loopNode { return one(u.q, u.q.loops, u.q.units[u.name].Loop, asLoop) }

func (r rackNode) Room() *roomNode  { return one(r.q, r.q.rooms, r.q.racks[r.name].Room, asRoom) }
func (r rackNode) Cold() *aisleNode { return one(r.q, r.q.aisles, r.q.racks[r.name].Cold, asAisle) }
func (r rackNode) Hot() *aisleNode  { return one(r.q, r.q.aisles, r.q.racks[r.name].Hot, asAisle) }
func (r rackNode) Behind() float64  { return r.q.is.Racks[r.name].Behind }
func (r rackNode) Out() float64     { return r.q.is.Racks[r.name].Out }
func (r rackNode) Door() *float64   { return r.q.is.Racks[r.name].Door }
func (r rackNode) DoorLoop() *loopNode {
	return one(r.q, r.q.loops, r.q.racks[r.name].DoorLoop, asLoop)
}
func (r rackNode) DoorFeed() *feedNode {
	return one(r.q, r.q.feeds, r.q.racks[r.name].DoorFeed, asFeed)
}
func (r rackNode) Devices() []*deviceNode        { return nodes(r.q, r.q.holds[r.name], asDevice) }
func (d deviceNode) status() *plant.DeviceStatus { return d.q.is.Devices[d.name] }
func (d deviceNode) Live() bool                  { return d.status().Live }
func (d deviceNode) Watts() float64              { return d.status().Watts }
func (d deviceNode) Inlet() float64              { return d.status().Inlet }
func (d deviceNode) Room() *roomNode             { return one(d.q, d.q.rooms, d.q.devices[d.name].Room, asRoom) }
func (d deviceNode) Rack() *rackNode             { return one(d.q, d.q.racks, d.q.devices[d.name].Rack, asRack) }
func (d deviceNode) Feeds() []*feedNode          { return nodes(d.q, d.q.devices[d.name].Feeds, asFeed) }
func (d deviceNode) Loops() []*loopNode          { return nodes(d.q, d.q.devices[d.name].Loops, asLoop) }

func (f feedNode) status() *plant.FeedStatus  { return f.q.is.Feeds[f.name] }
func (f feedNode) Live() bool                 { return f.status().Live }
func (f feedNode) Watts() float64             { return f.status().Watts }
func (f feedNode) Off() bool                  { return f.status().Off }
func (f feedNode) On() *feedNode              { return one(f.q, f.q.feeds, f.q.feeds[f.name].On, asFeed) }
func (f feedNode) Other() *feedNode           { return one(f.q, f.q.feeds, f.q.feeds[f.name].Other, asFeed) }
func (f feedNode) Feeds() []*feedNode         { return nodes(f.q, f.q.under[f.name], asFeed) }
func (f feedNode) Devices() []*deviceNode     { return nodes(f.q, f.q.on[f.name], asDevice) }
func (f feedNode) AirHandlers() []*airHandler { return nodes(f.q, f.q.fanned[f.name], asAirHandler) }
func (f feedNode) Doors() []*rackNode         { return nodes(f.q, f.q.doorsOn[f.name], asRack) }
func (f feedNode) Pumps() []*pumpNode {
	return each(f.q, f.q.pumps[f.name], func(p at) pumpNode { return f.q.pump(p.loop, p.n) })
}
func (f feedNode) Chillers() []*chillerNode {
	return each(f.q, f.q.chill[f.name], func(c at) chillerNode { return f.q.chiller(c.loop, c.n) })
}
func (f feedNode) Breaker() *breaker {
	if is := f.status().Breaker; is != nil {
		return &breaker{is}
	}
	return nil
}
func (f feedNode) Ups() *upsNode {
	if f.status().UPS == nil {
		return nil
	}
	return &upsNode{f.node}
}
func (f feedNode) Generator() *genNode {
	if f.status().Generator == nil {
		return nil
	}
	return &genNode{f.node}
}
func (f feedNode) Pdu() *pduNode {
	name := f.status().PDU
	if name == "" {
		name = f.name
	}
	return one(f.q, f.q.is.PDUs, name, asPDU)
}

func (b breaker) Open() bool           { return b.is.Open }
func (b breaker) Load() float64        { return b.is.Load }
func (b breaker) OpensEarly() *float64 { return b.is.OpensEarly }
func (b breaker) OpensLate() *float64  { return b.is.OpensLate }

func (p pduNode) Feed() *feedNode { return one(p.q, p.q.feeds, p.name, asFeed) }
func (p pduNode) Outlets() []*outlet {
	all := p.q.is.PDUs[p.name].Outlets
	n := 0
	return each(p.q, all, func(is plant.OutletStatus) outlet { n++; return outlet{p.node, n, is} })
}

func (o outlet) Number() int32  { return int32(o.n) } //nolint:gosec // a PDU has 1000 at most
func (o outlet) On() bool       { return o.is.On }
func (o outlet) Live() bool     { return o.is.Live }
func (o outlet) Watts() float64 { return o.is.Watts }
func (o outlet) Pdu() *pduNode  { return one(o.q, o.q.is.PDUs, o.name, asPDU) }
func (o outlet) Of() *string {
	if o.is.Of == "" {
		return nil
	}
	s := o.q.Text(o.is.Of)
	return &s
}

func (u upsNode) status() *plant.UPSStatus { return u.q.is.Feeds[u.name].UPS }
func (u upsNode) Feed() *feedNode          { return one(u.q, u.q.feeds, u.name, asFeed) }
func (u upsNode) Gives() float64           { return u.status().Gives }
func (u upsNode) OnBattery() bool          { return u.status().OnBattery }
func (u upsNode) Charge() float64          { return u.status().Charge }
func (u upsNode) Bridges() *float64        { return u.status().Bridges }

func (g genNode) Feed() *feedNode  { return one(g.q, g.q.feeds, g.name, asFeed) }
func (g genNode) Runs() bool       { return g.q.is.Feeds[g.name].Generator.Runs }
func (g genNode) Starts() *float64 { return g.q.is.Feeds[g.name].Generator.Starts }

func (l loopNode) status() *plant.LoopStatus { return l.q.is.Loops[l.name] }
func (l loopNode) Supply() float64           { return l.status().Supply }
func (l loopNode) Return() float64           { return l.status().Return }
func (l loopNode) Flow() float64             { return l.status().Flow }
func (l loopNode) Watts() float64            { return l.status().Watts }
func (l loopNode) Set() float64              { return l.status().Set }
func (l loopNode) CooledBy() *loopNode {
	return one(l.q, l.q.loops, l.q.loops[l.name].CooledBy, asLoop)
}
func (l loopNode) Cools() []*loopNode     { return nodes(l.q, l.q.cools[l.name], asLoop) }
func (l loopNode) Devices() []*deviceNode { return nodes(l.q, l.q.passes[l.name], asDevice) }
func (l loopNode) AirHandlers() []*airHandler {
	return nodes(l.q, l.q.cooling[l.name], asAirHandler)
}
func (l loopNode) Doors() []*rackNode { return nodes(l.q, l.q.doorsIn[l.name], asRack) }
func (l loopNode) Pumps() []*pumpNode {
	n := 0
	return each(l.q, l.q.loops[l.name].Pumps, func(string) pumpNode { n++; return l.q.pump(l.name, n-1) })
}
func (l loopNode) Chillers() []*chillerNode {
	n := 0
	return each(l.q, l.q.loops[l.name].Chillers, func(string) chillerNode { n++; return l.q.chiller(l.name, n-1) })
}

func (q *question) pump(loop string, n int) pumpNode {
	return pumpNode{node{q, loop}, n, q.is.Loops[loop].Pumps[n]}
}
func (q *question) chiller(loop string, n int) chillerNode {
	return chillerNode{node{q, loop}, n, q.is.Loops[loop].Chillers[n]}
}

func (p pumpNode) Number() int32   { return int32(p.n + 1) } //nolint:gosec // the bounds of a plant
func (p pumpNode) Loop() *loopNode { return one(p.q, p.q.loops, p.name, asLoop) }
func (p pumpNode) Runs() bool      { return p.is.Runs }
func (p pumpNode) Live() bool      { return p.is.Live }
func (p pumpNode) Feed() *feedNode { return one(p.q, p.q.feeds, p.q.loops[p.name].Pumps[p.n], asFeed) }

func (c chillerNode) Number() int32   { return int32(c.n + 1) } //nolint:gosec // the bounds of a plant
func (c chillerNode) Loop() *loopNode { return one(c.q, c.q.loops, c.name, asLoop) }
func (c chillerNode) Runs() bool      { return c.is.Runs }
func (c chillerNode) Live() bool      { return c.is.Live }
func (c chillerNode) Feed() *feedNode {
	return one(c.q, c.q.feeds, c.q.loops[c.name].Chillers[c.n], asFeed)
}
