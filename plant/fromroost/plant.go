// SPDX-License-Identifier: Apache-2.0

package fromroost

import (
	"github.com/sineferro/roost/format/layoutfile"

	"github.com/sineferro/updraft/plant"
)

type plantfileFilled = layoutfile.Filled

func kept[V, W any](from map[string]V, as func(V) W) map[string]W {
	if len(from) == 0 {
		return nil
	}
	to := make(map[string]W, len(from))
	for name, v := range from {
		to[name] = as(v)
	}
	return to
}

func origin(from string) plant.Origin { return plant.Origin{From: plant.From(from)} }

// plant puts in all of the plant's file that has the same shape there and here.
func (b *builder) plant() error {
	from := b.from
	k := from.Kinds
	b.out.Kinds = plant.Kinds{
		Breakers: kept(k.Breakers, func(v plantfileBreaker) plant.BreakerKind {
			return plant.BreakerKind{Origin: origin(v.From), Points: v.Points, TestedFrom: new(v.TestedFrom), RunsOn: v.RunsOn}
		}),
		PDUs:        kept(k.PDUs, pduKind),
		AirHandlers: kept(k.AirHandlers, airHandlerKind),
		Loops:       kept(k.Loops, loopKind),
		UPS:         kept(k.UPS, upsKind),
		Capping:     kept(k.Capping, cappingKind),
	}
	b.out.Feeds = kept(from.Feeds, feed)
	b.out.PDUs = kept(from.PDUs, func(v plantfilePDU) plant.PDU { return plant.PDU{Kind: v.Kind, On: v.On, Line: v.Line} })
	b.out.Loops = kept(from.Loops, loopOf)
	b.out.Capping = kept(from.Capping, func(v plantfileCapping) plant.Capping {
		return plant.Capping{Origin: origin(v.From), Kind: v.Kind, Feed: v.Feed, Limit: v.Limit, Of: v.Of, Floor: v.Floor,
			Most: v.Most}
	})
	b.out.Jobs = kept(from.Jobs, func(v plantfileJob) plant.Job {
		return plant.Job{Origin: origin(v.From), Of: v.Of, High: v.High, Low: v.Low, Period: v.Period, Share: new(v.Share)}
	})
	b.out.Probes = kept(from.Probes, func(v plantfileProbe) plant.Probe {
		var offset [3]float64
		for i, mm := range v.Offset {
			offset[i] = mm / millimetre
		}
		return plant.Probe{Rack: v.Rack, RU: v.Unit, Offset: offset, Room: v.Hall, Aisle: v.Aisle, AirHandler: v.AirHandler,
			Loop: v.Loop, Device: v.Device, Side: v.Side, Reads: v.Reads, Feed: v.Feed, Lag: v.Lag, Error: v.Error}
	})
	return nil
}
