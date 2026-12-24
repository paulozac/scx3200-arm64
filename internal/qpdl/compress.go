package qpdl

import (
	"encoding/binary"
	"errors"
	"sort"
)

// Port of SpliX's Algo0x11: a byte-oriented LZ scheme whose 64 allowed
// back-reference distances are sent at the head of each band.
const (
	sampleRate  = 0x800
	ptrCount    = 0x40
	maxRaw      = 0x80
	maxCopy     = 0x202
	minCopy     = 2 // copies must be longer than this
	copyFlag    = 0x80
	tableHeader = 4 + 2*ptrCount
)

func bestDistances(data []byte) [ptrCount]int {
	occ := make([][2]int, sampleRate)
	for i := range occ {
		occ[i][1] = i
	}
	for i := sampleRate; i < len(data); i += sampleRate {
		b := data[i]
		for j := 1; j < sampleRate; j++ {
			if data[i-j] == b {
				occ[j-1][0]++
			}
		}
	}
	sort.SliceStable(occ, func(a, b int) bool { return occ[a][0] > occ[b][0] })
	var p [ptrCount]int
	hasOne := false
	for i := range p {
		p[i] = occ[i][1] + 1
		hasOne = hasOne || p[i] == 1
	}
	if !hasOne {
		p[ptrCount-1] = 1
	}
	return p
}

// compress11 encodes data. Unlike SpliX, which drops a band that does not
// shrink, it always succeeds: raw runs cost one byte in 128.
func compress11(data []byte) []byte {
	ptrs := bestDistances(data)
	out := make([]byte, 4, len(data)/4+tableHeader)
	first := 0
	for _, p := range ptrs {
		out = binary.LittleEndian.AppendUint16(out, uint16(p))
		first = max(first, p)
	}
	first = min(first, maxRaw, len(data))
	binary.LittleEndian.PutUint32(out, uint32(first))
	out = append(out, data[:first]...)

	r := first
	rawAt, raw := 0, 0
	for r < len(data) {
		limit := min(len(data)-r, maxCopy)
		if limit >= 2 {
			best, bestPtr := 0, 0
			for i, p := range ptrs {
				if p > r {
					continue
				}
				n, src := 0, r-p
				for n < limit && data[r+n] == data[src+n] {
					n++
				}
				if n > best {
					best, bestPtr = n, i
					if n == limit {
						break
					}
				}
			}
			if best > minCopy {
				r += best
				c := best - 3
				out = append(out, byte(copyFlag|c&0x7f), byte(c>>1&0xc0|bestPtr&0x3f))
				if raw > 0 {
					out[rawAt] = byte(raw - 1)
					raw = 0
				}
				continue
			}
		}
		raw++
		if raw == 1 {
			rawAt = len(out)
			out = append(out, 0)
		} else if raw == maxRaw {
			out[rawAt] = maxRaw - 1
			raw = 0
		}
		out = append(out, data[r])
		r++
	}
	if raw > 0 {
		out[rawAt] = byte(raw - 1)
	}
	return out
}

var errCorrupt = errors.New("qpdl: corrupt compressed band")

// decompress11 is the inverse of compress11; tests and the decoder use it.
func decompress11(in []byte, size int) ([]byte, error) {
	if len(in) < tableHeader {
		return nil, errCorrupt
	}
	first := int(binary.LittleEndian.Uint32(in))
	var ptrs [ptrCount]int
	for i := range ptrs {
		ptrs[i] = int(binary.LittleEndian.Uint16(in[4+2*i:]))
	}
	in = in[tableHeader:]
	if first > len(in) || first > size {
		return nil, errCorrupt
	}
	out := append(make([]byte, 0, size), in[:first]...)
	in = in[first:]
	for len(in) > 0 {
		c := int(in[0])
		if c&copyFlag == 0 {
			n := c + 1
			if len(in) < 1+n {
				return nil, errCorrupt
			}
			out = append(out, in[1:1+n]...)
			in = in[1+n:]
			continue
		}
		if len(in) < 2 {
			return nil, errCorrupt
		}
		n := c&0x7f | int(in[1]&0xc0)<<1
		n += 3
		p := ptrs[in[1]&0x3f]
		in = in[2:]
		if p == 0 || p > len(out) {
			return nil, errCorrupt
		}
		for ; n > 0; n-- {
			out = append(out, out[len(out)-p])
		}
	}
	if len(out) != size {
		return nil, errCorrupt
	}
	return out, nil
}
