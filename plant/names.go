// SPDX-License-Identifier: Apache-2.0

package plant

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// most is how many of anything a plant may have, so that a slip in a range fills no memory.
const most = 1 << 16

// entry is one of a map, whose name has no range any more.
type entry[V any] struct {
	name    string
	written string // the name with its range
	number  string // what {} stands for, "" without a range
	nth     int    // of its range, from 0
	spec    V
}

// each lists the entries of a map with their ranges taken apart, in the order that people would list them.
func each[V any](at string, entries map[string]V) ([]entry[V], error) {
	return eachWithout("/{} ", at, entries)
}

// eachWithout is each for names that may hold none of banned beside the braces of a range.
func eachWithout[V any](banned, at string, entries map[string]V) ([]entry[V], error) {
	var all []entry[V]
	seen := map[string]bool{}
	for _, name := range sorted(entries) {
		names, numbers, err := expand(name)
		if err != nil {
			return nil, fmt.Errorf("%s/%s: %w", at, name, err)
		}
		for i, n := range names {
			if n == "" || strings.ContainsAny(n, banned) {
				return nil, fmt.Errorf("%s/%s: a name has no blank, slash or brace but those of one range, as r{1..20}", at, name)
			}
			if seen[n] {
				return nil, fmt.Errorf("%s/%s: %s is there twice", at, name, n)
			}
			seen[n] = true
			all = append(all, entry[V]{n, name, numbers[i], i, entries[name]})
		}
		if len(all) > most {
			return nil, fmt.Errorf("%s: more than %d", at, most)
		}
	}
	slices.SortFunc(all, func(a, b entry[V]) int { return Natural(a.name, b.name) })
	return all, nil
}

func sorted[V any](entries map[string]V) []string {
	names := make([]string, 0, len(entries))
	for name := range entries {
		names = append(names, name)
	}
	slices.SortFunc(names, Natural)
	return names
}

// expand returns the names that a name with one range stands for, and the number in each.
func expand(name string) (names, numbers []string, err error) {
	before, rest, ranged := strings.Cut(name, "{")
	if !ranged {
		return []string{name}, []string{""}, nil
	}
	within, after, closed := strings.Cut(rest, "}")
	low, high, dots := strings.Cut(within, "..")
	from, e1 := strconv.Atoi(low)
	to, e2 := strconv.Atoi(high)
	if !closed || !dots || e1 != nil || e2 != nil || from < 0 || from > to || strconv.Itoa(from) != low ||
		strconv.Itoa(to) != high {
		return nil, nil, fmt.Errorf("a range is written as {1..20}")
	}
	if to-from >= most {
		return nil, nil, fmt.Errorf("a range has at most %d", most)
	}
	for n := from; n <= to; n++ {
		number := strconv.Itoa(n)
		names, numbers = append(names, before+number+after), append(numbers, number)
	}
	return names, numbers, nil
}

// Expand returns the names that a name with any number of ranges stands for, as the one that an act names.
func Expand(name string) ([]string, error) {
	done, open := []string(nil), []string{name}
	for len(open) > 0 {
		names, _, err := expand(open[0])
		if err != nil {
			return nil, err
		}
		if open = open[1:]; strings.Contains(names[0], "{") {
			open = append(names, open...)
		} else {
			done = append(done, names...)
		}
		if len(open)+len(done) > most {
			return nil, fmt.Errorf("it names more than %d", most)
		}
	}
	return done, nil
}

// numbered puts the number of an entry where a name in it has {}.
func numbered(name, number string) string { return strings.ReplaceAll(name, "{}", number) }

func allNumbered(names []string, number string) []string {
	all := make([]string, len(names))
	for i, name := range names {
		all[i] = numbered(name, number)
	}
	return all
}

// Natural orders names as people do: n2 before n10.
func Natural(a, b string) int {
	digits := func(s string) int {
		n := 0
		for n < len(s) && s[n] >= '0' && s[n] <= '9' {
			n++
		}
		return n
	}
	x, y := a, b
	for x != "" && y != "" {
		if i, j := digits(x), digits(y); i > 0 && j > 0 {
			p, q := strings.TrimLeft(x[:i], "0"), strings.TrimLeft(y[:j], "0")
			if len(p) != len(q) {
				return len(p) - len(q)
			}
			if c := strings.Compare(p, q); c != 0 {
				return c
			}
			x, y = x[i:], y[j:]
			continue
		}
		if x[0] != y[0] {
			return int(x[0]) - int(y[0])
		}
		x, y = x[1:], y[1:]
	}
	if len(x) != len(y) {
		return len(x) - len(y)
	}
	return strings.Compare(a, b)
}

// spoken puts the names of things in place of the numbers that the packages below know them by, as in "rack 3".
func spoken(err error, names map[string][]string) error {
	return errors.New(byNumber.ReplaceAllStringFunc(err.Error(), func(text string) string {
		what, number, _ := strings.Cut(text, " ")
		if i, err := strconv.Atoi(number); err == nil && i < len(names[what]) {
			return what + " " + names[what][i]
		}
		return text
	}))
}

var byNumber = regexp.MustCompile(`\b(feed|part|mover|supply|circuit|unit|aisle|rack|machine|branch|manifold) [0-9]+\b`)

func namesOf[V any](all []entry[V]) []string {
	names := make([]string, len(all))
	for i, o := range all {
		names[i] = o.name
	}
	return names
}

// index finds a thing by its name.
type index map[string]int

func indexOf[V any](all []entry[V]) index {
	by := make(index, len(all))
	for i, o := range all {
		by[o.name] = i
	}
	return by
}

// find returns the number of a name, and an error that says what there is no such thing of.
func (by index) find(what, name string) (int, error) {
	i, ok := by[name]
	if !ok {
		if name == "" {
			return 0, fmt.Errorf("the name of %s is missing", what)
		}
		return 0, fmt.Errorf("there is no %s %q", what, name)
	}
	return i, nil
}

// findOr is find, but the name may be left out.
func (by index) findOr(what, name string, without int) (int, error) {
	if name == "" {
		return without, nil
	}
	return by.find(what, name)
}
