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
	"fmt"
	"math/bits"
	"os"
	"path/filepath"
	"sync/atomic"
)

// rowBitset is a concurrent 1-bit-per-row table. Word i>>6, bit i&63.
type rowBitset struct {
	n     int
	words []uint64
}

func newRowBitset(n int) *rowBitset {
	if n < 0 {
		n = 0
	}
	return &rowBitset{n: n, words: make([]uint64, (n+63)/64)}
}

func (b *rowBitset) len() int {
	if b == nil {
		return 0
	}
	return b.n
}

func (b *rowBitset) get(i int) bool {
	if b == nil || i < 0 || i >= b.n {
		return false
	}
	w := uint(i) >> 6
	bit := uint64(1) << (uint(i) & 63)
	return atomic.LoadUint64(&b.words[w])&bit != 0
}

func (b *rowBitset) set(i int, v bool) {
	if b == nil || i < 0 || i >= b.n {
		return
	}
	w := uint(i) >> 6
	bit := uint64(1) << (uint(i) & 63)
	if v {
		atomic.OrUint64(&b.words[w], bit)
		return
	}
	atomic.AndUint64(&b.words[w], ^bit)
}

func (b *rowBitset) count() int {
	if b == nil {
		return 0
	}
	n := 0
	for i := range b.words {
		n += bits.OnesCount64(atomic.LoadUint64(&b.words[i]))
	}
	return n
}

func (b *rowBitset) applyBools(src []bool) {
	for i := 0; i < len(src) && i < b.n; i++ {
		if src[i] {
			b.set(i, true)
		}
	}
}

func (b *rowBitset) packRange(start, count int) []byte {
	if b == nil || count <= 0 {
		return nil
	}
	if start < 0 {
		start = 0
	}
	if start >= b.n {
		return nil
	}
	if start+count > b.n {
		count = b.n - start
	}
	out := make([]byte, (count+7)/8)
	for i := 0; i < count; i++ {
		if b.get(start + i) {
			out[i/8] |= 1 << uint(i&7)
		}
	}
	return out
}

func (b *rowBitset) unpackRange(start int, data []byte, count int) {
	if b == nil || count <= 0 || len(data) == 0 {
		return
	}
	for i := 0; i < count; i++ {
		if i/8 >= len(data) {
			return
		}
		if ((data[i/8] >> uint(i&7)) & 1) == 1 {
			b.set(start+i, true)
		}
	}
}

func writeBitRangeFile(path string, bits []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	return os.WriteFile(path, bits, 0644)
}

func readBitRangeFile(path string) ([]byte, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read row state %q: %w", path, err)
	}
	return data, nil
}
