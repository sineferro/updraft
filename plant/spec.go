// SPDX-License-Identifier: Apache-2.0

// Package plant joins the parts of the model into one: feeds with their breakers, devices, rooms and loops of coolant, that act
// on each other step by step. A Plant says what there is, by names. New makes a Model of it, Rest and Step say what becomes of
// it, and Act changes something: a feed is lost, a pump stops.
//
// Like all of the model it has no clock, file or network: a State goes in and another comes out. Package fromroost makes a
// Plant of one that a roost has, and a program may as well build one.
//
// Units of a Plant, of acts and of a Status are those of data sheets: C, W, Pa and m3/s for air, l/min and kPa for coolant and
// water, J/K, seconds. What goes to and from a device that is outside, in Told and Next, and what is in an Output are in the
// units of package edge: m3/s and Pa for coolant and water too.
package plant

// Plant says what there is. Kinds hold the numbers of things that come many times, and the others name a kind and a place.
//
// A name may hold one range: r{1..20} stands for r1 to r20, all alike. In what such an entry says, {} is the number of the one
// in question, so that r{1..20} may hang on whip-{}. In a rack it is the number of the rack, also for the devices in it.
//
// A number that is left out is one that New refuses to go without, or one that it fills in: see Model.Filled.
//
// As YAML it is read back as it was, but that an empty map or list is read back as none.
type Plant struct {
	// The longest step in seconds, 0.001 to 3600. 1 if it is left out. Longer ones take less work and are coarser: breakers,
	// batteries and caps still act at their instants, and temperatures lag. A coolant loop has its plant step at least
	// each time that an eighth of its volume has gone round.
	Step *float64 `yaml:"step"`
	// The numbers of what the others name.
	Kinds Kinds `yaml:"kinds"`
	// By name, what carries power.
	Feeds map[string]Feed `yaml:"feeds,omitempty"`
	// By name, the PDUs. A cord of a device, a pump and a chiller are plugged into one by naming it in place of a feed: each
	// then gets an outlet that is free, from the bank with the most free ones. `r1-a/5` is one outlet of r1-a. An air handler,
	// a door, another feed and another PDU have to name one so.
	PDUs map[string]PDU `yaml:"pdus,omitempty"`
	// By name, the rooms with their aisles and air handlers.
	Rooms map[string]Room `yaml:"rooms,omitempty"`
	// By name, the racks with their doors and devices.
	Racks map[string]Rack `yaml:"racks,omitempty"`
	// By name, the devices that stand in no rack.
	Devices map[string]Device `yaml:"devices,omitempty"`
	// By name, the loops of coolant.
	Loops map[string]Loop `yaml:"loops,omitempty"`
	// By name, the probes that read a temperature somewhere, as those that are plugged into a PDU.
	Probes map[string]Probe `yaml:"probes,omitempty"`
	// By name, the programs that hold a group of devices under a limit by capping them.
	Capping map[string]Capping `yaml:"capping,omitempty"`
	// By name, the jobs whose load goes up and down on many devices at once.
	Jobs map[string]Job `yaml:"jobs,omitempty"`
	// By name, the pods that may be worked out in processes of their own. They change nothing in a plant that is worked out
	// whole.
	Pods map[string]Pod `yaml:"pods,omitempty" json:",omitempty"`
}

// Kinds are numbers by the name that places have for them.
type Kinds struct {
	// Trip curves.
	Breakers map[string]BreakerKind `yaml:"breakers,omitempty"`
	// Outlets, and the breakers before them.
	PDUs map[string]PDUKind `yaml:"pdus,omitempty"`
	// What draws power and gives off heat.
	Devices map[string]DeviceKind `yaml:"devices,omitempty"`
	// How racks are built.
	Racks map[string]RackKind `yaml:"racks,omitempty"`
	// Cooled doors at the back of racks.
	Doors map[string]DoorKind `yaml:"doors,omitempty"`
	// How the space between two rows is closed off.
	Aisles map[string]AisleKind `yaml:"aisles,omitempty"`
	// What cools the air of a room.
	AirHandlers map[string]AirHandlerKind `yaml:"airHandlers,omitempty"`
	// Pumps, coolant and exchanger of a loop.
	Loops map[string]LoopKind `yaml:"loops,omitempty"`
	// Batteries that go on once a feed is lost.
	UPS map[string]UPSKind `yaml:"ups,omitempty"`
	// When a program caps devices and lets them go, and how long that takes.
	Capping map[string]CappingKind `yaml:"capping,omitempty"`
}

// From says where a number comes from.
type From string

// Where a number may come from.
const (
	Measured   From = "measured"
	DataSheet  From = "data-sheet"
	Published  From = "published"
	Fitted     From = "fitted"
	ReadOff    From = "read-off-a-figure"
	Invented   From = "invented"
	Unstated   From = "unstated" // of a number for which nobody said it. A Plant leaves From empty
	everything      = "measured, data-sheet, published, fitted, read-off-a-figure or invented"
)

