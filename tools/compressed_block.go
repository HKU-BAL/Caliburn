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

package tools

// CompressedBlock is the on-disk / transfer form of one decoded block.
// The live decode table (blockStore) keeps only CompressedPayloadWordCount of the
// four words and drops BlockID (the slot index is the id). Hash is reconstructed
// only when converting back to Block at persistence boundaries.
type CompressedBlock struct {
	BlockID      int
	PayloadWords [4]uint64
}

func lowMask64(n int) uint64 {
	if n <= 0 {
		return 0
	}
	if n >= 64 {
		return ^uint64(0)
	}
	return (uint64(1) << uint(n)) - 1
}

func packPayloadSegsToWords(payload []int, params *Params) [4]uint64 {
	var out [4]uint64
	bitCursor := 0
	for segIdx, segLen := range params.PayloadLenSet {
		val := 0
		if segIdx < len(payload) {
			val = payload[segIdx]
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
			if w < len(out) {
				shift := uint(64 - off - take)
				out[w] |= uint64(part) << shift
			}
			bitCursor += take
			rem -= take
		}
	}
	return out
}

// PackPayloadSegsForCompressed packs payload segments into fixed words for
// CompressedBlock storage.
func PackPayloadSegsForCompressed(payload []int, params *Params) [4]uint64 {
	return packPayloadSegsToWords(payload, params)
}

func unpackWordsToPayloadSegs(words [4]uint64, params *Params) []int {
	res := make([]int, len(params.PayloadLenSet))
	bitCursor := 0
	for segIdx, segLen := range params.PayloadLenSet {
		val := 0
		rem := segLen
		for rem > 0 {
			w := bitCursor >> 6
			off := bitCursor & 63
			free := 64 - off
			take := rem
			if take > free {
				take = free
			}
			part := 0
			if w < len(words) {
				shift := uint(64 - off - take)
				part = int((words[w] >> shift) & lowMask64(take))
			}
			val = (val << uint(take)) | part
			bitCursor += take
			rem -= take
		}
		res[segIdx] = val
	}
	return res
}

func CompressBlock(b Block, params *Params) CompressedBlock {
	return CompressedBlock{
		BlockID:      b.BlockID,
		PayloadWords: packPayloadSegsToWords(b.Payload, params),
	}
}

func DecompressBlock(c CompressedBlock, params *Params) Block {
	return Block{
		BlockID: c.BlockID,
		Payload: unpackWordsToPayloadSegs(c.PayloadWords, params),
		Hash:    nil,
	}
}

// DecompressBlockPayloadOnly restores BlockID and payload only.
// Use this on hot paths that do not consume hash (e.g. RS recovery pre-processing).
func DecompressBlockPayloadOnly(c CompressedBlock, params *Params) Block {
	return Block{
		BlockID: c.BlockID,
		Payload: unpackWordsToPayloadSegs(c.PayloadWords, params),
		Hash:    nil,
	}
}
