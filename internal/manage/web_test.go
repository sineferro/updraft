// SPDX-License-Identifier: Apache-2.0

package manage

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"maps"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/sineferro/libhootl/clock"
	"github.com/sineferro/libhootl/files/secret"
	"github.com/sineferro/libhootl/redfish/redfishtest"
	"github.com/sineferro/libhootl/redfish/service"
	"github.com/sineferro/roost/format/plantfile"

	"github.com/sineferro/updraft/plant"
	"github.com/sineferro/updraft/plantapi"
)

const passphrase = "hush-hush-password"

// served is a Manager that serves, and what its test needs to ask it.
type served struct {
	m *Manager
	h *counted
	t *testing.T
}

// faces manages things of the strips by Redfish and SNMP, and returns once they are served.
func faces(t *testing.T, things ...string) *served {
	t.Helper()
	return facesTo(t, slog.New(slog.DiscardHandler), things...)
}

// facesTo is faces with a log.
func facesTo(t *testing.T, log *slog.Logger, things ...string) *served {
	t.Helper()
	h := hosted(t, roost(t, nil))
	c := config(things...)
	c.Accounts = []service.Account{{Name: "admin", Password: passphrase, Role: service.Administrator},
		{Name: "looks", Password: passphrase, Role: service.ReadOnly}}
	for i := range c.Things {
		c.Things[i].Redfish = netip.MustParseAddrPort("127.0.0.1:0")
	}
	m, err := Open(c, h, secret.Files{}, log, clock.NewDriven(time.Now()))
	if err != nil {
		t.Fatal(err)
	}
	m.settled = make(chan struct{})
	ctx, cancel := context.WithCancel(context.Background())
	over := make(chan struct{})
	go func() { defer close(over); m.Serve(ctx) }()
	t.Cleanup(func() { cancel(); <-over })
	<-m.settled
	return &served{m, h, t}
}

func (s *served) record(thing string) Record {
	all := s.m.Inventory()
	return all[slices.IndexFunc(all, func(r Record) bool { return r.Thing == thing })]
}

// send is one request on a connection of its own, which trusts what the inventory has. It fails only where nothing answers.
func (s *served) send(thing, method, path, body string, header ...string) (int, http.Header, []byte, error) {
	s.t.Helper()
	record, roots := s.record(thing), x509.NewCertPool()
	roots.AppendCertsFromPEM([]byte(record.Certificate))
	client := &http.Client{Transport: &http.Transport{DisableKeepAlives: true,
		TLSClientConfig: &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12}}}
	request, err := http.NewRequestWithContext(s.t.Context(), method, record.Redfish+path, strings.NewReader(body))
	if err != nil {
		s.t.Fatal(err)
	}
	if len(header) == 0 {
		request.SetBasicAuth(record.User, record.Password)
	}
	for i := 1; i < len(header); i += 2 {
		request.Header.Set(header[i-1], header[i])
	}
	answer, err := client.Do(request)
	if err != nil {
		return 0, nil, nil, err
	}
	defer answer.Body.Close()
	b, err := io.ReadAll(answer.Body)
	return answer.StatusCode, answer.Header, b, err
}

// get is a resource that has to be there.
func (s *served) get(thing, path string) map[string]any {
	s.t.Helper()
	status, _, b, err := s.send(thing, http.MethodGet, path, "")
	var body map[string]any
	if err != nil || status != http.StatusOK || json.Unmarshal(b, &body) != nil {
		s.t.Fatalf("%s: %d %s %v", path, status, b, err)
	}
	return body
}

// post sends an action, and returns the status and the message of an answer that refuses it.
func (s *served) post(thing, path, body string, header ...string) (int, string) {
	s.t.Helper()
	status, _, b, err := s.send(thing, http.MethodPost, path, body, header...)
	if err != nil {
		s.t.Fatal(err)
	}
	var refused struct {
		Error struct{ Code string }
	}
	if len(b) > 0 && json.Unmarshal(b, &refused) != nil {
		s.t.Fatalf("%s", b)
	}
	return status, refused.Error.Code[strings.LastIndexByte(refused.Error.Code, '.')+1:]
}