// Origin says where the numbers of a group come from.
type Origin struct {
	// Where the numbers beside it and below it come from: `measured`, `data-sheet`, `published`, `fitted`, `read-off-a-figure`
	// or `invented`.
	From From `yaml:"from"`
	// The same for single ones, by their key, as `stores`, or by the end of their place, as `parts/gpu{1..8}/stores`.
	Except map[string]From `yaml:"except,omitempty"`
}

// BreakerKind is a trip curve.
type BreakerKind struct {
	Origin `yaml:",inline"`
	// Pairs of a load, as a part of the rating, and the seconds after which it opens the breaker.
	Points [][2]float64 `yaml:"points,omitempty"`
	// The least and the most steady load before the maker's tests, as parts of the rating. `[0, 1]` if it is left out.
	TestedFrom *[2]float64 `yaml:"testedFrom"`
	// Which of the two readings of the curve opens it, `early` or `late`. Early if it is left out.
	RunsOn string `yaml:"runsOn"`
}

// Feed carries power.
type Feed struct {
	Origin `yaml:",inline"`
	// The feed that it hangs on. The mains if it is left out.
	On string `yaml:"on"`
	// The kind of its breaker. None if it is left out, and then it never opens.
	Breaker string `yaml:"breaker"`
	// W, the load at which the curve of its breaker has 1. If it has three lines, that of all three together when they are
	// alike: each may carry the current of a third, and the first that is too hot opens all. On one line or two it is the load
	// itself.
	Rating float64 `yaml:"rating"`
	// The line that it is on, of those of the feed that it hangs on: `L1`, `L2` or `L3` for one and neutral, and `L1-L2`,
	// `L2-L3` or `L3-L1` for two. If it is left out it has all that the other has, and what draws from three lines draws from
	// each alike.
	Line string `yaml:"line"`
	// What a transformer in it loses. Nothing if it is left out.
	Loss *Loss `yaml:"loss"`
	// The kind of UPS that it is. What hangs on it goes on for a while once the feed that it is `on` has no power. It has
	// neither a breaker nor a loss: they go to the feed before it, to those behind it, and into its kind. None if it is left
	// out.
	UPS string `yaml:"ups"`
	// It is behind a transfer switch, which turns it to another feed once the one that it is `on` is dark. None if it is left
	// out.
	Transfer *Transfer `yaml:"transfer"`
	// It is a generator, or a set of them. It hangs `on` nothing, and runs while a transfer switch calls for it.
	Generator *Generator `yaml:"generator"`
}

// Transfer is a transfer switch. Its times have to be said.
type Transfer struct {
	// The feed that it turns to, as that of a generator or of a second utility.
	Other string `yaml:"other"`
	// s that the first feed has to be dark until it calls for the generator behind the other. It turns once the other has
	// power.
	Waits *float64 `yaml:"waits"`
	// s that it gives nothing when it turns, and when it turns back. 0 for one that never lets go of both.
	Gap *float64 `yaml:"gap"`
	// s that the first feed has to have power again until it turns back. It does so at once if the other is dark.
	Returns *float64 `yaml:"returns"`
}

// Generator is what gives power once the utility is gone.
type Generator struct {
	// s from the call until it gives power, 1 or more. It has to be said.
	Starts *float64 `yaml:"starts"`
}

// PDUKind is a strip of outlets, with a breaker for all, or for each bank of them, or both.
type PDUKind struct {
	Origin `yaml:",inline"`
	// The kind of breaker that all of it is behind. None if it is left out.
	Breaker string `yaml:"breaker"`
	// W, of that breaker.
	Rating float64 `yaml:"rating"`
	// V between a line and neutral, for the amperes in its status. None are told if it is left out. A PDU that has them names
	// its line, or its banks do, as amperes hang on that.
	Volts float64 `yaml:"volts"`
	// How many outlets it has, if they are in no banks.
	Outlets int `yaml:"outlets"`
	// Its banks. Outlets are numbered from 1, bank by bank.
	Banks []Bank `yaml:"banks,omitempty"`
}

// Bank is some outlets behind one breaker.
type Bank struct {
	// The kind of its breaker. None if it is left out.
	Breaker string `yaml:"breaker"`
	// W, of its breaker.
	Rating float64 `yaml:"rating"`
	// How many it has.
	Outlets int `yaml:"outlets"`
	// The line of the PDU that it is on, as that of a feed.
	Line string `yaml:"line"`
}

// PDU is one of a kind. It is a feed itself, and so are its banks, as `r1-a/bank1`, and its outlets, as `r1-a/5`: each can be
// turned off and on, and the breaker of a bank opens for that bank. A probe that is plugged into it has it as its `feed`.
type PDU struct {
	// Its kind.
	Kind string `yaml:"kind"`
	// The feed that it hangs on. The mains if it is left out.
	On string `yaml:"on"`
	// The line of that feed that it is on, as that of a feed.
	Line string `yaml:"line"`
}

// Loss is what is lost where power is turned into other power.
type Loss struct {
	// W that it can give.
	Rated float64 `yaml:"rated"`
	// Three or more pairs of a load, as a part of that, and the efficiency there, 0 to 1.
	Efficiency [][2]float64 `yaml:"efficiency,omitempty"`
}

