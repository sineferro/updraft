// SPDX-License-Identifier: Apache-2.0

package manage

import (
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/sineferro/libhootl/redfish/service"
	"github.com/sineferro/roost/format/plantfile"

	"github.com/sineferro/updraft/internal/host"
	"github.com/sineferro/updraft/plant"
	"github.com/sineferro/updraft/plantapi"
)

const (
	rootPath  = "/redfish/v1"
	equipment = rootPath + "/PowerEquipment"
	pdusPath  = equipment + "/RackPDUs"
	pduPath   = pdusPath + "/1"
	manager   = rootPath + "/Managers/1"
)

type object = map[string]any

// action is one that a resource offers: the values of its parameter PowerState, and what each does.
type action struct {
	name   string
	values []string
	do     func(value string) []host.Timed
}

// resources are those of a PDU at one instant, by their paths, and the actions by their targets.
type resources struct {
	at      time.Time
	bodies  map[string]any
	actions map[string]action
	sensors []string
}

// redfish gives the PDU as Redfish shows it, made once.
func (p *PDU) redfish() *resources {
	p.made.Do(func() {
		p.resources = &resources{at: p.at, bodies: map[string]any{}, actions: map[string]action{}}
		p.resources.show(p)
	})
	return p.resources
}

// Resource is of service.Tree. Nothing can be patched.
func (r *resources) Resource(path string) (any, bool, bool) {
	body, ok := r.bodies[path]
	return body, false, ok
}

func link(path string) object { return object{"@odata.id": path} }

// add puts a resource at a path, of a type such as Outlet.v1_4_0.
func (r *resources) add(path, typ, id, name string, more object) {
	schema, _, _ := strings.Cut(typ, ".")
	more["@odata.id"], more["@odata.type"], more["Id"], more["Name"] = path, "#"+typ+"."+schema, id, name
	r.bodies[path] = more
}

func (r *resources) collection(path, schema, name string, members []string) {
	links := []any{}
	for _, m := range members {
		links = append(links, link(m))
	}
	r.bodies[path] = object{"@odata.id": path, "@odata.type": "#" + schema + "." + schema, "Name": name,
		"Members": links, "Members@odata.count": len(links)}
}

// sensor adds a sensor, and gives the excerpt of it that the resource of what is measured has.
func (r *resources) sensor(id, name, kind, units string, reading float64) object {
	path := pduPath + "/Sensors/" + id
	r.add(path, "Sensor.v1_9_0", id, name, object{"Reading": reading, "ReadingType": kind, "ReadingUnits": units,
		"ReadingTime": r.at.Format(time.RFC3339Nano)})
	r.sensors = append(r.sensors, path)
	return object{"Reading": reading, "DataSourceUri": path}
}

// measured puts into body what the plant has of the lines of a circuit or an outlet.
func (r *resources) measured(body object, id, name string, watts float64, lines plant.Lines) {
	body["PowerWatts"] = r.sensor(id+"-power", name+" power", "Power", "W", watts)
	if lines.Amps != nil {
		body["CurrentAmps"] = r.sensor(id+"-current", name+" current", "Current", "A", *lines.Amps)
	}
	phases := object{}
	for _, l := range lines.Three {
		if l.Amps != nil {
			phases["Line"+strings.TrimPrefix(l.Line, "L")] = r.sensor(id+"-current-"+l.Line,
				name+" current of "+l.Line, "Current", "A", *l.Amps)
		}
	}
	if len(phases) > 0 {
		body["PolyPhaseCurrentAmps"] = phases
	}
	if lines.Volts != nil {
		body["Voltage"] = r.sensor(id+"-voltage", name+" voltage", "Voltage", "V", *lines.Volts)
	}
}

// health is a Status: Critical for what has tripped, and for what is above it.
func health(tripped bool) object {
	if tripped {
		return object{"Health": "Critical"}
	}
	return object{"Health": "OK"}
}

