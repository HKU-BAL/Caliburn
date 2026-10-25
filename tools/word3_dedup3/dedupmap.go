// Copyright 2026 The University of Hong Kong, Department of Computer Science
// All rights reserved.
//
// Redistribution and use in source and binary forms, with or without
// modification, are permitted provided that the following conditions are met:
//
// 1. Redistributions of source code must retain the above copyright
//    notice, this list of conditions and the following disclaimer.
// 2. Redistributions in binary form must reproduce the above copyright
//    notice, this list of conditions and the following disclaimer in the
//    documentation and/or other materials provided with the distribution.
// 3. Neither the name of the copyright holder nor the
//    names of its contributors may be used to endorse or promote products
//    derived from this software without specific prior written permission.
//
// THIS SOFTWARE IS PROVIDED BY THE COPYRIGHT HOLDERS AND CONTRIBUTORS "AS IS" AND
// ANY EXPRESS OR IMPLIED WARRANTIES, INCLUDING, BUT NOT LIMITED TO, THE IMPLIED
// WARRANTIES OF MERCHANTABILITY AND FITNESS FOR A PARTICULAR PURPOSE ARE
// DISCLAIMED. IN NO EVENT SHALL THE COPYRIGHT HOLDER OR CONTRIBUTORS BE LIABLE FOR ANY
// DIRECT, INDIRECT, INCIDENTAL, SPECIAL, EXEMPLARY, OR CONSEQUENTIAL DAMAGES
// (INCLUDING, BUT NOT LIMITED TO, PROCUREMENT OF SUBSTITUTE GOODS OR SERVICES;
// LOSS OF USE, DATA, OR PROFITS; OR BUSINESS INTERRUPTION) HOWEVER CAUSED AND
// ON ANY THEORY OF LIABILITY, WHETHER IN CONTRACT, STRICT LIABILITY, OR TORT
// (INCLUDING NEGLIGENCE OR OTHERWISE) ARISING IN ANY WAY OUT OF THE USE OF THIS
// SOFTWARE, EVEN IF ADVISED OF THE POSSIBILITY OF SUCH DAMAGE.

package word3_dedup3

// hypoDedupKey identifies a search state exactly: the payload bits decided so far, plus the
// (depth, local strandID, index) metadata packed by hypoMeta.
//
//	K0 = payload data bits 0..63    (MSB-first: data bit j at physical position 63-(j&63))
//	K1 = payload data bits 64..127
//	K2 = payload data bits 128..    OR hypoMeta (33 bits: index[8:0] | strandID[23:9] | depth[32:24])
//
// Metadata shares K2 with the tail of the path, which is safe because tools.CompileParams only
// selects this variant when PayloadLen + tools.HypothesisMetaBits <= 192: the low 33 bits of K2 are
// then provably never written by a path bit, so no masking is needed and no aliasing is possible.
//
// Hash bits are deliberately absent from the key. They are a deterministic function of the payload
// bits, the local strand id and the depth - all pinned down by the key - so two states with equal
// keys have generated the same strand prefix and are genuinely interchangeable. The full address
// high bits live inside the payload, so they are covered by the path words too.
//
// parentMove, penalty and indelCount stay out of the key on purpose: they are search bookkeeping,
// and dedupInsert keeps the cheapest of the merged states.
type hypoDedupKey struct {
	K0, K1, K2 uint64
}

// dedupMap is a GC-friendly open-addressing hash table for hypothesis deduplication.
// All storage is a flat slice of value-type entries (no pointers), invisible to the GC scanner.
// Uses a generation counter so Clear() is O(1) instead of O(N).
type dedupMap struct {
	entries []dedupEntry
	mask    uint64
	gen     uint32
}

type dedupEntry struct {
	key hypoDedupKey
	val int32
	gen uint32
}

func newDedupMap(minCap int) *dedupMap {
	target := minCap + minCap*2/3
	cap := 64
	for cap < target {
		cap <<= 1
	}
	return &dedupMap{
		entries: make([]dedupEntry, cap),
		mask:    uint64(cap - 1),
		gen:     1,
	}
}

func (m *dedupMap) Clear() {
	m.gen++
	if m.gen == 0 {
		m.gen = 1
		for i := range m.entries {
			m.entries[i].gen = 0
		}
	}
}

// dedupHash only picks a probe start; hits are confirmed by full key equality, so a hash collision
// costs one extra probe and can never merge two distinct states.
func dedupHash(key hypoDedupKey) uint64 {
	h := key.K0 ^ (key.K1 * 0x9E3779B97F4A7C15)
	h ^= key.K2 * 0x517CC1B727220A95
	h ^= h >> 33
	h *= 0xFF51AFD7ED558CCD
	h ^= h >> 33
	h *= 0xC4CEB9FE1A85EC53
	h ^= h >> 33
	return h
}

// Insert returns the stored value for key and whether it was already present.
func (m *dedupMap) Insert(key hypoDedupKey, val int) (int, bool) {
	h := dedupHash(key)
	mask := m.mask
	gen := m.gen
	entries := m.entries
	for i := h & mask; ; i = (i + 1) & mask {
		e := &entries[i]
		if e.gen != gen {
			e.key = key
			e.val = int32(val)
			e.gen = gen
			return val, false
		}
		if e.key == key {
			return int(e.val), true
		}
	}
}
