package geoip

import (
	"cmp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/oschwald/maxminddb-golang/v2"
)

const operatorIndexLifetime = 10 * time.Minute

type Operator struct {
	ASN  uint32 `json:"asn"`
	Name string `json:"name"`
}

type indexedOperator struct {
	Operator
	folded   string
	networks int
}

// operatorIndex lists every operator of a file. It is only needed while
// somebody fills in a form, so it is dropped after a while.
type operatorIndex struct {
	mu    sync.Mutex
	items []indexedOperator
	timer *time.Timer
}

func (i *operatorIndex) load(reader *maxminddb.Reader) []indexedOperator {
	i.mu.Lock()
	defer i.mu.Unlock()
	if i.timer != nil {
		i.timer.Stop()
	}
	i.timer = time.AfterFunc(operatorIndexLifetime, func() {
		i.mu.Lock()
		defer i.mu.Unlock()
		i.items = nil
	})
	if i.items != nil {
		return i.items
	}
	byNumber := map[uint32]*indexedOperator{}
	for result := range reader.Networks() {
		number, name := decodeOperator(result)
		if number == 0 {
			continue
		}
		item := byNumber[number]
		if item == nil {
			item = &indexedOperator{Operator: Operator{ASN: number, Name: name}, folded: strings.ToLower(name)}
			byNumber[number] = item
		}
		item.networks++
	}
	i.items = make([]indexedOperator, 0, len(byNumber))
	for _, item := range byNumber {
		i.items = append(i.items, *item)
	}
	slices.SortFunc(i.items, func(a, b indexedOperator) int {
		return cmp.Or(cmp.Compare(b.networks, a.networks), cmp.Compare(a.ASN, b.ASN))
	})
	return i.items
}

// ParseASN reads "AS3320" and "3320".
func ParseASN(value string) (uint32, bool) {
	value = strings.ToUpper(strings.TrimSpace(value))
	number, err := strconv.ParseUint(strings.TrimPrefix(value, "AS"), 10, 32)
	return uint32(number), err == nil && number > 0
}

// SearchOperators finds operators by number or by a part of the name. Whole
// words come first, then the start of a word, and large operators before small
// ones.
func (l *Lookup) SearchOperators(query string, limit int) []Operator {
	out := []Operator{}
	current := l.get(ASN)
	query = strings.ToLower(strings.TrimSpace(query))
	if current == nil || query == "" {
		return out
	}
	items := current.names.load(current.reader)
	number, isNumber := ParseASN(query)
	var starts, inside []Operator
	for _, item := range items {
		if isNumber && item.ASN == number {
			out = slices.Insert(out, 0, item.Operator)
			continue
		}
		name := " " + item.folded + " "
		switch {
		case strings.Contains(name, " "+query+" "):
			out = append(out, item.Operator)
		case strings.Contains(name, " "+query):
			starts = append(starts, item.Operator)
		case strings.Contains(name, query):
			inside = append(inside, item.Operator)
		}
	}
	out = slices.Concat(out, starts, inside)
	return out[:min(limit, len(out))]
}

// NameOperators returns the operators with these numbers, without a name when
// the file does not know them.
func (l *Lookup) NameOperators(numbers []uint32) []Operator {
	out := make([]Operator, 0, len(numbers))
	names := map[uint32]string{}
	if current := l.get(ASN); current != nil && len(numbers) > 0 {
		for _, item := range current.names.load(current.reader) {
			names[item.ASN] = item.Name
		}
	}
	for _, number := range numbers {
		out = append(out, Operator{ASN: number, Name: names[number]})
	}
	return out
}