// walk gets every resource that the links of the program's own lead to.
func (s *served) walk(thing string) map[string]map[string]any {
	s.t.Helper()
	all, todo := map[string]map[string]any{}, []string{rootPath}
	var follow func(v any)
	follow = func(v any) {
		switch v := v.(type) {
		case []any:
			for _, e := range v {
				follow(e)
			}
		case map[string]any:
			for key, e := range v {
				path, is := e.(string)
				if is && (key == "@odata.id" || key == "DataSourceUri") && !strings.Contains(path, "Service") {
					todo = append(todo, strings.TrimSuffix(path, "/"))
				}
				follow(e)
			}
		}
	}
	for len(todo) > 0 {
		path := todo[0]
		todo = todo[1:]
		if all[path] == nil {
			all[path] = s.get(thing, path)
			follow(all[path])
		}
	}
	return all
}

// names are the properties of a resource, without those that every resource has.
func names(body map[string]any) string {
	var all []string
	for name := range body {
		if !strings.HasPrefix(name, "@odata") && name != "Id" && name != "Name" {
			all = append(all, name)
		}
	}
	slices.Sort(all)
	return strings.Join(all, " ")
}

// Every resource of a PDU has the properties that it is meant to have and no other, all of them DMTF's, and takes no PATCH.
func TestRedfishResources(t *testing.T) {
	s := faces(t, "a1")
	all := s.walk("a1")
	want := map[string]string{
		rootPath: "AccountService Links ProtocolFeaturesSupported RedfishVersion SessionService " +
			"Managers PowerEquipment",
		rootPath + "/Managers": "Members Members@odata.count",
		manager:                "DateTime ManagerType",
		equipment:              "RackPDUs",
		pdusPath:               "Members Members@odata.count",
		pduPath:                "Branches EquipmentType Mains Metrics Outlets Sensors Status",
		pduPath + "/Mains":     "Members Members@odata.count",
		pduPath + "/Mains/1":   "CircuitType PolyPhaseCurrentAmps PowerWatts Status Voltage",
		pduPath + "/Metrics":   "PowerWatts",
		pduPath + "/Branches":  "Members Members@odata.count",
		pduPath + "/Branches/1": "Actions BreakerState CircuitType CurrentAmps Links PowerLoadPercent PowerWatts Status " +
			"Voltage",
		pduPath + "/Outlets":   "Members Members@odata.count",
		pduPath + "/Outlets/1": "Actions CurrentAmps Links PowerEnabled PowerState PowerWatts Voltage",
		pduPath + "/Sensors":   "Members Members@odata.count",
	}
	kinds := map[string]int{}
	for path, body := range all {
		expected, is := want[path]
		switch {
		case strings.HasPrefix(path, pduPath+"/Sensors/"):
			kinds["sensor"]++
			expected, is = "Reading ReadingTime ReadingType ReadingUnits", true
		case strings.HasPrefix(path, pduPath+"/Outlets/"):
			kinds["outlet"]++
			expected, is = want[pduPath+"/Outlets/1"], true
		case path == pduPath+"/Branches/2":
			expected, is = strings.Replace(want[pduPath+"/Branches/1"], "Actions BreakerState ", "", 1), true
			expected = strings.Replace(expected, "PowerLoadPercent ", "", 1)
		}
		got := names(body)
		if sorted := strings.Fields(expected); !is || got != strings.Join(slices.Sorted(slices.Values(sorted)), " ") {
			t.Errorf("%s has %s", path, got)
		}
		b, _ := json.Marshal(body)
		if unknown := redfishtest.Unknown(b); unknown != nil {
			t.Errorf("%s: DMTF knows nothing of %v", path, unknown)
		}
		status, header, _, err := s.send("a1", http.MethodPatch, path, `{"UserLabel":"x"}`)
		if err != nil || status != http.StatusMethodNotAllowed || strings.Contains(header.Get("Allow"), "PATCH") {
			t.Errorf("PATCH %s: %d %v", path, status, err)
		}
	}
	// Ten outlets, and a sensor for each excerpt: 5 of the mains, 4 and 3 of the banks, 3 of each outlet.
	if kinds["outlet"] != 10 || kinds["sensor"] != 5+4+3+30 {
		t.Errorf("%d resources, %v", len(all), kinds)
	}
}

