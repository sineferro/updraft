// SPDX-License-Identifier: Apache-2.0

package fromroost

import (
	"github.com/sineferro/roost/format/layoutfile"
	"github.com/sineferro/roost/format/plantfile"

	"github.com/sineferro/updraft/plant"
)

type (
	plantfileBreaker = plantfile.Breaker
	plantfilePDU     = plantfile.PDU
	plantfileCapping = plantfile.Capping
	plantfileJob     = plantfile.Job
	plantfileProbe   = plantfile.Probe
)

func pduKind(v plantfile.PDUKind) plant.PDUKind {
	to := plant.PDUKind{Origin: origin(v.From), Breaker: v.Breaker, Rating: v.Rating, Volts: v.Volts, Outlets: v.Outlets}
	for _, bank := range v.Banks {
		to.Banks = append(to.Banks, plant.Bank(bank))
	}
	return to
}

func exchanger(e layoutfile.Exchanger, flow float64) plant.Exchanger {
	return plant.Exchanger{UA: e.UA, Watts: e.Watts, Difference: e.Difference, Flow: flow, Water: e.Water,
		Exponent: new(e.Exponent), WaterExponent: new(e.WaterExponent), WaterPart: new(e.WaterPart)}
}

func airHandlerKind(v plantfile.AirHandlerKind) plant.AirHandlerKind {
	to := plant.AirHandlerKind{Origin: origin(v.From), Flow: airflow(v.Flow), Standing: airflow(v.Standing), Fan: v.Fan,
		Coil: exchanger(v.Coil, airflow(v.Coil.Flow)), Passes: v.Passes, Ramp: new(v.Ramp)}
	if v.Stores != 0 { // else plant.New works it out, by the equations of the coil
		to.Stores = new(v.Stores)
	}
	return to
}

func drop(d *layoutfile.Drop) *plant.Drop {
	if d == nil {
		return nil
	}
	return new(plant.Drop(*d))
}

func loopKind(v plantfile.LoopKind) plant.LoopKind {
	to := plant.LoopKind{Origin: origin(v.From), Coolant: v.Coolant, Volume: v.Volume, Exponent: new(v.Exponent),
		Pumps: v.Pumps, InSeries: v.InSeries, Pump: plant.Pump(v.Pump), Unit: drop(v.Unit), Common: drop(v.Common),
		Passes: v.Passes}
	if v.Exchanger != nil {
		to.Exchanger = exchanger(*v.Exchanger, v.Exchanger.Flow)
	}
	if c := v.Chillers; c != nil {
		to.Chillers = &plant.Chillers{Number: c.Number, Watts: c.Watts, COP: c.COP, Restart: new(c.Restart), Ramp: new(c.Ramp)}
	}
	return to
}

func upsKind(v plantfile.UPSKind) plant.UPSKind {
	to := plant.UPSKind{Origin: origin(v.From), Rated: v.Rated, Efficiency: v.Efficiency, Runtimes: v.Runtimes,
		Transfer: v.Transfer, Limits: v.Limits, BatteryLimits: v.BatteryLimits,
		Charge: plant.Charge{Watts: v.Charge.Watts, Seconds: new(v.Charge.Seconds), Knee: new(v.Charge.Knee)}}
	if v.Exponent != 0 {
		to.Exponent = new(v.Exponent)
	}
	return to
}

func cappingKind(v plantfile.CappingKind) plant.CappingKind {
	return plant.CappingKind{Origin: origin(v.From), Cut: new(v.Cut), Target: new(v.Target), Release: new(v.Release),
		Window: new(v.Window), Delay: new(v.Delay), Hold: new(v.Hold), Raise: new(v.Raise)}
}

func feed(v plantfile.Feed) plant.Feed {
	to := plant.Feed{Origin: origin(v.From), On: v.On, Breaker: v.Breaker, Rating: v.Rating, Line: v.Line, UPS: v.UPS}
	if v.Loss != nil {
		to.Loss = new(plant.Loss(*v.Loss))
	}
	if t := v.Transfer; t != nil {
		to.Transfer = &plant.Transfer{Other: t.Other, Waits: new(t.Waits), Gap: new(t.Gap), Returns: new(t.Returns)}
	}
	if g := v.Generator; g != nil {
		to.Generator = &plant.Generator{Starts: new(g.Starts)}
	}
	return to
}

func loopOf(v plantfile.PlantLoop) plant.Loop {
	to := plant.Loop{Kind: v.Kind, Loop: v.Loop.Loop, Set: v.Set, Hold: v.Hold, Held: new(v.Held), Running: new(v.Running),
		Feeds: v.Feeds, From: v.From, ChillerFeeds: v.ChillerFeeds}
	if v.Water != nil {
		to.Water = plant.Water(*v.Water)
	}
	return to
}
