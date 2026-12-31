// SPDX-License-Identifier: Apache-2.0

package plant

import (
	"strings"
	"testing"

	"github.com/sineferro/libhootl/testing/reference"
)

// The page of the plant file is made of the comments in spec.go.
func TestReference(t *testing.T) {
	var page strings.Builder
	page.WriteString(`# The plant file

What a plant is, in YAML, for ` + "`updraft check`, `updraft rest` and `updraft run`" + `.
It begins with ` + "`apiVersion: updraft/v1`" + ` and
` + "`kind: Plant`" + `. [examples/hall.yaml](../../examples/hall.yaml) has one of nearly everything that has to
do with heat, [examples/power.yaml](../../examples/power.yaml) what caps, bridges and swings,
[examples/chain.yaml](../../examples/chain.yaml) chillers, loops that cool loops, and probes,
[examples/generator.yaml](../../examples/generator.yaml) a generator and a transfer switch,
[examples/pdus.yaml](../../examples/pdus.yaml) PDUs, and [the guide](../guide.md)
says how to begin. A program can build the same as a ` + "`plant.Plant`" + `.

Kinds hold numbers, and places name a kind. A name may hold one range: ` + "`r{1..20}`" + ` stands for r1 to r20, all alike.
In what such an entry says, ` + "`{}`" + ` is the number of the one in question: ` + "`r{1..20}`" + ` may hang on
the feed ` + "`whip-{}`" + `. For a device in a rack it is the number of the rack. A name holds no blank and no slash.

A number that is left out is 0, or refused, or filled in. ` + "`updraft check`" + ` lists what was filled in:
all of it is invented.
`)
	section := func(title, about, rows string) {
		if about != "" {
			about += "\n\n"
		}
		page.WriteString("\n## " + title + "\n\n" + about + "| Key | Value | |\n|---|---|---|\n" + rows)
	}
	origin := "It also has the keys of [where numbers come from](#where-numbers-come-from)."
	section("The file", "", reference.Members[Plant](t, "yaml"))
	section("Where numbers come from", "Every kind has these, and so have feeds, rooms, programs that cap, and jobs.",
		reference.Members[Origin](t, "yaml"))
	section("A kind of breaker", origin, reference.Members[BreakerKind](t, "yaml"))
	section("A kind of device", origin, reference.Members[DeviceKind](t, "yaml"))
	section("A part of a device", "", reference.Members[Part](t, "yaml"))
	section("A fan of a device", "", reference.Members[Fan](t, "yaml"))
	section("A supply of a device", "", reference.Members[Supply](t, "yaml"))
	section("A kind of rack", origin, reference.Members[RackKind](t, "yaml"))
	section("A kind of door", origin, reference.Members[DoorKind](t, "yaml"))
	section("A kind of aisle", origin, reference.Members[AisleKind](t, "yaml"))
	section("A kind of air handler", origin, reference.Members[AirHandlerKind](t, "yaml"))
	section("A kind of loop", origin, reference.Members[LoopKind](t, "yaml"))
	section("A kind of UPS", origin, reference.Members[UPSKind](t, "yaml"))
	section("A kind of program that caps", origin, reference.Members[CappingKind](t, "yaml"))
	section("A feed", origin, reference.Members[Feed](t, "yaml"))
	section("A kind of PDU", origin, reference.Members[PDUKind](t, "yaml"))
	section("A PDU", "", reference.Members[PDU](t, "yaml"))
	section("A room", origin, reference.Members[Room](t, "yaml"))
	section("An aisle", "", reference.Members[Aisle](t, "yaml"))
	section("An air handler", "", reference.Members[AirHandler](t, "yaml"))
	section("A rack", "", reference.Members[Rack](t, "yaml"))
	section("A device", "", reference.Members[Device](t, "yaml"))
	section("A loop", "", reference.Members[Loop](t, "yaml"))
	section("Chillers", "", reference.Members[Chillers](t, "yaml"))
	section("A probe", "It reads one temperature, and changes nothing.", reference.Members[Probe](t, "yaml"))
	section("A program that caps", origin+"\n\nIt watches one feed or a group of devices, and says to each device "+
		"how much it may draw. "+
		"All give the same\npart of what they have to give.", reference.Members[Capping](t, "yaml"))
	section("A job", origin, reference.Members[Job](t, "yaml"))
	reference.Matches(t, "plant-file.md", page.String())
}