// What the kind and the PDU say of themselves is shown, and what the plant has is read from its status.
func TestRedfishValues(t *testing.T) {
	s := faces(t, "a1")
	pass(t, s.h, 1)
	st := s.m.Now().PDUs["a1"]
	outlet := s.get("a1", pduPath+"/Outlets/9")
	volts := outlet["Voltage"].(map[string]any)["Reading"].(float64)
	if outlet["PowerState"] != "On" || outlet["PowerEnabled"] != true || volts != *st.Status.Outlets[8].Volts ||
		outlet["Links"].(map[string]any)["BranchCircuit"].(map[string]any)["@odata.id"] != pduPath+"/Branches/2" {
		t.Errorf("outlet %v", outlet)
	}
	sensor := s.get("a1", outlet["Voltage"].(map[string]any)["DataSourceUri"].(string))
	if sensor["Reading"] != volts || sensor["ReadingUnits"] != "V" ||
		sensor["ReadingTime"] != s.get("a1", manager)["DateTime"] {
		t.Errorf("sensor %v", sensor)
	}

	// An outlet of a bank that is dead is off, and cannot be powered. One that is switched off can.
	pass(t, s.h, 1, plantapi.Act{Do: "breaker/open", Of: "a1/bank1"}, plantapi.Act{Do: "feed/off", Of: "a1/9"})
	dead, off := s.get("a1", pduPath+"/Outlets/1"), s.get("a1", pduPath+"/Outlets/9")
	if dead["PowerState"] != "Off" || dead["PowerEnabled"] != false || off["PowerState"] != "Off" ||
		off["PowerEnabled"] != true {
		t.Errorf("dead %v, off %v", dead, off)
	}
	bank := s.get("a1", pduPath+"/Branches/1")
	health := func(path string) any { return s.get("a1", path)["Status"].(map[string]any)["Health"] }
	if bank["BreakerState"] != "Tripped" || health(pduPath+"/Branches/1") != "Critical" || health(pduPath) != "Critical" ||
		health(pduPath+"/Branches/2") != "OK" || health(pduPath+"/Mains/1") != "OK" {
		t.Errorf("bank %v", bank)
	}
	pass(t, s.h, 1, plantapi.Act{Do: "breaker/close", Of: "a1/bank1"}, plantapi.Act{Do: "feed/off", Of: "a1/bank1"})
	if got := s.get("a1", pduPath+"/Branches/1")["BreakerState"]; got != "Off" {
		t.Errorf("a bank that is switched off is %v", got)
	}
}

const outlet2 = pduPath + "/Outlets/2"

// An action is the plant's own act, and SNMP sees at once what Redfish did, and the other way around.
func TestRedfishActsAreThePlants(t *testing.T) {
	s := faces(t, "a1")
	if status, code := s.post("a1", outlet2+"/Actions/Outlet.PowerControl", `{"PowerState":"Off"}`); status != 204 {
		t.Fatal(status, code)
	}
	if on := outlets(t, s.h, "a1"); on[1] || !on[0] || !slices.Equal(acts(t, s.h), []string{"feed/off a1/2"}) {
		t.Errorf("outlets %v, acts %v", on, acts(t, s.h))
	}
	if got := shown(t, s.m, "a1", outletCommand+"2"); got.Int() != 2 {
		t.Errorf("SNMP has the command as %v", got.Int())
	}
	if err := set(t, s.m, "a1", map[string]int{outletCommand + "2": 1}); err != nil {
		t.Fatal(err)
	}
	if got := s.get("a1", outlet2)["PowerState"]; got != "On" {
		t.Errorf("Redfish has the outlet as %v", got)
	}

	pass(t, s.h, 1, plantapi.Act{Do: "breaker/open", Of: "a1/bank1"})
	branch := pduPath + "/Branches/1/Actions/Circuit.BreakerControl"
	if status, code := s.post("a1", branch, `{"PowerState":"On"}`); status != 204 {
		t.Fatal(status, code)
	}
	if got := s.get("a1", pduPath+"/Branches/1")["BreakerState"]; got != "Normal" ||
		!slices.Contains(acts(t, s.h), "breaker/close a1/bank1") {
		t.Errorf("the breaker is %v, acts %v", got, acts(t, s.h))
	}
}

