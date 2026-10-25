// Copyright 2026 The University of Hong Kong, Department of Computer Science
// All rights reserved.
//
// Redistribution and use in source and binary forms, with or without
// modification, are permitted provided that the following conditions are met:
//
//  1. Redistributions of source code must retain the above copyright
//     notice, this list of conditions and the following disclaimer.
//  2. Redistributions in binary form must reproduce the above copyright
//     notice, this list of conditions and the following disclaimer in the
//     documentation and/or other materials provided with the distribution.
//  3. Neither the name of the copyright holder nor the
//     names of its contributors may be used to endorse or promote products
//     derived from this software without specific prior written permission.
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
package tools

import (
	"encoding/binary"
)

func IntToBytes(n int) []byte {
	b := make([]byte, 8)
	binary.LittleEndian.PutUint64(b, uint64(n))
	return b
}

func PadBytes(b []byte, desiredLength int) []byte {
	paddedBytes := make([]byte, desiredLength-len(b))
	b = append(b, paddedBytes...)
	return b
}

func UnpackPayloadToFlatSmallArchive(payload []int, params *Params) []int {
	flat := make([]int, params.PayloadLen)
	offset := 0
	for i := 0; i < len(params.PayloadLenSet); i++ {
		bits := UnpackIntToBits(payload[i], params.PayloadLenSet[i])
		copy(flat[offset:], bits)
		offset += params.PayloadLenSet[i]
	}
	return flat
}

// PrefixPayloadSegsPackedUint64 returns one uint64 per payload segment 1..upto.
// payload is already packed (one int per segment).
func PrefixPayloadSegsPackedUint64(payload []int, upto int, params *Params) []uint64 {
	if upto <= 0 {
		return nil
	}
	out := make([]uint64, upto)
	for i := 1; i <= upto && i < len(params.PayloadLenSet); i++ {
		if i < len(payload) {
			out[i-1] = uint64(payload[i])
		}
	}
	return out
}

// AllPayloadSegsPackedUint64 returns one uint64 per payload segment 0..n-1.
// payload is already packed (one int per segment).
func AllPayloadSegsPackedUint64(payload []int, params *Params) []uint64 {
	n := len(params.PayloadLenSet)
	out := make([]uint64, n)
	for i := 0; i < n && i < len(payload); i++ {
		out[i] = uint64(payload[i])
	}
	return out
}

// PackPayloadAll packs all payload segments (global indices 0..n-1) into compact uint64 words.
// segs[i] is the packed value of payload segment i.
func PackPayloadAll(segs []uint64, n int, params *Params) []uint64 {
	out := make([]uint64, params.PackedPayloadWordCount)
	for i := 0; i < n && i < len(params.PayloadPackWord); i++ {
		out[params.PayloadPackWord[i]] |= segs[i] << uint(params.PayloadPackShift[i])
	}
	return out
}

// PackPayloadPrefix packs payload segments 1..count (global indices) into compact uint64 words.
// segs[0] corresponds to global segment 1, segs[1] to global segment 2, etc.
func PackPayloadPrefix(segs []uint64, count int, params *Params) []uint64 {
	out := make([]uint64, params.PackedPayloadWordCount)
	for i := 0; i < count && i < len(segs); i++ {
		gi := i + 1
		if gi >= len(params.PayloadPackWord) {
			break
		}
		out[params.PayloadPackWord[gi]] |= segs[i] << uint(params.PayloadPackShift[gi])
	}
	return out
}

// hashSalt packs the non-path inputs that distinguish two hash checkpoints with the same
// data-bit prefix (later bits still zero). localID is AddrLowBits of the strand id; index is
// the hash-segment id (0 = Hash_0). Both sit in the low 32 bits of the last Dedup word, which
// CompileParams keeps clear of payload bits (PayloadLen+33 <= 64*DedupWords).
func hashSalt(localID, index int) uint64 {
	return uint64(uint16(localID)) | (uint64(uint16(index)) << 16)
}

func mixDedupWords(words [4]uint64, n int) uint64 {
	if n < 1 {
		n = 1
	}
	h := words[0]
	for i := 1; i < n; i++ {
		h ^= words[i] * 0x9E3779B97F4A7C15
		h ^= h >> 33
	}
	h *= 0xFF51AFD7ED558CCD
	h ^= h >> 33
	h *= 0xC4CEB9FE1A85EC53
	h ^= h >> 33
	return h
}

