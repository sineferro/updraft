// SPDX-License-Identifier: Apache-2.0

package edgetest_test

import (
	"fmt"
	"runtime"
	"slices"
	"testing"

	"github.com/sineferro/updraft/edgeapi/edgetest"
	"github.com/sineferro/updraft/edgeapi/fake"
)

// recorder takes what a part of the suite finds, in place of failing the test.
type recorder struct {
	testing.TB
	found []string
}

func (r *recorder) Error(a ...any)            { r.found = append(r.found, fmt.Sprint(a...)) }
func (r *recorder) Errorf(f string, a ...any) { r.found = append(r.found, fmt.Sprintf(f, a...)) }
func (r *recorder) Fatal(a ...any)            { r.Error(a...); runtime.Goexit() }
func (r *recorder) Fatalf(f string, a ...any) { r.Errorf(f, a...); runtime.Goexit() }

func failed(t *testing.T, faults ...fake.Fault) (parts []string) {
	for name, part := range edgetest.Parts() {
		r := &recorder{TB: t}
		done := make(chan struct{})
		go func() {
			defer close(done)
			part(r, func(t testing.TB) edgetest.Server {
				f := fake.New(true, faults...)
				t.Cleanup(f.Close)
				return f
			})
		}()
		<-done
		if len(r.found) > 0 {
			parts = append(parts, name)
		}
	}
	slices.Sort(parts)
	return parts
}

// Each fault that a server may have is found, by the part that is about it.
func TestTheSuiteFindsEachFault(t *testing.T) {
	if parts := failed(t); len(parts) != 0 {
		t.Fatalf("a fake without a fault fails %q", parts)
	}
	for fault, part := range map[fake.Fault]string{
		fake.LosesAnswers:   "numbering",
		fake.DoesTwice:      "once",
		fake.TakesLate:      "numbering",
		fake.TakesSecond:    "second",
		fake.KeepsSilent:    "silence",
		fake.TakesAnyLayers: "refusals",
	} {
		if parts := failed(t, fault); !slices.Contains(parts, part) {
			t.Errorf("%s: failed %q, not %s", fault, parts, part)
		}
	}
}
