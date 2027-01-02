// SPDX-License-Identifier: Apache-2.0

package manage

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"maps"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sineferro/libhootl/clock"
	"github.com/sineferro/libhootl/files/secret"
	"github.com/sineferro/libhootl/net/snmp"
	"github.com/sineferro/roost/format/roostdir"

	"github.com/sineferro/updraft/internal/host"
	"github.com/sineferro/updraft/plant/fromroost"
	"github.com/sineferro/updraft/plantapi"
)

// Strips of the example's kind, 63 on one feed and one on another, and one PDU that nothing manages.
const strips = `apiVersion: roost/v1
kind: Plant
kinds:
  airHandlers:
    crah: {from: invented, flow: 120, fan: 1000, passes: 30, coil: {ua: 6000, flow: 120, water: 100}}
  breakers:
    bank: {from: invented, points: [[1.11, 1100], [1.8, 33]]}
  pdus:
    strip:
      from: invented
      volts: 120
      manage: {switched: true, cycleSeconds: 5, snmp: strip}
      banks: [{breaker: bank, rating: 3300, outlets: 8, line: L1-L2}, {outlets: 2, line: L2-L3}]
    plain: {from: invented, outlets: 2}
feeds:
  "row-{1..2}": {}
pdus:
  "a{1..63}": {kind: strip, on: row-1}
  b: {kind: strip, on: row-2}
  bare: {kind: plain, on: row-2}
halls:
  room:
    airHandlers:
      crah1: {kind: crah, set: 22, water: {temperature: 10, flow: 100}}
stands:
  racks:
    r1: {at: room/row/1, feeds: [a62, a63]}
`

var start = time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)

// roost is a directory with the example's table and a plant of strips.
func roost(t *testing.T, table func(string) string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.CopyFS(dir, os.DirFS("../../examples/roost")); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(dir, "plants/strips.yaml"), strips)
	if table != nil {
		path := filepath.Join(dir, "snmp/strip.yaml")
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		write(t, path, table(string(b)))
	}
	return dir
}

func write(t *testing.T, path, text string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

// counted is a host that counts how often it is looked at.
type counted struct {
	*host.Host
	looks atomic.Int64
}

func (c *counted) Look() host.Look {
	c.looks.Add(1)
	return c.Host.Look()
}

// hosted is a driven host of the strips.
func hosted(t *testing.T, dir string) *counted {
	t.Helper()
	r, err := roostdir.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	resolved, err := r.Plant("strips", nil)
	if err != nil {
		t.Fatal(err)
	}
	built, err := fromroost.Build(resolved)
	if err != nil {
		t.Fatal(err)
	}
	h, err := host.New(host.Config{Plant: &built.Plant, From: resolved, Managed: true, Driven: true, ParentTimeout: time.Hour,
		Base: clock.NewDriven(start), Log: slog.New(slog.DiscardHandler)})
	if err != nil {
		t.Fatal(err)
	}
	return &counted{Host: h}
}

// config manages things at loopback, each at a port that the system chooses.
func config(things ...string) *Config {
	c := &Config{Communities: []snmp.Community{{Name: "reads"}, {Name: "writes", Write: true}}}
	for _, name := range things {
		c.Things = append(c.Things, Thing{Name: name, SNMP: netip.MustParseAddrPort("127.0.0.1:0")})
	}
	return c
}

// opened are the faces of things of a plant of strips, and the real clock that their engines go by.
func opened(t *testing.T, h *counted, c *Config) (*Manager, *clock.Driven) {
	t.Helper()
	real := clock.NewDriven(start)
	m, err := Open(c, h, secret.Files{}, slog.New(slog.DiscardHandler), real)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.Close)
	return m, real
}

// pass steps a driven host by some seconds.
func pass(t *testing.T, h *counted, seconds float64, acts ...plantapi.Act) {
	t.Helper()
	number := h.Status().Step + 1
	if _, err := h.Step(plantapi.Step{Number: number, Seconds: seconds, Acts: acts}); err != nil {
		t.Fatal(err)
	}
}

// tlv is one value of BER, of a length below 65536.
func tlv(tag byte, content ...[]byte) []byte {
	c := slices.Concat(content...)
	return slices.Concat([]byte{tag, 0x82, byte(len(c) >> 8), byte(len(c))}, c)
}