// DeviceKind is a device by its parts, or one that somebody else works out.
type DeviceKind struct {
	Origin `yaml:",inline"`
	// Whoever steps the plant says what the device draws and gives off. It then has no parts, fans, supplies or streams here.
	Outside bool `yaml:"outside"`
	// How many feeds it hangs on, if it is outside. Else its supplies say it. 1 if it is left out.
	Cords int `yaml:"cords"`
	// How many loops it hangs on, if it is outside. Else its streams say it.
	Circuits int `yaml:"circuits"`
	// By name, what draws power and warms.
	Parts map[string]Part `yaml:"parts,omitempty"`
	// By name, what moves its air and its coolant.
	Fans map[string]Fan `yaml:"fans,omitempty"`
	// By name, what turns the power of a feed into that of the parts. If there is none it draws from one feed without loss.
	Supplies map[string]Supply `yaml:"supplies,omitempty"`
	// What each cord gives while all work, in any unit. By the ratings of the supplies if it is left out.
	Shares []float64 `yaml:"shares,omitempty"`
	// The streams of air through it, side by side.
	Air []Stream `yaml:"air,omitempty"`
	// Its circuits of coolant.
	Coolant []Stream `yaml:"coolant,omitempty"`
	// m3/s of air at full speed with nothing in the way. Only of a device that is outside: else its streams say it.
	Flow float64 `yaml:"flow"`
	// Pa against it that stop that flow at full speed. Any device needs it that has air and stands in a rack.
	Stops float64 `yaml:"stops"`
	// The air that comes from its cold side, where that is less than all. All of it if it is left out.
	Intake *Intake `yaml:"intake"`
	// How straight the flow falls with the pressure, 0 to 0.95. 0.6 if it is left out.
	Line *float64 `yaml:"line"`
	// How far the sensor at its inlet is wrong once the pressure stops the flow, 0 to 1. 0 if it is left out.
	Misreads float64 `yaml:"misreads"`
	// How many rack units it takes, up to 100. 1 if it is left out.
	Units int `yaml:"units"`
	// C at the inlet above which a run says so. Nothing else follows from it. None if it is left out.
	InletLimit *float64 `yaml:"inletLimit"`
}

// Intake is the air that a device takes from its cold side.
type Intake struct {
	// m3/s at full speed with nothing in the way.
	Flow float64 `yaml:"flow"`
	// Pa that stop it.
	Stops float64 `yaml:"stops"`
}

// Part draws power, and warms by all of it.
type Part struct {
	// W without a load.
	Idle float64 `yaml:"idle"`
	// W with all of its load at its full clock.
	Busy float64 `yaml:"busy"`
	// The exponent of the clock in what it draws, 1 to 3. 2 if it is left out.
	ClockExponent *float64 `yaml:"clockExponent"`
	// W more for each degree above `leaksFrom`.
	Leaks float64 `yaml:"leaks"`
	// C.
	LeaksFrom float64 `yaml:"leaksFrom"`
	// W that no cap takes it below.
	Lowest float64 `yaml:"lowest"`
	// J/K. If it is left out the part warms nothing but the air around the device, at once.
	Stores float64 `yaml:"stores"`
	// K/W from its sensor to its body.
	Within float64 `yaml:"within"`
	// W/K to the stream that it stands in, at the full flow of its place.
	Passes float64 `yaml:"passes"`
	// W/K to the air around the device, at any flow.
	ToAir float64 `yaml:"toAir"`
	// J/K of the die alone. The die is `within` of the rest of the part, and the sensor reads it. One body if it is left out.
	Die float64 `yaml:"die,omitempty" json:",omitempty"`
	// C of its sensor above which a run says so. Nothing else follows from it. None if it is left out.
	Limit *float64 `yaml:"limit"`
}

// Fan moves the air of a device, or is a pump in it.
type Fan struct {
	// W while it is on, at any speed.
	Still float64 `yaml:"still"`
	// W more at full speed.
	Turning float64 `yaml:"turning"`
	// The supply that it is in. It stands while that has failed or has no feed, and turns on if a limit took that off. None if
	// it is left out.
	Supply string `yaml:"supply"`
	// How fast it turns, by temperatures. Left out, a fan in the air gets the default curve: by the inlet, 0.2 of full speed at
	// 23 C up to 0.7 at 41, and by each part with a body of its device, unless it is in a supply. A pump that moves coolant alone
	// has none and turns fully.
	Curve *Curve `yaml:"curve,omitempty" json:",omitempty"`
}