// A power cycle is off now and on after the delay of the kind, both in the plant's time.
func TestRedfishPowerCycle(t *testing.T) {
	s := faces(t, "a1")
	if status, code := s.post("a1", outlet2+"/Actions/Outlet.PowerControl", `{"PowerState":"PowerCycle"}`); status != 204 {
		t.Fatal(status, code)
	}
	for _, want := range []string{"Off", "Off", "On"} {
		if got := s.get("a1", outlet2)["PowerState"]; got != want {
			t.Errorf("%v, want %s", got, want)
		}
		pass(t, s.h, 2.5)
	}
}

// An outlet that is switched off while it is cycled stays off, by either face.
func TestOffAfterAPowerCycleStaysOff(t *testing.T) {
	s := faces(t, "a1")
	act := outlet2 + "/Actions/Outlet.PowerControl"
	for name, off := range map[string]func(){
		"redfish": func() {
			if status, code := s.post("a1", act, `{"PowerState":"Off"}`); status != 204 {
				t.Fatal(status, code)
			}
		},
		"snmp": func() {
			if err := set(t, s.m, "a1", map[string]int{outletCommand + "2": 2}); err != nil {
				t.Fatal(err)
			}
		},
	} {
		if status, code := s.post("a1", act, `{"PowerState":"PowerCycle"}`); status != 204 {
			t.Fatal(status, code)
		}
		pass(t, s.h, 1)
		off()
		pass(t, s.h, 10)
		if got := s.get("a1", outlet2)["PowerState"]; got != "Off" {
			t.Errorf("%s: %v", name, got)
		}
	}
}

func TestRedfishRefusesActions(t *testing.T) {
	s := faces(t, "a1")
	const control = outlet2 + "/Actions/Outlet.PowerControl"
	for _, c := range []struct {
		path, body string
		status     int
		code       string
	}{
		{control, `{}`, 400, "ActionParameterMissing"},
		{control, ``, 400, "ActionParameterMissing"},
		{control, `{"PowerState":"ForceOff"}`, 400, "ActionParameterValueNotInList"},
		{control, `{"PowerState":1}`, 400, "ActionParameterValueNotInList"},
		{control, `{"PowerState":"Off","Delay":1}`, 400, "ActionParameterUnknown"},
		{control, `{"PowerState":`, 400, "MalformedJSON"},
		{control, `["Off"]`, 400, "UnrecognizedRequestBody"},
		{control, `{"PowerState":"` + strings.Repeat("x", service.MaxBody) + `"}`, 413, "PayloadTooLarge"},
		{pduPath + "/Branches/1/Actions/Circuit.BreakerControl", `{"PowerState":"Off"}`, 400, "ActionParameterValueNotInList"},
		{pduPath + "/Branches/2/Actions/Circuit.BreakerControl", `{"PowerState":"On"}`, 400, "ActionNotSupported"},
		{pduPath + "/Outlets/11/Actions/Outlet.PowerControl", `{"PowerState":"On"}`, 404, "ResourceNotFound"},
	} {
		if status, code := s.post("a1", c.path, c.body); status != c.status || code != c.code {
			t.Errorf("%s %.40s: %d %s, want %d %s", c.path, c.body, status, code, c.status, c.code)
		}
	}
	record := s.record("a1")
	basic := func(user string) []string {
		r, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, record.Redfish, nil)
		r.SetBasicAuth(user, record.Password)
		return []string{"Authorization", r.Header.Get("Authorization")}
	}
	if status, code := s.post("a1", control, `{"PowerState":"Off"}`, basic("looks")...); status != 403 {
		t.Error("one who may only read:", status, code)
	}
	if status, code := s.post("a1", control, `{"PowerState":"Off"}`, basic("nobody")...); status != 401 {
		t.Error("nobody:", status, code)
	}
	if got := acts(t, s.h); len(got) != 0 {
		t.Errorf("acts %v", got)
	}
}

