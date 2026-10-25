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

import (
	"math/bits"
	"sync/atomic"
)

// blockStore is the in-memory table of decoded blocks.
//
// CompressedBlock is the on-disk / transfer type and always carries a
// BlockID plus four payload words. The live table does not: BlockID is the
// slot index, unused high words are dropped, and IsDecoded is one bit.
// stride comes from Params.CompressedPayloadWordCount, so every preset uses this
// one store instead of a wordN_dedupM variant.
type blockStore struct {
	maxID  int
	stride int
	words  []uint64
	flags  []uint64
}

func payloadStride(params *Params) int {
	n := 4
	if params != nil {
		if params.CompressedPayloadWordCount > 0 {
			n = params.CompressedPayloadWordCount
		} else if params.PayloadLen > 0 {
			n = (params.PayloadLen + 63) / 64
		}
	}
	if n < 1 {
		return 1
	}
	if n > 4 {
		return 4
	}
	return n
}

func newBlockStore(maxid int, params *Params) blockStore {
	return makeBlockStore(maxid, params, true)
}

func newBlockStoreFlagsOnly(maxid int, params *Params) blockStore {
	return makeBlockStore(maxid, params, false)
}

func makeBlockStore(maxid int, params *Params, keepWords bool) blockStore {
	if maxid < 0 {
		maxid = 0
	}
	stride := payloadStride(params)
	s := blockStore{
		maxID:  maxid,
		stride: stride,
		flags:  make([]uint64, (maxid+63)/64),
	}
	if keepWords {
		s.words = make([]uint64, maxid*stride)
	}
	return s
}

func (s *blockStore) decoded(id int) bool {
	if id < 0 || id >= s.maxID {
		return false
	}
	w := uint(id) >> 6
	bit := uint64(1) << (uint(id) & 63)
	return atomic.LoadUint64(&s.flags[w])&bit != 0
}

func (s *blockStore) setFlag(id int) {
	w := uint(id) >> 6
	bit := uint64(1) << (uint(id) & 63)
	atomic.OrUint64(&s.flags[w], bit)
}

func (s *blockStore) putWords(id int, words [4]uint64) {
	off := id * s.stride
	for i := 0; i < s.stride; i++ {
		s.words[off+i] = words[i]
	}
}

func (s *blockStore) put(id int, words [4]uint64, overwrite bool) bool {
	if id < 0 || id >= s.maxID {
		return false
	}
	if !overwrite && s.decoded(id) {
		return false
	}
	if s.words != nil {
		s.putWords(id, words)
	}
	s.setFlag(id)
	return true
}

func (s *blockStore) words4(id int) [4]uint64 {
	var out [4]uint64
	if id < 0 || id >= s.maxID || s.stride == 0 || s.words == nil {
		return out
	}
	off := id * s.stride
	copy(out[:], s.words[off:off+s.stride])
	return out
}

func (s *blockStore) block(id int) (CompressedBlock, bool) {
	if !s.decoded(id) || s.words == nil {
		return CompressedBlock{BlockID: -1}, false
	}
	return CompressedBlock{BlockID: id, PayloadWords: s.words4(id)}, true
}

func (s *blockStore) decodedCount(n int) int {
	if n > s.maxID {
		n = s.maxID
	}
	if n <= 0 {
		return 0
	}
	full := n >> 6
	count := 0
	for i := 0; i < full; i++ {
		count += bits.OnesCount64(atomic.LoadUint64(&s.flags[i]))
	}
	if rem := n & 63; rem != 0 && full < len(s.flags) {
		mask := (uint64(1) << uint(rem)) - 1
		count += bits.OnesCount64(atomic.LoadUint64(&s.flags[full]) & mask)
	}
	return count
}

func (s *blockStore) clearAll() {
	for i := range s.flags {
		atomic.StoreUint64(&s.flags[i], 0)
	}
}