// Curve is the speed of a fan by temperatures: the most that any of its lines wants. A line is pairs of a temperature in C and a
// speed from 0 to 1, is straight from pair to pair, and flat outside of them.
type Curve struct {
	// By what the sensor at the inlet shows.
	Inlet [][2]float64 `yaml:"inlet,omitempty" json:",omitempty"`
	// By the sensor of each part of `of`. Left out with an `of`, each by a line of its own: 0.2 at 35 K below its limit, and full
	// at the limit, which is 85 C for a part without one.
	Parts [][2]float64 `yaml:"parts,omitempty" json:",omitempty"`
	// The parts that `parts` is for. All with a body if it is left out.
	Of []string `yaml:"of,omitempty" json:",omitempty"`
	// How much of full speed the speed may go up in a second. 0.02 if it is left out.
	Rises *float64 `yaml:"rises,omitempty" json:",omitempty"`
	// And down. 0.005 if it is left out.
	Falls *float64 `yaml:"falls,omitempty" json:",omitempty"`
	// Nobody states its numbers, which are not counted among those of the plant.
	Default bool `yaml:"default,omitempty" json:",omitempty"`
}

// Supply turns the power of a feed into that of the parts.
type Supply struct {
	// The cord that it is on, from 1. 1 if it is left out.
	Cord int `yaml:"cord"`
	// W that it can give.
	Rated float64 `yaml:"rated"`
	// Three or more pairs of a load, as a part of that, and the efficiency there, 0 to 1. No loss if it is left out.
	Efficiency [][2]float64 `yaml:"efficiency,omitempty"`
	// In place of `efficiency`, what it loses as a part of what it can give: at no load, and by the load and by its square.
	Loss *[3]float64 `yaml:"loss,omitempty" json:",omitempty"`
	// Pairs of a load, as a part of what it can give, and seconds: it goes off once its mean load over so many seconds is above
	// that. Its load goes to the others. It never does if they are left out.
	Limits [][2]float64 `yaml:"limits,omitempty"`
	// How often it comes on again by itself, -1 for always. It stays off if it is left out.
	Retries int `yaml:"retries"`
	// s that it is off before that.
	RetryAfter float64 `yaml:"retryAfter"`
	// s on without a break after which its retries are counted anew. Never if it is left out.
	Forgets float64 `yaml:"forgets"`
	// s that it goes on without its feed at all of what it can give, and longer with less. 0 if it is left out.
	HoldUp float64 `yaml:"holdUp"`
	// J/K, as of a part.
	Stores float64 `yaml:"stores"`
	// K/W, as of a part.
	Within float64 `yaml:"within"`
	// W/K, as of a part.
	Passes float64 `yaml:"passes"`
	// W/K, as of a part.
	ToAir float64 `yaml:"toAir"`
}

// Stream is air or coolant on its way through a device.
type Stream struct {
	// With all its fans at full speed and nothing in the way: m3/s of air, l/min of coolant.
	Flow float64 `yaml:"flow"`
	// l/min that a circuit of coolant lets pass at 1 kPa.
	Passes float64 `yaml:"passes"`
	// What it passes, from the inlet to the outlet.
	Stages []Stage `yaml:"stages,omitempty"`
	// That of the flow in what a part passes to it, 0 to 1. 0.33 for air and 0 for coolant if it is left out.
	Exponent *float64 `yaml:"exponent"`
	// How far a part lives by the fans that it is `behind`, 0 to 1. 0.7 if it is left out.
	Walls *float64 `yaml:"walls"`
	// The part of the pressure of its fans that the rest of the stream takes, 0 to 1. 0.4 if it is left out.
	Chassis *float64 `yaml:"chassis"`
	// What flows back through a fan that is out, as a part of what a fan gives. 0.5 if it is left out.
	Hole *float64 `yaml:"hole"`
}

// Stage is what stands side by side in a stream.
type Stage struct {
	// The names of fans, parts and supplies. Each may hold a range.
	Past []string `yaml:"past,omitempty"`
	// By name, the part of the stream that passes a part. Evenly if it is left out.
	Share map[string]float64 `yaml:"share,omitempty"`
	// By name, the fans that a part gets its flow from first. All if it is left out.
	Behind map[string][]string `yaml:"behind,omitempty"`
	// How far all of it mixes before the next stage: 0 for a duct, 1 for all.
	Mixes float64 `yaml:"mixes"`
}

// RackKind says how a rack is built.
type RackKind struct {
	Origin `yaml:",inline"`
	// m3/s of air past its devices at 1 Pa. 0.016 if it is left out, as of a rack with foam strips.
	Leak *float64 `yaml:"leak"`
	// m3/s through the place of a device that is out, at 1 Pa.
	Gap float64 `yaml:"gap"`
	// The part of what its devices breathe that comes round or over the row from the hot side, 0 to 1, while no aisle beside it
	// is contained. 0.2 if it is left out.
	HotShare *float64 `yaml:"hotShare"`
	// That part grows as less air is supplied. Else it stays. It needs a cold aisle that gets its air from a floor.
	ByMix bool `yaml:"byMix"`
	// What its pipes cost the coolant of its devices. Nothing if it is left out.
	Manifold *Drop `yaml:"manifold"`
	// Rack units that it has, which say how high the layers of air of its hall lie. 42 if it is left out.
	Units int `yaml:"units,omitempty"`
}

