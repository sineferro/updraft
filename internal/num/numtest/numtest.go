// SPDX-License-Identifier: Apache-2.0

// Package numtest compares runs of the model bit by bit. A test adds each result, and compares the hash with one that it has as a
// constant, so the test holds for every processor that it is run on.
package numtest

import (
	"encoding/binary"
	"fmt"
	"hash/fnv"
	"math"
)

// Bits is a hash of the bits of numbers, in their order. The zero value has none.
type Bits struct{ bytes []byte }

// Add takes in more numbers. It panics on NaN, which has many bit patterns, and which no result of the model may be.
func (b *Bits) Add(numbers ...float64) {
	for _, x := range numbers {
		if math.IsNaN(x) {
			panic("numtest: a result is not a number")
		}
		b.bytes = binary.LittleEndian.AppendUint64(b.bytes, math.Float64bits(x))
	}
}

func (b *Bits) String() string {
	h := fnv.New64a()
	_, _ = h.Write(b.bytes)
	return fmt.Sprintf("%016x", h.Sum64())
}
