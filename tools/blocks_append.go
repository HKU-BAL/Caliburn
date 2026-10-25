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
	"bufio"
	"encoding/binary"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
)

const (
	appendMagic      = "GNBL"
	appendVersion    = uint32(2)
	appendHeaderSize = 16
	appendFormatName = "append-v2"
)

func blockPartCap(params *Params) int {
	maxPkg := 1
	if params != nil && params.MaxpackageNum > 0 {
		maxPkg = params.MaxpackageNum
	}
	cap := 0
	if params != nil {
		cap = params.BatchMaxStrands
	}
	if cap <= 0 {
		cap = maxPkg
	}
	if maxPkg > 1 {
		cap -= cap % maxPkg
		if cap <= 0 {
			cap = maxPkg
		}
	}
	return cap
}

func appendRecordSize(stride int) int {
	return 4 + stride*8
}

func partIndexForBlock(id, partCap int) int {
	if id < 0 || partCap <= 0 {
		return 0
	}
	return id / partCap
}

type blockPartAppender struct {
	dataDir string
	partCap int
	stride  int
	mu      sync.Mutex
	parts   map[int]*partWriter
}

type partWriter struct {
	mu    sync.Mutex
	f     *os.File
	bw    *bufio.Writer
	count int
}

func openBlockPartAppender(dataDir string, partCap, stride int) (*blockPartAppender, error) {
	if partCap <= 0 {
		partCap = 1
	}
	if stride < 1 {
		stride = 1
	}
	if stride > 4 {
		stride = 4
	}
	if err := os.MkdirAll(BlocksDir(dataDir), 0755); err != nil {
		return nil, err
	}
	return &blockPartAppender{
		dataDir: dataDir,
		partCap: partCap,
		stride:  stride,
		parts:   make(map[int]*partWriter),
	}, nil
}

func (a *blockPartAppender) append(b CompressedBlock) error {
	if a == nil || b.BlockID < 0 {
		return nil
	}
	idx := partIndexForBlock(b.BlockID, a.partCap)
	pw, err := a.writer(idx)
	if err != nil {
		return err
	}
	pw.mu.Lock()
	defer pw.mu.Unlock()
	if err := writeAppendRecord(pw.bw, a.stride, b); err != nil {
		return err
	}
	pw.count++
	return nil
}

func (a *blockPartAppender) writer(idx int) (*partWriter, error) {
	a.mu.Lock()
	pw, ok := a.parts[idx]
	if ok {
		a.mu.Unlock()
		return pw, nil
	}
	a.mu.Unlock()

	path := BlocksPartPath(a.dataDir, idx)
	f, count, err := openAppendPartFile(path, a.stride, a.partCap)
	if err != nil {
		return nil, err
	}
	pw = &partWriter{f: f, bw: bufio.NewWriterSize(f, 1<<20), count: count}

	a.mu.Lock()
	if existing, ok := a.parts[idx]; ok {
		a.mu.Unlock()
		_ = f.Close()
		return existing, nil
	}
	a.parts[idx] = pw
	a.mu.Unlock()
	return pw, nil
}

func (a *blockPartAppender) flush() error {
	if a == nil {
		return nil
	}
	a.mu.Lock()
	writers := make([]*partWriter, 0, len(a.parts))
	for _, pw := range a.parts {
		writers = append(writers, pw)
	}
	a.mu.Unlock()
	for _, pw := range writers {
		pw.mu.Lock()
		err := pw.bw.Flush()
		pw.mu.Unlock()
		if err != nil {
			return err
		}
	}
	return nil
}

func (a *blockPartAppender) flushAndManifest(totalBlocks int) error {
	if err := a.flush(); err != nil {
		return err
	}
	return a.writeManifest(totalBlocks)
}

func (a *blockPartAppender) writeManifest(totalBlocks int) error {
	if a == nil {
		return nil
	}
	idxs := listBlockPartIndexes(a.dataDir)
	a.mu.Lock()
	for idx := range a.parts {
		idxs = appendUniqueInt(idxs, idx)
	}
	counts := make(map[int]int, len(a.parts))
	for idx, pw := range a.parts {
		pw.mu.Lock()
		counts[idx] = pw.count
		pw.mu.Unlock()
	}
	a.mu.Unlock()
	sort.Ints(idxs)
	manifest := CompressedBlockPartsManifest{
		Version:     1,
		Format:      appendFormatName,
		TotalBlocks: totalBlocks,
		Stride:      a.stride,
		PartCap:     a.partCap,
	}
	for _, idx := range idxs {
		n := counts[idx]
		if n == 0 {
			n = appendPartRecordCount(BlocksPartPath(a.dataDir, idx), a.stride)
		}
		manifest.Parts = append(manifest.Parts, CompressedBlockPart{
			File:  BlocksPartRel(idx),
			Count: n,
		})
	}
	return SaveCompressedBlockPartsManifest(CompressedBlocksPartsManifestFile(a.dataDir), manifest)
}