// Drop is what coolant loses on a way, by one point of it.
type Drop struct {
	// l/min.
	Flow float64 `yaml:"flow"`
	// kPa at that flow.
	Drop float64 `yaml:"drop"`
}

// Exchanger passes heat from what is cooled to water, by a line of a data sheet.
type Exchanger struct {
	// W/K at the two flows, or `watts` and `difference` in its place.
	UA float64 `yaml:"ua"`
	// W at the two flows.
	Watts float64 `yaml:"watts"`
	// K between what comes in on the two sides, for those watts.
	Difference float64 `yaml:"difference"`
	// Of what is cooled: m3/s of air, l/min of coolant.
	Flow float64 `yaml:"flow"`
	// l/min of water.
	Water float64 `yaml:"water"`
	// The exponent of the flow on the side of what is cooled, 0 to 1. 0.7 if it is left out.
	Exponent *float64 `yaml:"exponent"`
	// The same of the water. 0.7 if it is left out.
	WaterExponent *float64 `yaml:"waterExponent"`
	// The part of its resistance that is on the side of the water, 0 to 1. 0.5 if it is left out.
	WaterPart *float64 `yaml:"waterPart"`
}

// DoorKind is a cooled door at the back of a rack.
type DoorKind struct {
	Origin `yaml:",inline"`
	// Its coil.
	Coil Exchanger `yaml:"coil"`
	// J/K of its metal and the water in it.
	Stores float64 `yaml:"stores"`
	// What it costs the air, Pa at a flow V in m3/s: the first times V and the second times V squared.
	Drag [2]float64 `yaml:"drag"`
	// The part of the air that passes beside the coil, 0 to 1.
	Bypass float64 `yaml:"bypass"`
	// Pa that its fans add at full speed. 0 for a passive door.
	Push float64 `yaml:"push"`
	// W that they draw at full speed.
	Fans float64 `yaml:"fans"`
	// l/min of water that it lets pass at 1 kPa.
	Passes float64 `yaml:"passes"`
}

// AisleKind says how an aisle is closed off.
type AisleKind struct {
	Origin `yaml:",inline"`
	// m3/s through its gaps to the room at 1 Pa, while it is contained.
	Leak float64 `yaml:"leak"`
	// m3/s through its tiles from the floor, or its grilles to the ceiling, at 1 Pa.
	Opening float64 `yaml:"opening"`
	// Pa against the room, either way, above which its weakest panel goes and the aisle is open. Left out, no breach is
	// worked out: in a sound containment the fans of the servers are in trouble from back pressure long before a panel goes.
	Holds *float64 `yaml:"holds"`
}

// AirHandlerKind is a fan with a coil.
type AirHandlerKind struct {
	Origin `yaml:",inline"`
	// m3/s at full speed.
	Flow float64 `yaml:"flow"`
	// m3/s that pass it at 1 Pa while it stands. 0 if it has a damper.
	Standing float64 `yaml:"standing"`
	// W that its fan draws at full speed, and warms the air by.
	Fan float64 `yaml:"fan"`
	// Its coil.
	Coil Exchanger `yaml:"coil"`
	// l/min of water that it lets pass at 1 kPa, if it hangs on a loop.
	Passes float64 `yaml:"passes"`
	// J/K of the metal of its coil and the water in it. 0 for a coil that is there at once. If it is left out, 60 s of the
	// UA of `coil`, to a whole number.
	Stores *float64 `yaml:"stores"`
	// s that its fan takes from standing to full speed, and back. 0 for at once. 30 if it is left out.
	Ramp *float64 `yaml:"ramp"`
	// mm above the floor that the racks stand on at which it draws air in, which counts in a hall without a ceiling. 2000 if
	// it is left out.
	Draws *float64 `yaml:"draws"`
	// The same for where it blows air out, in a hall without a floor. 300 if it is left out.
	Blows *float64 `yaml:"blows"`
}

// LoopKind is what drives and cools a loop.
type LoopKind struct {
	Origin `yaml:",inline"`
	// `water`, or `pg25` for water with a quarter of propylene glycol.
	Coolant string `yaml:"coolant"`
	// l.
	Volume float64 `yaml:"volume"`
	// The exponent of the flow in the drop of every way, 1 to 2. 1.7 if it is left out.
	Exponent *float64 `yaml:"exponent"`
	// How many pumps it has.
	Pumps int `yaml:"pumps"`
	// They are in a row, and not side by side.
	InSeries bool `yaml:"inSeries"`
	// One pump at full speed.
	Pump Pump `yaml:"pump"`
	// The way through exchanger and filter, before the place where a pressure is held. It costs nothing if it is left out.
	Unit *Drop `yaml:"unit"`
	// The way beyond it that all branches share. It costs nothing if it is left out.
	Common *Drop `yaml:"common"`
	// What passes the heat to the water of the facility, or to the loop that cools it.
	Exchanger Exchanger `yaml:"exchanger"`
	// l/min of coolant that the far side of the exchanger lets pass at 1 kPa, if another loop cools it.
	Passes float64 `yaml:"passes"`
	// What cools it in place of an exchanger. It has the one or the other.
	Chillers *Chillers `yaml:"chillers"`
}

