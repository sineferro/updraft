// SPDX-License-Identifier: Apache-2.0

package plant

import (
	"errors"
	"fmt"

	"github.com/sineferro/updraft/backup"
	"github.com/sineferro/updraft/internal/num"
	"github.com/sineferro/updraft/overload"
)

func (c *compiler) upsKind(name string) (*backup.UPS, error) {
	at := "/kinds/ups/" + name
	kind, ok := c.plant.Kinds.UPS[name]
	if !ok {
		return nil, fmt.Errorf("%s: there is no such kind", at)
	}
	spec := backup.Spec{Rated: kind.Rated, Transfer: kind.Transfer, Charger: backup.Charger{Watts: kind.Charge.Watts,
		Seconds: c.or(at+"/charge/seconds", kind.Charge.Seconds, 1533), Knee: c.or(at+"/charge/knee", kind.Charge.Knee, 0.217)}}
	switch {
	case !(kind.Transfer >= 0 && kind.Transfer <= 60):
		return nil, fmt.Errorf("%s/transfer: from 0 to 60 seconds", at)
	case !(kind.Charge.Watts > 0):
		return nil, fmt.Errorf("%s/charge/watts: above 0", at)
	}
	var err error
	if spec.Battery, err = c.battery(kind, at); err != nil {
		return nil, fmt.Errorf("%s/runtimes: %w", at, err)
	}
	if kind.Efficiency != nil {
		if spec.Loss, err = fitted(kind.Efficiency); err != nil {
			return nil, fmt.Errorf("%s/efficiency: %w", at, err)
		}
	}
	if spec.Online, err = limitOf(overload.Spec{}, kind.Limits); err != nil {
		return nil, fmt.Errorf("%s/limits: %w", at, err)
	}
	if spec.OnBattery, err = limitOf(overload.Spec{}, kind.BatteryLimits); err != nil {
		return nil, fmt.Errorf("%s/batteryLimits: %w", at, err)
	}
	model, err := backup.New(spec)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", at, err)
	}
	return model, nil
}

func (c *compiler) battery(kind UPSKind, at string) (backup.Battery, error) {
	points := make([]backup.Point, len(kind.Runtimes))
	for i, p := range kind.Runtimes {
		points[i] = backup.Point{Load: p[0], Seconds: p[1]}
		// A battery that is empty in no time would cut the steps to nothing.
		if !(p[1] >= 1) {
			return backup.Battery{}, errors.New("a battery lasts for a second or more")
		}
	}
	if len(points) != 1 {
		if kind.Exponent != nil {
			return backup.Battery{}, errors.New("exponent is for a battery with one runtime")
		}
		return backup.Fit(points)
	}
	b := backup.Battery{Exponent: c.or(at+"/exponent", kind.Exponent, 1.24)}
	if !(points[0].Load > 0) {
		return b, errors.New("a load is above 0")
	}
	b.Full = float64(points[0].Seconds * num.Pow(points[0].Load, b.Exponent))
	return b, nil
}

// limitOf makes a limit of pairs of a load and seconds.
func limitOf(spec overload.Spec, pairs [][2]float64) (*overload.Limit, error) {
	for _, p := range pairs {
		if !(p[1] >= 0.01 && p[1] <= 86400) {
			return nil, errors.New("a mean is taken over 0.01 s to a day")
		}
		spec.Rules = append(spec.Rules, overload.Rule{Load: p[0], Seconds: p[1]})
	}
	if spec.Times != 0 && !(spec.After >= 0.1) {
		return nil, errors.New("retryAfter: 0.1 s or more")
	}
	return overload.New(spec)
}