func integer(n int) []byte { return tlv(2, []byte{byte(n >> 8), byte(n)}) }

// name is an OID below 1.3 whose parts are below 128, but for the number 32473.
func name(o string) []byte {
	parts := mustOID(o)
	b := []byte{byte(parts[0]*40 + parts[1])}
	for _, p := range parts[2:] {
		if p == 32473 {
			b = append(b, 0x81, 0xfd, 0x59)
		} else {
			b = append(b, byte(p))
		}
	}
	return tlv(6, b)
}

func mustOID(o string) snmp.OID {
	parts, err := snmp.ParseOID(o)
	if err != nil {
		panic(err)
	}
	return parts
}

const (
	getRequest = 0xa0
	setRequest = 0xa3
)

// request is a datagram of version 2c. A GET has one name with no value, and a SET sets an integer.
func request(community string, kind byte, o string, value int) []byte {
	v := tlv(5)
	if kind == setRequest {
		v = integer(value)
	}
	return tlv(0x30, integer(1), tlv(4, []byte(community)),
		tlv(kind, integer(7), integer(0), integer(0), tlv(0x30, tlv(0x30, name(o), v))))
}

const (
	table         = "1.3.6.1.4.1.32473.1.1"
	sysUpTime     = "1.3.6.1.2.1.1.3.0"
	outletPower   = table + ".3.1.3."
	outletCommand = table + ".3.1.6."
)

// ask asks a thing, and says whether it answered.
func ask(m *Manager, thing string, datagram []byte) bool {
	return m.thing(thing).answer(datagram) != nil
}

// shown is what a thing shows at a name, or nil where it says nothing.
func shown(t *testing.T, m *Manager, thing, o string) *snmp.Value {
	t.Helper()
	at := m.thing(thing)
	if !ask(m, thing, request("reads", getRequest, sysUpTime, 0)) {
		return nil
	}
	v := at.view().Get(mustOID(o))
	return &v
}

// set sets integers of a thing at once, as one SET does.
func set(t *testing.T, m *Manager, thing string, values map[string]int) error {
	t.Helper()
	if !ask(m, thing, request("reads", getRequest, sysUpTime, 0)) {
		t.Fatal(thing + " does not answer")
	}
	var all []snmp.Binding
	for _, o := range slices.Sorted(maps.Keys(values)) {
		all = append(all, snmp.Binding{OID: mustOID(o), Value: snmp.Integer(int32(values[o]))})
	}
	commit, err := m.thing(thing).view().Check(all)
	if err != nil {
		return err
	}
	return commit()
}

func outlets(t *testing.T, h *counted, pdu string) (all []bool) {
	t.Helper()
	p, err := h.Plant()
	if err != nil {
		t.Fatal(err)
	}
	for _, o := range p.Plant.PDUs[pdu].Outlets {
		all = append(all, o.On)
	}
	return all
}

// acts are what the plant's change log has of acts.
func acts(t *testing.T, h *counted) (all []string) {
	t.Helper()
	c, err := h.Changes(t.Context(), eventQuery())
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range c.Events {
		if e.Kind == plantapi.ChangeAct {
			all = append(all, e.Key+" "+e.Of)
		}
	}
	return all
}

// A SET of an outlet that arrives at the agent is the act that an operator does, with the same change.
func TestSetIsThePlantsAct(t *testing.T) {
	h := hosted(t, roost(t, nil))
	m, _ := opened(t, h, config("a1"))
	if !ask(m, "a1", request("reads", setRequest, outletCommand+"2", 2)) || !outlets(t, h, "a1")[1] {
		t.Fatal("a community that may not write did")
	}
	if !ask(m, "a1", request("writes", setRequest, outletCommand+"2", 2)) {
		t.Fatal("no answer")
	}
	if on := outlets(t, h, "a1"); on[1] || !on[0] || !slices.Equal(acts(t, h), []string{"feed/off a1/2"}) {
		t.Errorf("outlets %v, acts %v", on, acts(t, h))
	}
	// The command reads as what was asked for at once, and the power as what came of it from the next step on.
	if got := shown(t, m, "a1", outletCommand+"2"); got.Int() != 2 {
		t.Errorf("command %v", got.Int())
	}
	pass(t, h, 1)
	if got := shown(t, m, "a1", outletPower+"2"); got.Int() != 2 {
		t.Errorf("power %v", got.Int())
	}
}