// Chillers are machines, all alike, that take heat out of a loop with power, and get rid of it outside. How warm it is there
// changes nothing.
type Chillers struct {
	// How many there are.
	Number int `yaml:"number"`
	// W of heat that each takes out at most.
	Watts float64 `yaml:"watts"`
	// W of heat for each W that it draws, at any load.
	COP float64 `yaml:"cop"`
	// s from the return of its power, however short it was away, until it cools again. It has to be said, as all hangs on it.
	Restart *float64 `yaml:"restart"`
	// s that one takes from nothing to all that it can, once its restart is over. 0 for at once. 180 if it is left out.
	Ramp *float64 `yaml:"ramp"`
}

// Pump is a pump by two points of its curve.
type Pump struct {
	// kPa without a flow.
	Head float64 `yaml:"head"`
	// kPa less at the flow `at`.
	Falls float64 `yaml:"falls"`
	// l/min.
	At float64 `yaml:"at"`
	// W that it draws at full speed.
	Watts float64 `yaml:"watts"`
}

// Room is a hall, with one temperature outside of its aisles.
type Room struct {
	Origin `yaml:",inline"`
	// m3 of the open room.
	Volume float64 `yaml:"volume"`
	// Layers is into how many the air of the open room and of each aisle is taken apart by height, as package room has it.
	// It is taken as a whole if this is left out.
	Layers int `yaml:"layers,omitempty"`
	// Stack is the part of what a device sheds past its stream that goes into the air of the one right above it, 0 to 1.
	Stack float64 `yaml:"stack,omitempty"`
	// What warms and cools with its air: racks, floor, coils. Nothing if it is left out.
	Structure Structure `yaml:"structure"`
	// The space that its air handlers blow into. The room if it is left out.
	Floor *Plenum `yaml:"floor"`
	// The space that they draw from. The room if it is left out.
	Ceiling *Plenum `yaml:"ceiling"`
	// The most Pa that they hold between such a space and the room: of a floor above it, of a ceiling below it.
	Push float64 `yaml:"push"`
	// C below which water forms on what is cold. Loops keep 2 K above that of the rooms that they serve. 10 if it is left out.
	DewPoint *float64 `yaml:"dewPoint"`
	// By name, the spaces between rows.
	Aisles map[string]Aisle `yaml:"aisles,omitempty"`
	// By name.
	AirHandlers map[string]AirHandler `yaml:"airHandlers,omitempty"`
}

// Structure is what warms and cools with the air of a room.
type Structure struct {
	// J/K.
	Stores float64 `yaml:"stores"`
	// W/K from the air.
	Passes float64 `yaml:"passes"`
}

// Plenum is a closed space that air passes on its way.
type Plenum struct {
	// m3.
	Volume float64 `yaml:"volume"`
	// m3/s to the room at 1 Pa.
	Leak float64 `yaml:"leak"`
}

// Aisle is the space between two rows.
type Aisle struct {
	// The kind of what closes it off. No gaps, tiles or grilles if it is left out.
	Kind string `yaml:"kind"`
	// `cold` if devices breathe from it, `hot` if they blow into it.
	Side string `yaml:"side"`
	// It is closed off from the room.
	Contained bool `yaml:"contained"`
	// m3.
	Volume float64 `yaml:"volume"`
}

// AirHandler is one of a kind in its room.
type AirHandler struct {
	// Its kind.
	Kind string `yaml:"kind"`
	// C that it gives its air, if it can.
	Set float64 `yaml:"set"`
	// Of its fan, 0 to 1. 1 if it is left out.
	Speed *float64 `yaml:"speed"`
	// The feed of its fan. The mains if it is left out.
	Feed string `yaml:"feed"`
	// The loop whose coolant comes to its coil.
	Loop string `yaml:"loop"`
	// The water that comes to its coil, if it hangs on no loop.
	Water *Water `yaml:"water"`
}

// Water is what a facility gives, whatever is drawn.
type Water struct {
	// C.
	Temperature float64 `yaml:"temperature" json:"temperature"`
	// l/min.
	Flow float64 `yaml:"flow" json:"flow"`
}

// Rack is one in a room.
type Rack struct {
	// Its kind. All numbers of a kind are filled in if it is left out.
	Kind string `yaml:"kind"`
	// The room that it stands in.
	Room string `yaml:"room"`
	// The aisle that its devices breathe from. The open room if it is left out.
	Cold string `yaml:"cold"`
	// The aisle that they blow into. The open room if it is left out.
	Hot string `yaml:"hot"`
	// It has a cooled door, of this kind. None if it is left out.
	Door string `yaml:"door"`
	// The loop that feeds the door.
	DoorLoop string `yaml:"doorLoop"`
	// The water that comes to the door, if it hangs on no loop.
	DoorWater *Water `yaml:"doorWater"`
	// The feed of the fans of the door. The mains if it is left out.
	DoorFeed string `yaml:"doorFeed"`
	// By name, what stands in it. The device n1 of the rack r1 is r1/n1.
	Devices map[string]Device `yaml:"devices,omitempty"`
}