// A PDU whose kind does not switch offers no action, and shows nothing that the roost does not say.
func TestRedfishOfAPlainPDU(t *testing.T) {
	s := faces(t, "a1")
	plain := &PDU{Name: "bare", Feed: s.m.Now().PDUs["a1"].Feed, Status: s.m.Now().PDUs["a1"].Status}
	r := plain.redfish()
	if len(r.actions) != 0 {
		t.Errorf("actions %v", slices.Collect(maps.Keys(r.actions)))
	}
	for path, want := range map[string]string{manager: "DateTime ManagerType",
		pduPath + "/Outlets/1": "CurrentAmps Links PowerEnabled PowerState PowerWatts Voltage"} {
		if body, _, _ := r.Resource(path); names(body.(map[string]any)) != want {
			t.Errorf("%s has %s", path, names(body.(map[string]any)))
		}
	}
}

// A PDU without power takes no connection. With power back it does, at the same address, and its sessions are gone.
func TestRedfishDarkAndBack(t *testing.T) {
	s := faces(t, "a1", "b")
	login := `{"UserName":"admin","Password":"` + passphrase + `"}`
	status, header, _, err := s.send("b", http.MethodPost, "/redfish/v1/SessionService/Sessions", login, "Content-Type",
		"application/json")
	token := header.Get("X-Auth-Token")
	asked := func() int {
		status, _, _, err := s.send("b", http.MethodGet, pduPath, "", "X-Auth-Token", token)
		if err != nil {
			t.Fatal(err)
		}
		return status
	}
	if err != nil || status != http.StatusCreated || asked() != http.StatusOK {
		t.Fatal(status, err)
	}
	address := s.record("b").Redfish

	pass(t, s.h, 1, plantapi.Act{Do: "feed/off", Of: "row-2"})
	<-s.m.settled
	if _, _, _, err := s.send("b", http.MethodGet, "/redfish", ""); !errors.Is(err, syscall.ECONNREFUSED) {
		t.Errorf("a dark PDU: %v", err)
	}
	s.get("a1", pduPath)

	pass(t, s.h, 1, plantapi.Act{Do: "feed/on", Of: "row-2"})
	<-s.m.settled
	if got := s.record("b").Redfish; got != address || asked() != http.StatusUnauthorized {
		t.Errorf("back at %s, not %s", got, address)
	}
	s.get("b", pduPath)
}

// A PDU that is dark when it is opened takes no connection at all, and one that a loaded plant does not have neither.
func TestRedfishStartsDark(t *testing.T) {
	h := hosted(t, roost(t, nil))
	pass(t, h, 1, plantapi.Act{Do: "feed/off", Of: "row-2"})
	c := config("b")
	c.Accounts = []service.Account{{Name: "admin", Password: passphrase, Role: service.Administrator}}
	c.Things[0].Redfish = netip.MustParseAddrPort("127.0.0.1:0")
	m, _ := opened(t, h, c)
	if _, err := net.Dial("tcp", m.RedfishAddresses()["b"].String()); !errors.Is(err, syscall.ECONNREFUSED) {
		t.Errorf("a dark PDU: %v", err)
	}
}

// One step of a plant makes one status for both faces of 64 PDUs, however often they are asked.
func TestOneStatusForBothFaces(t *testing.T) {
	var things []string
	for i := range 63 {
		things = append(things, "a"+strconv.Itoa(i+1))
	}
	s := faces(t, append(things, "b")...)
	pass(t, s.h, 1)
	before := s.h.looks.Load()
	for _, r := range s.m.Inventory() {
		s.get(r.Thing, pduPath+"/Outlets/1")
		if !ask(s.m, r.Thing, request("reads", getRequest, outletPower+"1", 0)) {
			t.Fatal(r.Thing, "says nothing")
		}
	}
	if got := s.h.looks.Load() - before; got != 1 {
		t.Errorf("%d looks", got)
	}
}