// One SET of several outlets switches all or none, and says which one was refused.
func TestSetAllOrNone(t *testing.T) {
	h := hosted(t, roost(t, nil))
	m, _ := opened(t, h, config("a1"))
	if err := set(t, m, "a1", map[string]int{outletCommand + "1": 2, outletCommand + "2": 2}); err != nil {
		t.Fatal(err)
	}
	if on := outlets(t, h, "a1"); on[0] || on[1] || !on[2] {
		t.Errorf("outlets %v", on)
	}
	// The plant has no room for the later half of a power cycle, which is the second binding.
	for range 1000 {
		if _, err := h.Later(start.Add(time.Hour), plantapi.Act{Do: "feed/off", Of: "a2/1"}); err != nil {
			t.Fatal(err)
		}
	}
	err := set(t, m, "a1", map[string]int{outletCommand + "3": 2, outletCommand + "4": 3})
	if e, is := errors.AsType[*snmp.SetError](err); !is || e.Index != 1 || e.Status != snmp.StatusInconsistentValue {
		t.Errorf("refused as %v", err)
	}
	if on := outlets(t, h, "a1"); !on[2] || !on[3] {
		t.Errorf("outlets %v", on)
	}
}

// managed is the roost of strips with another word of what those who manage one are told.
func managed(t *testing.T, says string) *counted {
	t.Helper()
	dir := roost(t, nil)
	other := strings.Replace(strips, "switched: true, cycleSeconds: 5, ", says, 1)
	write(t, filepath.Join(dir, "plants/strips.yaml"), other)
	return hosted(t, dir)
}

// Outlets that do not switch are not switched by SNMP, and nothing else of the same SET is done. An operator stands above
// the device.
func TestSetOfOutletsThatDoNotSwitch(t *testing.T) {
	h := managed(t, "")
	m, _ := opened(t, h, config("a1"))
	const breaker = table + ".2.1.6.1"
	for name, c := range map[string]struct {
		values map[string]int
		at     int
	}{
		"off":               {map[string]int{outletCommand + "1": 2}, 0},
		"on":                {map[string]int{outletCommand + "1": 1}, 0},
		"a cycle":           {map[string]int{outletCommand + "1": 3}, 0},
		"after what is set": {map[string]int{breaker: 1, outletCommand + "2": 2}, 1},
	} {
		err := set(t, m, "a1", c.values)
		if e, is := errors.AsType[*snmp.SetError](err); !is || e.Index != c.at || e.Status != snmp.StatusNotWritable {
			t.Errorf("%s: refused as %v", name, err)
		}
	}
	if on := outlets(t, h, "a1"); !on[0] || !on[1] || acts(t, h) != nil {
		t.Errorf("outlets %v, acts %v", on, acts(t, h))
	}
	if err := set(t, m, "a1", map[string]int{breaker: 1}); err != nil {
		t.Errorf("what is no outlet: %v", err)
	}
	pass(t, h, 1, plantapi.Act{Do: "feed/off", Of: "a1/1"})
	if outlets(t, h, "a1")[0] {
		t.Error("the operator did not switch it")
	}
}

// A power cycle is off now and on after the cycle's time of the kind, both in the plant's time.
func TestPowerCycle(t *testing.T) {
	h := managed(t, "switched: true, cycleSeconds: 8, ")
	m, _ := opened(t, h, config("a1"))
	if err := set(t, m, "a1", map[string]int{outletCommand + "1": 3}); err != nil {
		t.Fatal(err)
	}
	pass(t, h, 7)
	if outlets(t, h, "a1")[0] {
		t.Error("on before its time")
	}
	pass(t, h, 1)
	if !outlets(t, h, "a1")[0] {
		t.Error("not on again")
	}
}