// Device is one of a kind in its place.
type Device struct {
	// Its kind.
	Kind string `yaml:"kind"`
	// The room that a device without a rack stands in. If it is left out it has air of its own, of the temperature `air`.
	Room string `yaml:"room"`
	// C, for a device in no room. 22 if it is left out.
	Air *float64 `yaml:"air"`
	// The feeds that it hangs on, by cord.
	Feeds []string `yaml:"feeds,omitempty"`
	// The loops that it hangs on, by circuit.
	Loops []string `yaml:"loops,omitempty"`
	// Of each part, 0 to 1. 1 if it is left out.
	Load *float64 `yaml:"load"`
	// By name of a part, where that differs. W for a part with an `idle` of 0 and a `busy` of 1.
	Loads map[string]float64 `yaml:"loads,omitempty"`
	// Of its fans, 0 to 1. Left out, those with a curve follow it, and the others turn fully.
	Speed *float64 `yaml:"speed"`
	// The lowest rack unit that it takes, from 1 at the bottom. Each next one of a range stands on the one before. Only a probe
	// behind the rack asks for it.
	RU int `yaml:"ru"`
	// It stands in its rack, but breathes from the open room and blows into it, as what faces the other way than the rest.
	Aside bool `yaml:"aside,omitempty" json:",omitempty"`
}

// Probe reads a temperature, a pressure or a flow: at a rack, or else in a room, in an aisle, at an air handler, in a loop or
// at a device. It names one of them.
type Probe struct {
	// The rack that it hangs at.
	Rack string `yaml:"rack"`
	// The rack unit at whose middle it hangs, from 1 at the bottom, at a rack, or else in a room or an aisle. It reads the layer
	// of air there, and behind a rack what the device there blows out. If it is left out it reads the mean of the place.
	RU int `yaml:"ru"`
	// m from there: to the right as one looks at the front of the rack, away from the rack, and up. Up is what may bring it to
	// another device. The others change nothing, as there is one temperature in front of a rack and one for an aisle.
	Offset [3]float64 `yaml:"offset"`
	// The open room that it is in.
	Room string `yaml:"room"`
	// The aisle, as `hall/c1`.
	Aisle string `yaml:"aisle"`
	// The air handler, as `hall/crah1`.
	AirHandler string `yaml:"airHandler"`
	// The loop.
	Loop string `yaml:"loop"`
	// A device, by its name.
	Device string `yaml:"device"`
	// Of a rack: `front`, `rear`, or `door` for behind its cooled door. Of a room: `floor` or `ceiling` for a plenum, or
	// nothing. Of a device: `inlet` or `outlet`. Of an air handler or a loop: `supply` or `return`, and of a loop `cooled` for
	// what leaves its chillers or its exchanger. Only a temperature and the plenum of a pressure have a side.
	Side string `yaml:"side"`
	// `temperature` in C, `pressure` in Pa against the open room, as the status has `pressure` and `drop`, or `flow` in m3/s.
	// Temperature if it is left out.
	Reads string `yaml:"reads"`
	// The feed without which it reads nothing, as that of the PDU that it is plugged into. It draws nothing itself. The mains
	// if it is left out.
	Feed string `yaml:"feed"`
	// s by which it trails what is around it: after that time it has gone 63 % of the way. None if it is left out.
	Lag float64 `yaml:"lag"`
	// How much it reads too much, or too little below 0, in the unit of what it reads.
	Error float64 `yaml:"error"`
}

// Loop is one of a kind.
type Loop struct {
	// Its kind.
	Kind string `yaml:"kind"`
	// The water of the facility that comes to its exchanger, if neither another loop nor chillers cool it.
	Water Water `yaml:"water"`
	// The loop that cools it: that one's coolant comes to its exchanger in place of the water.
	Loop string `yaml:"loop"`
	// C that it gives its coolant, if it can.
	Set float64 `yaml:"set"`
	// What the pumps hold: `speed` as a part of the full one, `pressure` in kPa or `flow` in l/min. The speed if it is left
	// out.
	Hold string `yaml:"hold"`
	// How much of that. The full speed if it is left out.
	Held *float64 `yaml:"held"`
	// How many pumps are to run. The others wait, and take over from one that stands or has no power. All if it is left out.
	Running *int `yaml:"running"`
	// The feed of each pump. The mains if it is left out.
	Feeds []string `yaml:"feeds,omitempty"`
	// The devices that its pumps stand in, as `rack/name`. An outlet that one of them is plugged into serves its pumps too.
	From []string `yaml:"from,omitempty" json:",omitempty"`
	// The feed of each chiller. The mains if it is left out.
	ChillerFeeds []string `yaml:"chillerFeeds,omitempty"`
}

