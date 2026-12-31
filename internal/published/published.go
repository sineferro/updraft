// SPDX-License-Identifier: Apache-2.0

// Package published compares what the model computes with what others published. A test keeps all such numbers in a table, also
// those that the model misses, so that nobody can take the model for better than it is.
package published

import (
	"math"
	"testing"
)

// Kind says what a comparison can show.
type Kind string

const (
	Fit     Kind = "fit"     // a number of the model was chosen to meet it, so it is no evidence but for the form
	Test    Kind = "test"    // nothing was chosen to meet it
	Program Kind = "program" // it was computed by another program for the same equations, so it checks the code alone
)

// Check is one published number and what the model has for it. +Inf stands for never.
type Check struct {
	What, Source        string
	Kind                Kind
	Published, Computed float64
	Within              float64 // the error that we allow
	Least               bool    // Published is only the least that it can be, as when a test ended before
	Misses              bool    // the model is known to be further off
}

// Compare fails for a check that is further off than allowed, and for one that is said to miss and does not.
func Compare(t *testing.T, checks []Check) {
	t.Helper()
	for _, c := range checks {
		off := c.Computed - c.Published
		meets := math.Abs(off) <= c.Within || c.Computed == c.Published || c.Least && off >= 0
		word, line, least := "MISSES", t.Logf, ' '
		if c.Least {
			least = '>'
		}
		if meets {
			word = "meets"
		}
		if meets == c.Misses {
			line = t.Errorf // and the table says otherwise
		}
		line("%-7s %-7s published %c%9.4g, computed %9.4g, allowed %7.3g | %s | %s", word, c.Kind, least, c.Published, c.Computed,
			c.Within,
			c.What, c.Source)
	}
}