func tripped(f *plant.FeedStatus) bool { return f.Breaker != nil && f.Breaker.Open }

// circuit is a mains or a branch.
func (r *resources) circuit(path, id, name, kind string, f *plant.FeedStatus) object {
	body := object{"CircuitType": kind, "Status": health(tripped(f))}
	r.measured(body, strings.ToLower(kind)+id, name, f.Watts, f.Lines)
	if f.Breaker != nil {
		state := "Normal"
		switch {
		case f.Breaker.Open:
			state = "Tripped"
		case f.Off:
			state = "Off"
		}
		body["BreakerState"] = state
	}
	r.add(path, "Circuit.v1_7_0", id, name, body)
	return body
}

// offer puts an action into body, and keeps what it does.
func (r *resources) offer(body object, path, name string, a action) {
	target := path + "/Actions/" + name
	a.name = name
	r.actions[target] = a
	body["Actions"] = object{"#" + name: object{"target": target, "PowerState@Redfish.AllowableValues": a.values}}
}

func does(do plant.Verb, of string) []host.Timed {
	return []host.Timed{{Act: plantapi.Act{Do: string(do), Of: of}}}
}

// switching is that of one outlet.
func switching(of string, cycle time.Duration) action {
	a := action{values: []string{"On", "Off"}}
	if cycle > 0 {
		a.values = append(a.values, "PowerCycle")
	}
	a.do = func(value string) []host.Timed {
		switch value {
		case "On":
			return does(plant.FeedOn, of)
		case "Off":
			return does(plant.FeedOff, of)
		}
		back := does(plant.FeedOn, of)[0]
		back.After = cycle
		return append(does(plant.FeedOff, of), back)
	}
	return a
}

