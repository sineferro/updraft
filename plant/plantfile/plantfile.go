// SPDX-License-Identifier: Apache-2.0

// Package plantfile reads a plant, and the scenarios that happen in it, from YAML files. An error says in which file, on which
// line and at which place something is wrong. What a plant means, plant.New judges.
package plantfile

import (
	"errors"
	"fmt"
	"io"

	"github.com/sineferro/libhootl/clock/duration"
	"github.com/sineferro/libhootl/files/yamlfile"

	"github.com/sineferro/updraft/plant"
)

const (
	version   = "updraft/v1"
	mostBytes = 4 << 20
	mostActs  = 10000
	longest   = 366 * 24 * 3600 // s
)

// ErrForm means that a file is not a good one.
var ErrForm = errors.New("not a good file")

type plantFile struct {
	APIVersion  string `yaml:"apiVersion"`
	Kind        string `yaml:"kind"`
	plant.Plant `yaml:",inline"`
}

// Scenario is what happens to a plant.
type Scenario struct {
	// `updraft/v1`.
	APIVersion string `yaml:"apiVersion"`
	// `Scenario`.
	Kind string `yaml:"kind"`
	// How long it goes on, as `10m`.
	Lasts duration.Duration `yaml:"lasts"`
	// How far the lines of a series are apart. It changes nothing else. A hundredth of all if it is left out.
	Every duration.Duration `yaml:"every"`
	// C of everything at the start. If it is left out the plant begins at rest.
	StartsAt *float64 `yaml:"startsAt"`
	// What is done, by rising time.
	Acts []Timed `yaml:"acts"`
}

// Timed is an act at its time.
type Timed struct {
	// How long after the start, as `1m30s`.
	At        duration.Duration `yaml:"at"`
	plant.Act `yaml:",inline"`
}

// Read reads a plant.
func Read(r io.Reader) (plant.Plant, error) {
	var f plantFile
	err := yamlfile.Read(r, mostBytes, yamlfile.Head{Version: version, Kind: "Plant"}, ErrForm, &f)
	return f.Plant, err
}

// ReadFile reads the plant in a file.
func ReadFile(path string) (plant.Plant, error) {
	var f plantFile
	err := yamlfile.ReadFile(path, mostBytes, yamlfile.Head{Version: version, Kind: "Plant"}, ErrForm, &f)
	return f.Plant, err
}

// ReadScenario reads the scenario in a file.
func ReadScenario(path string) (Scenario, error) {
	var s Scenario
	if err := yamlfile.ReadFile(path, mostBytes, yamlfile.Head{Version: version, Kind: "Scenario"}, ErrForm, &s); err != nil {
		return s, err
	}
	if err := s.check(); err != nil {
		return s, fmt.Errorf("%s: %w: %w", path, ErrForm, err)
	}
	return s, nil
}

func (s *Scenario) check() error {
	lasts := s.Lasts.Seconds()
	if !(lasts >= 0.001 && lasts <= longest) {
		return errors.New("/lasts: from 1ms to a year")
	}
	if s.Every.Duration == 0 { // a hundred lines, or fewer that are 1e6 ns apart
		s.Every.Duration = max(s.Lasts.Duration/100, 1e6)
	}
	if every := s.Every.Seconds(); !(every >= 0.001 && lasts/every <= 1e6) {
		return errors.New("/every: 1ms or more, and at most a million lines")
	}
	if t := s.StartsAt; t != nil && !(*t >= -100 && *t <= 200) {
		return errors.New("/startsAt: from -100 to 200 C")
	}
	if len(s.Acts) > mostActs {
		return fmt.Errorf("/acts: more than %d", mostActs)
	}
	before := duration.Of(0)
	for i, a := range s.Acts {
		if a.At.Duration < before.Duration || a.At.Duration > s.Lasts.Duration {
			return fmt.Errorf("/acts/%d/at: times rise from 0 to the end", i)
		}
		before = a.At
	}
	return nil
}