func (a *blockPartAppender) close() error {
	if a == nil {
		return nil
	}
	if err := a.flush(); err != nil {
		return err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	var first error
	for idx, pw := range a.parts {
		pw.mu.Lock()
		if err := pw.bw.Flush(); err != nil && first == nil {
			first = err
		}
		if err := pw.f.Close(); err != nil && first == nil {
			first = err
		}
		pw.mu.Unlock()
		delete(a.parts, idx)
	}
	return first
}

func writeAppendHeader(w io.Writer, stride, partCap int) error {
	var hdr [appendHeaderSize]byte
	copy(hdr[0:4], appendMagic)
	binary.LittleEndian.PutUint32(hdr[4:8], appendVersion)
	binary.LittleEndian.PutUint32(hdr[8:12], uint32(stride))
	binary.LittleEndian.PutUint32(hdr[12:16], uint32(partCap))
	_, err := w.Write(hdr[:])
	return err
}

func readAppendHeader(r io.Reader) (stride, partCap int, err error) {
	var hdr [appendHeaderSize]byte
	if _, err = io.ReadFull(r, hdr[:]); err != nil {
		return 0, 0, err
	}
	if string(hdr[0:4]) != appendMagic {
		return 0, 0, fmt.Errorf("block part: bad magic")
	}
	if binary.LittleEndian.Uint32(hdr[4:8]) != appendVersion {
		return 0, 0, fmt.Errorf("block part: unsupported version")
	}
	stride = int(binary.LittleEndian.Uint32(hdr[8:12]))
	partCap = int(binary.LittleEndian.Uint32(hdr[12:16]))
	if stride < 1 || stride > 4 {
		return 0, 0, fmt.Errorf("block part: bad stride %d", stride)
	}
	return stride, partCap, nil
}

func writeAppendRecord(w io.Writer, stride int, b CompressedBlock) error {
	var buf [4 + 4*8]byte
	binary.LittleEndian.PutUint32(buf[0:4], uint32(b.BlockID))
	off := 4
	for i := 0; i < stride; i++ {
		binary.LittleEndian.PutUint64(buf[off:off+8], b.PayloadWords[i])
		off += 8
	}
	_, err := w.Write(buf[:off])
	return err
}

func openAppendPartFile(path string, stride, partCap int) (*os.File, int, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return nil, 0, err
	}
	if !fileExists(path) {
		f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0644)
		if err != nil {
			return nil, 0, err
		}
		if err := writeAppendHeader(f, stride, partCap); err != nil {
			_ = f.Close()
			return nil, 0, err
		}
		return f, 0, nil
	}
	f, err := os.OpenFile(path, os.O_RDWR, 0644)
	if err != nil {
		return nil, 0, err
	}
	gotStride, _, err := readAppendHeader(f)
	if err != nil {
		_ = f.Close()
		return nil, 0, err
	}
	if gotStride != stride {
		_ = f.Close()
		return nil, 0, fmt.Errorf("block part %s: stride %d != %d", path, gotStride, stride)
	}
	rec := appendRecordSize(stride)
	st, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return nil, 0, err
	}
	body := st.Size() - appendHeaderSize
	if body < 0 {
		_ = f.Close()
		return nil, 0, fmt.Errorf("block part %s: truncated header", path)
	}
	complete := body / int64(rec)
	if rem := body % int64(rec); rem != 0 {
		if err := f.Truncate(appendHeaderSize + complete*int64(rec)); err != nil {
			_ = f.Close()
			return nil, 0, err
		}
	}
	if _, err := f.Seek(0, io.SeekEnd); err != nil {
		_ = f.Close()
		return nil, 0, err
	}
	return f, int(complete), nil
}

func scanAppendPart(path string, expectStride int, visit func(CompressedBlock)) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	stride, _, err := readAppendHeader(f)
	if err != nil {
		return err
	}
	if expectStride > 0 && stride != expectStride {
		return fmt.Errorf("block part %s: stride %d != %d", path, stride, expectStride)
	}
	rec := appendRecordSize(stride)
	buf := make([]byte, rec)
	for {
		_, err := io.ReadFull(f, buf)
		if err == io.EOF || err == io.ErrUnexpectedEOF {
			return nil
		}
		if err != nil {
			return err
		}
		var b CompressedBlock
		b.BlockID = int(binary.LittleEndian.Uint32(buf[0:4]))
		off := 4
		for i := 0; i < stride; i++ {
			b.PayloadWords[i] = binary.LittleEndian.Uint64(buf[off : off+8])
			off += 8
		}
		visit(b)
	}
}

type partBlockCache struct {
	start  int
	n      int
	stride int
	words  []uint64
	have   []uint64
}