// UPSKind is a UPS, or a shelf of batteries, that gives power for a while without its feed.
type UPSKind struct {
	Origin `yaml:",inline"`
	// W that it can give.
	Rated float64 `yaml:"rated"`
	// Three or more pairs of a load, as a part of that, and the efficiency there, 0 to 1, while its feed has power. No loss if
	// it is left out.
	Efficiency [][2]float64 `yaml:"efficiency,omitempty"`
	// Pairs of a load and the seconds that a full battery lasts at it. Two or more are fitted. One is enough with `exponent`.
	Runtimes [][2]float64 `yaml:"runtimes,omitempty"`
	// By which power of the load a battery with one runtime lasts shorter, 1 to 2. 1.24 if it is left out.
	Exponent *float64 `yaml:"exponent"`
	// s that it gives nothing when it goes to its battery, and when it goes back. 0 if it is left out, as of one that always
	// turns the power twice.
	Transfer float64 `yaml:"transfer"`
	// How its battery is filled.
	Charge Charge `yaml:"charge"`
	// Pairs of a load and seconds, as of a supply, while its feed has power. What goes off so is dark until `ups/reset`.
	Limits [][2]float64 `yaml:"limits,omitempty"`
	// The same while it is on its battery.
	BatteryLimits [][2]float64 `yaml:"batteryLimits,omitempty"`
}

// Charge says how a battery is filled.
type Charge struct {
	// W that it draws for that at first, on top of its load.
	Watts float64 `yaml:"watts"`
	// s that an empty battery would take at those watts. 1533 if it is left out.
	Seconds *float64 `yaml:"seconds"`
	// The part that is still missing when it begins to draw less and less, above 0 and up to 1. 0.217 if it is left out.
	Knee *float64 `yaml:"knee"`
}

// CappingKind says how a program holds a limit. The first three are parts of that limit, each below the one before.
type CappingKind struct {
	Origin `yaml:",inline"`
	// It caps the devices once the mean draw is above this. 0.97 if it is left out.
	Cut *float64 `yaml:"cut"`
	// The draw that it caps them to. 0.95 if it is left out.
	Target *float64 `yaml:"target"`
	// It lets them go in steps while the mean draw is below this. 0.9 if it is left out.
	Release *float64 `yaml:"release"`
	// s that the mean is taken over. 7 if it is left out.
	Window *float64 `yaml:"window"`
	// s from a decision until the devices draw less: report, command and what a device takes to settle. It has to be said, as
	// all hangs on it.
	Delay *float64 `yaml:"delay"`
	// s below `release` before a step up. 30 if it is left out.
	Hold *float64 `yaml:"hold"`
	// That step, as a part of the limit, less than `cut` less `release`. 0.05 if it is left out.
	Raise *float64 `yaml:"raise"`
}

// Capping is one program that holds a group under a limit.
type Capping struct {
	Origin `yaml:",inline"`
	// Its kind.
	Kind string `yaml:"kind"`
	// The feed whose draw it holds, with all that hangs on it. If it is left out it holds what the devices of the group draw.
	Feed string `yaml:"feed"`
	// W. The rating of the breaker of that feed if it is left out.
	Limit float64 `yaml:"limit"`
	// The devices that it caps: racks for all in them, as `r{1..4}`, or devices, as `r1/n{1..8}`. All that hang on the feed if
	// it is left out.
	Of []string `yaml:"of,omitempty"`
	// W below which no device of it is capped, at the cords that the limit is of. If it is left out, what one draws with its
	// parts as low as they go, or 0 for one that is outside.
	Floor *float64 `yaml:"floor"`
	// W that a device draws at most, for those that are outside. It has to be said if there is one. Of the others it is what
	// they draw with all of their load.
	Most *float64 `yaml:"most"`
}

// Pod is a part of a plant that can be worked out by itself. With an aisle it is the racks that share its air, mostly two rows
// that face each other. With a room it is all that stands there. With neither it is racks on the open floor: one alone, or whole
// rows.
type Pod struct {
	// The cold aisle, as `hall/c1`. All racks that breathe from it are in the pod. Floor, air handlers and room are not its
	// own.
	Aisle string `yaml:"aisle"`
	// The room, if it shares that with nobody. Its air handlers are the pod's too.
	Room string `yaml:"room"`
	// Its racks, as `r{1..8}`, with all in them, and devices that stand in the room, or in none, without a rack. Racks on the
	// open floor are at no aisle that is contained, and all of them are in one room.
	Of []string `yaml:"of,omitempty"`
}

// Job is a load that goes up and down on many devices at once. While it runs, it takes the place of their own load.
type Job struct {
	Origin `yaml:",inline"`
	// The devices that it runs on, as `r1/n{1..8}`, or parts of them, as `r1/n1/gpu{1..4}`. A device has one job at most.
	Of []string `yaml:"of,omitempty"`
	// The load while it is high, as that of a device. Of a device that is outside: a part of its draw, in proportion to `low`.
	High float64 `yaml:"high"`
	// The load while it is low.
	Low float64 `yaml:"low"`
	// s from one high to the next. If that is no longer than `step`, all goes by the mean, and breakers by the mean square.
	Period float64 `yaml:"period"`
	// The part of the period that is high, 0.01 to 0.99. 0.5 if it is left out.
	Share *float64 `yaml:"share"`
}
