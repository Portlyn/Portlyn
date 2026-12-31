package traffic

import (
	"encoding/binary"
	"math"
	"math/bits"
)

const (
	sketchBits  = 10
	sketchSize  = 1 << sketchBits
	sparseEntry = 3
)

// Sketch estimates how many different visitors there were (HyperLogLog). It is
// about 3 percent off and cannot say who they were.
type Sketch [sketchSize]uint8

func (s *Sketch) Add(hash uint64) (changed bool) {
	place := hash >> (64 - sketchBits)
	rank := uint8(bits.LeadingZeros64(hash<<sketchBits|1<<(sketchBits-1)) + 1)
	if s[place] >= rank {
		return false
	}
	s[place] = rank
	return true
}

func (s *Sketch) Merge(other *Sketch) {
	for i, rank := range other {
		s[i] = max(s[i], rank)
	}
}

func (s *Sketch) Count() int64 {
	sum, empty := 0.0, 0
	for _, rank := range s {
		sum += math.Ldexp(1, -int(rank))
		if rank == 0 {
			empty++
		}
	}
	const size = float64(sketchSize)
	estimate := 0.7213 / (1 + 1.079/size) * size * size / sum
	if estimate <= 2.5*size && empty > 0 {
		estimate = size * math.Log(size/float64(empty))
	}
	return int64(math.Round(estimate))
}

// Bytes lists only what is set as long as that is shorter.
func (s *Sketch) Bytes() []byte {
	out := make([]byte, 0, 64)
	for i, rank := range s {
		if rank > 0 {
			out = append(binary.BigEndian.AppendUint16(out, uint16(i)), rank)
		}
		if len(out) >= sketchSize-sparseEntry {
			return append([]byte(nil), s[:]...)
		}
	}
	return out
}

// ParseSketch reads what Bytes wrote. Anything else counts as empty.
func ParseSketch(raw []byte) *Sketch {
	out := &Sketch{}
	if len(raw) == sketchSize {
		copy(out[:], raw)
		return out
	}
	for ; len(raw) >= sparseEntry; raw = raw[sparseEntry:] {
		if place := binary.BigEndian.Uint16(raw); place < sketchSize {
			out[place] = raw[2]
		}
	}
	return out
}