func TestOneStatusForAllInAStep(t *testing.T) {
	h := hosted(t, roost(t, nil))
	names := []string{"b"}
	for i := 1; i <= 63; i++ {
		names = append(names, "a"+itoa(i))
	}
	m, _ := opened(t, h, config(names...))
	all := func() {
		var wg sync.WaitGroup
		for _, of := range names {
			wg.Go(func() {
				for range 3 {
					if !ask(m, of, request("reads", getRequest, sysUpTime, 0)) {
						t.Error(of + " does not answer")
					}
				}
			})
		}
		wg.Wait()
	}
	pass(t, h, 1)
	h.looks.Store(0)
	for step, want := range []int64{1, 2, 3} {
		all()
		if got := h.looks.Load(); got != want {
			t.Errorf("%d looks after step %d, want %d", got, step, want)
		}
		pass(t, h, 1)
	}
	// An act between two steps is seen at once.
	all()
	if _, err := h.Do(plantapi.Act{Do: "feed/off", Of: "a1/1"}); err != nil {
		t.Fatal(err)
	}
	if got := shown(t, m, "a1", outletCommand+"1"); got.Int() != 2 || h.looks.Load() != 5 {
		t.Errorf("command %v after %d looks", got.Int(), h.looks.Load())
	}
}

func TestDarkAndBack(t *testing.T) {
	h := hosted(t, roost(t, nil))
	m, real := opened(t, h, config("a1", "b"))
	pass(t, h, 100)
	up := func(of string) uint64 {
		t.Helper()
		v := shown(t, m, of, sysUpTime)
		if v == nil {
			t.Fatal(of + " does not answer")
		}
		return v.Uint() / 100
	}
	if up("a1") != 100 || up("b") != 100 {
		t.Fatal("not up since the start")
	}
	boots := m.thing("a1").boots
	// A tripped breaker of its own leaves the controller its power.
	pass(t, h, 1, plantapi.Act{Do: "breaker/open", Of: "a1/bank1"})
	if up("a1") != 101 {
		t.Error("dark by its own breaker")
	}
	pass(t, h, 1, plantapi.Act{Do: "feed/off", Of: "row-1"})
	if shown(t, m, "a1", sysUpTime) != nil || up("b") != 102 {
		t.Fatal("the dark one answers, or the other does not")
	}
	pass(t, h, 10, plantapi.Act{Do: "feed/on", Of: "row-1"})
	real.Advance(time.Hour)
	if got := up("a1"); got != 10 {
		t.Errorf("up %d s after its power is back", got)
	}
	if got := m.thing("a1").boots; got != boots+3600 || m.thing("b").boots != boots {
		t.Errorf("boots %d after %d", got, boots)
	}
	// Two starts within one second of the computer's clock still count.
	pass(t, h, 1, plantapi.Act{Do: "feed/off", Of: "row-1"})
	pass(t, h, 1, plantapi.Act{Do: "feed/on", Of: "row-1"})
	up("a1")
	if got := m.thing("a1").boots; got != boots+3601 {
		t.Errorf("boots %d after %d", got, boots)
	}
}

// A host that waits for its plant takes the faces, which answer once it has one.
func TestNoPlantYet(t *testing.T) {
	dir := roost(t, nil)
	empty, err := host.New(host.Config{Managed: true, Driven: true, ParentTimeout: time.Hour, Base: clock.NewDriven(start),
		Log: slog.New(slog.DiscardHandler)})
	if err != nil {
		t.Fatal(err)
	}
	h := &counted{Host: empty}
	m, _ := opened(t, h, config("a1"))
	if shown(t, m, "a1", sysUpTime) != nil {
		t.Error("there is no plant, and a PDU answers")
	}
	loaded(t, h, dir)
	if shown(t, m, "a1", sysUpTime) == nil {
		t.Error("the PDU of the loaded plant does not answer")
	}
}

// A plant that is loaded has its own PDUs: what is not among them says nothing.
func TestLoadedAnotherPlant(t *testing.T) {
	dir := roost(t, nil)
	h := hosted(t, dir)
	m, _ := opened(t, h, config("a1", "b"))
	write(t, filepath.Join(dir, "plants/strips.yaml"), strings.Replace(strips, "  b: {kind: strip, on: row-2}\n", "", 1))
	loaded(t, h, dir)
	if shown(t, m, "a1", sysUpTime) == nil || shown(t, m, "b", sysUpTime) != nil {
		t.Error("the things are not those of the new plant")
	}
}