func newPartBlockCache(start, n, stride int) *partBlockCache {
	if n < 0 {
		n = 0
	}
	if stride < 1 {
		stride = 1
	}
	return &partBlockCache{
		start:  start,
		n:      n,
		stride: stride,
		words:  make([]uint64, n*stride),
		have:   make([]uint64, (n+63)/64),
	}
}

func (c *partBlockCache) has(id int) bool {
	if c == nil || id < c.start || id >= c.start+c.n {
		return false
	}
	i := id - c.start
	return c.have[i>>6]&(uint64(1)<<uint(i&63)) != 0
}

func (c *partBlockCache) BlockDecoded(id int) bool {
	return c.has(id)
}

func (c *partBlockCache) put(b CompressedBlock) {
	if c == nil || b.BlockID < c.start || b.BlockID >= c.start+c.n {
		return
	}
	i := b.BlockID - c.start
	off := i * c.stride
	for w := 0; w < c.stride; w++ {
		c.words[off+w] = b.PayloadWords[w]
	}
	c.have[i>>6] |= uint64(1) << uint(i&63)
}

func (c *partBlockCache) CompressedBlock(id int) (CompressedBlock, bool) {
	if !c.has(id) {
		return CompressedBlock{BlockID: -1}, false
	}
	i := id - c.start
	off := i * c.stride
	var words [4]uint64
	copy(words[:], c.words[off:off+c.stride])
	return CompressedBlock{BlockID: id, PayloadWords: words}, true
}

func (c *partBlockCache) count() int {
	if c == nil {
		return 0
	}
	n := 0
	for _, w := range c.have {
		n += bitsOnesCount64(w)
	}
	return n
}

func bitsOnesCount64(x uint64) int {
	n := 0
	for x != 0 {
		n++
		x &= x - 1
	}
	return n
}

func loadPartBlockCache(path string, stride, partCap, partIdx int) (*partBlockCache, error) {
	start := partIdx * partCap
	c := newPartBlockCache(start, partCap, stride)
	if !fileExists(path) {
		return c, nil
	}
	err := scanAppendPart(path, stride, func(b CompressedBlock) {
		c.put(b)
	})
	return c, err
}

func appendPartRecordCount(path string, stride int) int {
	st, err := os.Stat(path)
	if err != nil {
		return 0
	}
	body := st.Size() - appendHeaderSize
	if body <= 0 {
		return 0
	}
	rec := int64(appendRecordSize(stride))
	if rec <= 0 {
		return 0
	}
	return int(body / rec)
}

func listBlockPartIndexes(dataDir string) []int {
	matches, err := filepath.Glob(filepath.Join(BlocksDir(dataDir), "part-*"))
	if err != nil {
		return nil
	}
	seen := map[int]bool{}
	var out []int
	for _, p := range matches {
		base := filepath.Base(p)
		n, err := strconv.Atoi(strings.TrimPrefix(base, "part-"))
		if err != nil || n < 0 || seen[n] {
			continue
		}
		seen[n] = true
		out = append(out, n)
	}
	sort.Ints(out)
	return out
}

func appendUniqueInt(dst []int, v int) []int {
	for _, x := range dst {
		if x == v {
			return dst
		}
	}
	return append(dst, v)
}

func applyAppendPartFlags(set *IDtobeDecode, dataDir string) error {
	stride := payloadStride(set.params)
	for _, idx := range listBlockPartIndexes(dataDir) {
		path := BlocksPartPath(dataDir, idx)
		err := scanAppendPart(path, stride, func(b CompressedBlock) {
			if b.BlockID >= 0 && b.BlockID < set.MaxID {
				set.blocks.setFlag(b.BlockID)
			}
		})
		if err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	return nil
}

func loadCompressedBlocksFromDir(dataDir string, params *Params) ([]CompressedBlock, error) {
	stride := payloadStride(params)
	var out []CompressedBlock
	for _, idx := range listBlockPartIndexes(dataDir) {
		byID := map[int]CompressedBlock{}
		err := scanAppendPart(BlocksPartPath(dataDir, idx), stride, func(b CompressedBlock) {
			if b.BlockID >= 0 {
				byID[b.BlockID] = b
			}
		})
		if err != nil {
			return nil, err
		}
		ids := make([]int, 0, len(byID))
		for id := range byID {
			ids = append(ids, id)
		}
		sort.Ints(ids)
		for _, id := range ids {
			out = append(out, byID[id])
		}
	}
	return out, nil
}

func saveCompressedBlocksFromSet(dataDir string, set *IDtobeDecode, blocknum int, params *Params) error {
	_ = dataDir
	_ = params
	if set != nil && set.sink != nil {
		return set.sink.flushAndManifest(blocknum)
	}
	return nil
}