// What the PDU and its kind say of themselves is shown as they say it, and each temperature probe that is plugged into it.
func TestRedfishOfWhatTheRoostSays(t *testing.T) {
	s := faces(t, "a1")
	of := s.m.Now().PDUs["a1"]
	warm := 31.5
	p := &PDU{Name: "a1", Feed: of.Feed, Status: of.Status,
		Own: plantfile.PDU{Serial: "S-1", Label: "left"},
		Kind: plantfile.PDUKind{Manage: &plantfile.Manage{Maker: "Example", Model: "M", PartNumber: "P", Firmware: "1.0",
			OutletType: "IEC_60320_C13"}},
		Probes: map[string]*plant.ProbeStatus{"front": {Temperature: &warm}, "draught": {Flow: &warm}}}
	r := p.redfish()
	for path, want := range map[string]map[string]any{
		pduPath: {"SerialNumber": "S-1", "UserLabel": "left", "Manufacturer": "Example", "Model": "M",
			"PartNumber": "P"},
		manager:                                {"FirmwareVersion": "1.0", "ManagerType": "Service"},
		pduPath + "/Outlets/1":                 {"OutletType": "IEC_60320_C13"},
		pduPath + "/Sensors/temperature-front": {"Reading": warm, "ReadingType": "Temperature", "ReadingUnits": "Cel"},
	} {
		got, _, _ := r.Resource(path)
		body, _ := got.(map[string]any)
		for name, value := range want {
			if body[name] != value {
				t.Errorf("%s: %s is %v", path, name, body[name])
			}
		}
		b, _ := json.Marshal(body)
		if unknown := redfishtest.Unknown(b); unknown != nil {
			t.Errorf("%s: DMTF knows nothing of %v", path, unknown)
		}
	}
	if _, _, is := r.Resource(pduPath + "/Sensors/temperature-draught"); is {
		t.Error("a probe of flow has a sensor of temperature")
	}
}

// A PDU whose address is taken when its power returns, or whose server ends with an error, is tried again each second, and
// says so once and once more when it is served.
func TestRedfishIsTriedAgain(t *testing.T) {
	var said strings.Builder
	s := facesTo(t, slog.New(slog.NewTextHandler(&said, nil)), "a1")
	looked := func() {
		t.Helper()
		select {
		case <-s.m.settled:
		case <-time.After(10 * time.Second): // only so that a test cannot hang
			t.Fatal("the listeners were not looked at")
		}
	}
	served := func() bool {
		status, _, _, err := s.send("a1", http.MethodGet, pduPath, "")
		return err == nil && status == http.StatusOK
	}
	second := func() {
		t.Helper()
		s.m.clock.(*clock.Driven).Advance(time.Second)
		looked()
	}
	address := strings.TrimPrefix(s.record("a1").Redfish, "https://")

	pass(t, s.h, 1, plantapi.Act{Do: "feed/off", Of: "row-1"})
	looked()
	other, err := net.Listen("tcp", address)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	pass(t, s.h, 1, plantapi.Act{Do: "feed/on", Of: "row-1"})
	looked()
	second()
	second()
	if err := other.Close(); err != nil {
		t.Fatal(err)
	}
	second()
	if !served() {
		t.Fatalf("not served once the address is free: %s", said.String())
	}
	count := func(words string) int { return strings.Count(said.String(), words) }
	if count("is not served by Redfish") != 1 || count("is served by Redfish again") != 1 {
		t.Errorf("said %s", said.String())
	}

	s.m.tcp.Lock()
	broken := s.m.thing("a1").web.served
	s.m.tcp.Unlock()
	said.Reset()
	if err := broken.Close(); err != nil {
		t.Fatal(err)
	}
	looked() // the end of the server is looked at
	second()
	if !served() || count("is no longer served by Redfish") != 1 || count("is served by Redfish again") != 1 {
		t.Errorf("served %v, said %s", served(), said.String())
	}
}