func hashMaskForIndex(index int, params *Params) int {
	if index > 0 && index < len(params.HashMaskSet) {
		return params.HashMaskSet[index]
	}
	if len(params.HashMaskSet) > 0 {
		return params.HashMaskSet[0]
	}
	return params.HashMask0
}

func dedupWordCount(params *Params) int {
	n := params.DedupWordCount
	if n < 1 {
		return 1
	}
	if n > 4 {
		return 4
	}
	return n
}

// HashFromBits mixes Hypothesis.Bits (MSB-first data-bit words) plus salt in the last Dedup
// word. Decoders call this directly at a hash-segment start, when later payload bits are still 0.
func HashFromBits(bits []uint64, localID, index int, params *Params) int {
	n := dedupWordCount(params)
	var words [4]uint64
	copy(words[:], bits)
	words[n-1] |= hashSalt(localID, index)
	return int(mixDedupWords(words, n)) & hashMaskForIndex(index, params)
}

// HashFromBitsPrefix is HashFromBits after zeroing payload bits past hash-segment index.
// Use it when Bits already holds the full path (encode / traceback). index<=0 keeps every bit (Hash_0).
func HashFromBitsPrefix(bits []uint64, localID, index int, params *Params) int {
	if index <= 0 {
		return HashFromBits(bits, localID, 0, params)
	}
	end := params.PayloadLen
	if index < len(params.SegDataStart) && index < len(params.PayloadLenSet) {
		end = params.SegDataStart[index] + params.PayloadLenSet[index]
	}
	masked := maskDataBits(bits, end)
	return HashFromBits(masked[:], localID, index, params)
}

func maskDataBits(bits []uint64, nbits int) [4]uint64 {
	var out [4]uint64
	copy(out[:], bits)
	if nbits <= 0 {
		return [4]uint64{}
	}
	full := nbits >> 6
	rem := nbits & 63
	if rem == 0 {
		for i := full; i < 4; i++ {
			out[i] = 0
		}
		return out
	}
	if full < 4 {
		out[full] &= ^uint64(0) << uint(64-rem)
		for i := full + 1; i < 4; i++ {
			out[i] = 0
		}
	}
	return out
}

// packPayloadToDataBits writes payload segments into the same MSB-first data-bit words the
// decoder stores in Hypothesis.Bits. hashIndex<=0 packs every segment (strand order 1..N,0);
// hashIndex==k packs only segments 1..k.
func packPayloadToDataBits(payload []int, hashIndex int, params *Params) [4]uint64 {
	var out [4]uint64
	putSeg := func(segIdx int) {
		if segIdx < 0 || segIdx >= len(params.PayloadLenSet) {
			return
		}
		segLen := params.PayloadLenSet[segIdx]
		if segLen <= 0 {
			return
		}
		val := 0
		if segIdx < len(payload) {
			val = payload[segIdx]
		}
		bitCursor := 0
		if segIdx < len(params.SegDataStart) {
			bitCursor = params.SegDataStart[segIdx]
		}
		rem := segLen
		for rem > 0 {
			w := bitCursor >> 6
			off := bitCursor & 63
			free := 64 - off
			take := rem
			if take > free {
				take = free
			}
			part := int((uint64(val) >> uint(rem-take)) & lowMask64(take))
			if w >= 0 && w < 4 {
				out[w] |= uint64(part) << uint(64-off-take)
			}
			bitCursor += take
			rem -= take
		}
	}
	if hashIndex <= 0 {
		for k := 1; k < len(params.PayloadLenSet); k++ {
			putSeg(k)
		}
		putSeg(0)
		return out
	}
	for k := 1; k <= hashIndex && k < len(params.PayloadLenSet); k++ {
		putSeg(k)
	}
	return out
}

func Hash0Payload(strandID int, payload []int, params *Params) int {
	words := packPayloadToDataBits(payload, 0, params)
	return HashFromBits(words[:], strandID, 0, params)
}

func HashIndex(strandID int, payload []int, index int, params *Params) int {
	words := packPayloadToDataBits(payload, index, params)
	return HashFromBits(words[:], strandID, index, params)
}