func (r *resources) show(p *PDU) {
	kind := p.Kind.Manage
	r.bodies[rootPath] = object{"Managers": link(rootPath + "/Managers"), "PowerEquipment": link(equipment)}
	own := object{"ManagerType": "Service", "DateTime": r.at.Format(time.RFC3339Nano)}
	pdu := object{"EquipmentType": "RackPDU", "Mains": link(pduPath + "/Mains"), "Branches": link(pduPath + "/Branches"),
		"Outlets": link(pduPath + "/Outlets"), "Metrics": link(pduPath + "/Metrics"), "Sensors": link(pduPath + "/Sensors")}
	set := func(body object, name, value string) {
		if value != "" {
			body[name] = value
		}
	}
	set(pdu, "SerialNumber", p.Own.Serial)
	set(pdu, "UserLabel", p.Own.Label)
	var switched bool
	var cycle time.Duration
	var outletType string
	if kind != nil {
		set(own, "FirmwareVersion", kind.Firmware)
		set(pdu, "Manufacturer", kind.Maker)
		set(pdu, "Model", kind.Model)
		set(pdu, "PartNumber", kind.PartNumber)
		switched, outletType = kind.Switched, kind.OutletType
		cycle = cycleOf(kind)
	}
	r.collection(rootPath+"/Managers", "ManagerCollection", "Managers", []string{manager})
	r.add(manager, "Manager.v1_19_0", "1", "Manager", own)
	r.add(equipment, "PowerEquipment.v1_2_0", "PowerEquipment", "Power Equipment", object{"RackPDUs": link(pdusPath)})
	r.collection(pdusPath, "PowerDistributionCollection", "Rack PDUs", []string{pduPath})

	mains := pduPath + "/Mains/1"
	r.collection(pduPath+"/Mains", "CircuitCollection", "Mains", []string{mains})
	metrics := r.circuit(mains, "1", "Mains", "Mains", p.Feed)["PowerWatts"]
	r.add(pduPath+"/Metrics", "PowerDistributionMetrics.v1_3_0", "Metrics", "Metrics", object{"PowerWatts": metrics})

	worst, banks := tripped(p.Feed), make([]string, len(p.Status.Banks))
	held := make([][]string, len(banks)) // the outlets of each
	all := make([]string, len(p.Status.Outlets))
	for i, o := range p.Status.Outlets {
		n := strconv.Itoa(i + 1)
		path, feed := pduPath+"/Outlets/"+n, p.Feed
		all[i] = path
		body := object{}
		if o.Bank > 0 {
			feed = p.Status.Banks[o.Bank-1]
			held[o.Bank-1] = append(held[o.Bank-1], path)
			body["Links"] = object{"BranchCircuit": link(pduPath + "/Branches/" + strconv.Itoa(o.Bank))}
		}
		// A switch shows at once, and what is upstream of it from the step that follows, as the plant's "live" does. So "live"
		// of the outlet itself, which lags its own switch by a step, is not what is shown.
		enabled := feed.Live && !feed.Off
		state := "Off"
		if enabled && o.On {
			state = "On"
		}
		body["PowerEnabled"], body["PowerState"] = enabled, state
		set(body, "OutletType", outletType)
		r.measured(body, "outlet"+n, "Outlet "+n, o.Watts, o.Lines)
		if switched {
			r.offer(body, path, "Outlet.PowerControl", switching(p.Name+"/"+n, cycle))
		}
		r.add(path, "Outlet.v1_4_0", n, "Outlet "+n, body)
	}
	r.collection(pduPath+"/Outlets", "OutletCollection", "Outlets", all)
	for i, bank := range p.Status.Banks {
		n := strconv.Itoa(i + 1)
		banks[i], worst = pduPath+"/Branches/"+n, worst || tripped(bank)
		body := r.circuit(banks[i], n, "Branch "+n, "Branch", bank)
		links := []any{}
		for _, o := range held[i] {
			links = append(links, link(o))
		}
		body["Links"] = object{"Outlets": links, "Outlets@odata.count": len(links)}
		if bank.Breaker == nil {
			continue
		}
		load := float64(100 * bank.Breaker.Load)
		body["PowerLoadPercent"] = r.sensor("branch"+n+"-load", "Branch "+n+" load", "Percent", "%", load)
		if switched {
			of := p.Name + "/bank" + n
			r.offer(body, banks[i], "Circuit.BreakerControl", action{values: []string{"On"},
				do: func(string) []host.Timed { return does(plant.BreakerClose, of) }})
		}
	}
	r.collection(pduPath+"/Branches", "CircuitCollection", "Branches", banks)
	pdu["Status"] = health(worst)
	r.add(pduPath, "PowerDistribution.v1_4_0", "1", p.Name, pdu)

	for _, name := range slices.Sorted(maps.Keys(p.Probes)) {
		if t := p.Probes[name].Temperature; t != nil {
			r.sensor("temperature-"+strings.ReplaceAll(name, "/", "-"), name, "Temperature", "Cel", *t)
		}
	}
	r.collection(pduPath+"/Sensors", "SensorCollection", "Sensors", r.sensors)
}

// chosen is the value of an action that a request gives.
func (a action) chosen(sent map[string]any) (string, error) {
	const parameter = "PowerState"
	for _, name := range slices.Sorted(maps.Keys(sent)) {
		if name != parameter {
			return "", &service.Problem{ID: "ActionParameterUnknown", Args: []string{a.name, name}}
		}
	}
	given, is := sent[parameter]
	if !is {
		return "", &service.Problem{ID: "ActionParameterMissing", Args: []string{a.name, parameter}}
	}
	value, is := given.(string)
	if !is || !slices.Contains(a.values, value) {
		// What is no string is not repeated, as it may be as large as the body.
		return "", &service.Problem{ID: "ActionParameterValueNotInList", Args: []string{value, parameter, a.name}}
	}
	return value, nil
}

// cycleOf is how long an outlet of a kind that is power-cycled stays off.
func cycleOf(kind *plantfile.Manage) time.Duration {
	return time.Duration(float64(kind.CycleSeconds * float64(time.Second)))
}