// A thing that a loaded plant does not have is said at the load, without anybody asking for it.
func TestAThingThatALoadLeavesOutIsLogged(t *testing.T) {
	dir := roost(t, nil)
	h := hosted(t, dir)
	var said strings.Builder
	m, err := Open(config("a1", "b"), h, secret.Files{}, slog.New(slog.NewTextHandler(&said, nil)), clock.NewDriven(start))
	if err != nil {
		t.Fatal(err)
	}
	m.settled = make(chan struct{})
	ctx, cancel := context.WithCancel(context.Background())
	over := make(chan struct{})
	go func() { defer close(over); m.Serve(ctx) }()
	t.Cleanup(func() { cancel(); <-over })
	looked := func() {
		t.Helper()
		select {
		case <-m.settled:
		case <-time.After(10 * time.Second): // only so that a test cannot hang
			t.Fatal("the plant was not looked at")
		}
	}
	looked()
	if said.Len() != 0 {
		t.Fatalf("said of a plant that fits: %s", said.String())
	}
	write(t, filepath.Join(dir, "plants/strips.yaml"), strings.Replace(strips, "  b: {kind: strip, on: row-2}\n", "", 1))
	loaded(t, h, dir)
	looked()
	if got := said.String(); !strings.Contains(got, "b is no PDU of the plant") || strings.Contains(got, "a1 ") {
		t.Errorf("said %s", got)
	}
}

func loaded(t *testing.T, h *counted, dir string) {
	t.Helper()
	r, err := roostdir.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	resolved, err := r.Plant("strips", nil)
	if err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(resolved)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.LoadResolved(b, nil, false); err != nil {
		t.Fatal(err)
	}
}

// The same acts at the same simulated times give the same bits.
func TestSameBits(t *testing.T) {
	story := func() (all []string) {
		h := hosted(t, roost(t, nil))
		m, real := opened(t, h, config("a1"))
		read := func() {
			for _, o := range []string{sysUpTime, outletPower + "1", table + ".1.1.1.0", table + ".2.1.2.1"} {
				v := shown(t, m, "a1", o)
				if v == nil {
					all = append(all, "dark")
					continue
				}
				all = append(all, itoa(int(v.Kind()))+" "+itoa(int(v.Uint()))+" "+itoa(int(v.Int())))
			}
			p, err := h.Plant()
			if err != nil {
				t.Fatal(err)
			}
			b, _ := json.Marshal(p.Plant)
			all = append(all, string(b))
		}
		pass(t, h, 2.5)
		read()
		if err := set(t, m, "a1", map[string]int{outletCommand + "1": 3}); err != nil {
			t.Fatal(err)
		}
		real.Advance(time.Minute)
		pass(t, h, 7.25)
		read()
		pass(t, h, 1, plantapi.Act{Do: "feed/off", Of: "row-1"})
		read()
		pass(t, h, 1, plantapi.Act{Do: "feed/on", Of: "row-1"})
		pass(t, h, 0.5)
		read()
		return all
	}
	first, second := story(), story()
	if !slices.Equal(first, second) {
		t.Errorf("two runs:\n%v\n%v", first, second)
	}
}

// Serve answers on the sockets until its context ends.
func TestServe(t *testing.T) {
	h := hosted(t, roost(t, nil))
	m, _ := opened(t, h, config("a1"))
	ctx, cancel := context.WithCancel(t.Context())
	ended := make(chan struct{})
	go func() { defer close(ended); m.Serve(ctx) }()
	c, err := net.Dial("udp", m.Addresses()["a1"].String())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if _, err := c.Write(request("reads", getRequest, outletCommand+"1", 0)); err != nil {
		t.Fatal(err)
	}
	b := make([]byte, 2048)
	c.SetReadDeadline(time.Now().Add(time.Minute))
	if n, err := c.Read(b); err != nil || !strings.Contains(string(b[:n]), "reads") {
		t.Errorf("%x %v", b[:n], err)
	}
	cancel()
	<-ended
}
