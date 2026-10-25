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
	"fmt"
	"sync"
	"sync/atomic"
)

// type IDset struct {
// 	IsDecoded atomic.Bool
// }

type DataSet struct {
	BlockData Block
	IsDecoded atomic.Bool
	BlockLock sync.Mutex
}

type IDtobeDecodeSmallArchive struct {
	ExistBlocks []DataSet
	MaxID       int
	// RowDecodeDone is indexed by error-FASTA row; persisted as State/rows.state.
	RowDecodeDone []atomic.Bool
	// Per-package after-round RS recovery flags; persisted in DecodeMeta.
	pkgRecovered []atomic.Bool // true: recovered successfully or already complete
	suspicious   *SuspiciousSet
}

func (set *IDtobeDecodeSmallArchive) CollectsSuspicious() bool {
	return set != nil && set.suspicious != nil
}

func (set *IDtobeDecodeSmallArchive) initRowDecodeState(rowCount int, fromFile []bool) {
	if rowCount <= 0 {
		set.RowDecodeDone = nil
		return
	}
	set.RowDecodeDone = make([]atomic.Bool, rowCount)
	for i := 0; i < rowCount; i++ {
		v := false
		if fromFile != nil && i < len(fromFile) {
			v = fromFile[i]
		}
		set.RowDecodeDone[i].Store(v)
	}
}

// RowDecodeDoneBools returns a snapshot of RowDecodeDone (e.g. for SaveDecodeMeta).
func (set *IDtobeDecodeSmallArchive) RowDecodeDoneBools() []bool {
	if len(set.RowDecodeDone) == 0 {
		return nil
	}
	out := make([]bool, len(set.RowDecodeDone))
	for i := range set.RowDecodeDone {
		out[i] = set.RowDecodeDone[i].Load()
	}
	return out
}

// Init resets strand slots [0,maxid). rowStateLen is len(RowDecodeDone); if <=0, uses maxid.
func (set *IDtobeDecodeSmallArchive) Init(maxid int, rowStateLen int, params *Params, pkgFromMeta []bool, rowDone []bool) {
	set.MaxID = maxid
	set.ExistBlocks = make([]DataSet, maxid)
	for i := 0; i < set.MaxID; i++ {
		set.ExistBlocks[i].IsDecoded.Store(false)
		set.ExistBlocks[i].BlockData.BlockID = -1
	}
	rl := rowStateLen
	if rl <= 0 {
		rl = maxid
	}
	set.initRowDecodeState(rl, rowDone)
	set.initPkgRecoverState(maxid, params, pkgFromMeta)
}

func (set *IDtobeDecodeSmallArchive) initPkgRecoverState(maxid int, params *Params, fromMeta []bool) {
	pkgNum := PkgCountFromBlockNumByParams(maxid, params)
	if fromMeta != nil && len(fromMeta) > 0 {
		pkgNum = len(fromMeta)
	}
	set.pkgRecovered = make([]atomic.Bool, pkgNum)
	for i := 0; i < pkgNum; i++ {
		v := false
		if fromMeta != nil && i < len(fromMeta) {
			v = fromMeta[i]
		}
		set.pkgRecovered[i].Store(v)
	}
}

// PkgRecoveredBools returns a snapshot of per-package after-round RS recovery flags.
func (set *IDtobeDecodeSmallArchive) PkgRecoveredBools() []bool {
	if len(set.pkgRecovered) == 0 {
		return nil
	}
	out := make([]bool, len(set.pkgRecovered))
	for i := range set.pkgRecovered {
		out[i] = set.pkgRecovered[i].Load()
	}
	return out
}

// InitWithBlocks resets strand slots then applies blocks. rowStateLen is len(RowDecodeDone); if <=0, uses maxid.
// rowDone loads persisted row flags from DecodeMeta when non-nil (indices < rowStateLen); missing entries stay false.
func (set *IDtobeDecodeSmallArchive) InitWithBlocks(maxid int, blocks []Block, rowStateLen int, params *Params, rowDone []bool, pkgFromMeta []bool) {
	set.MaxID = maxid
	set.ExistBlocks = make([]DataSet, maxid)
	for i := 0; i < set.MaxID; i++ {
		set.ExistBlocks[i].IsDecoded.Store(false)
		set.ExistBlocks[i].BlockData.BlockID = -1
	}
	for _, b := range blocks {
		if b.BlockID >= 0 && b.BlockID < maxid {
			set.ExistBlocks[b.BlockID].IsDecoded.Store(true)
			set.ExistBlocks[b.BlockID].BlockData = b
		}
	}
	rl := rowStateLen
	if rl <= 0 {
		rl = maxid
	}
	set.initRowDecodeState(rl, rowDone)
	set.initPkgRecoverState(maxid, params, pkgFromMeta)
}

func (set *IDtobeDecodeSmallArchive) UpdateDataBlock(b Block) {
	if b.BlockID >= 0 && b.BlockID < set.MaxID && !set.ExistBlocks[b.BlockID].IsDecoded.Load() {
		set.ExistBlocks[b.BlockID].BlockLock.Lock()
		set.ExistBlocks[b.BlockID].IsDecoded.Store(true)
		set.ExistBlocks[b.BlockID].BlockData = b
		set.ExistBlocks[b.BlockID].BlockLock.Unlock()
	}
}

func (set *IDtobeDecodeSmallArchive) OverwriteDataBlock(b Block) {
	if b.BlockID >= 0 && b.BlockID < set.MaxID {
		set.ExistBlocks[b.BlockID].BlockLock.Lock()
		set.ExistBlocks[b.BlockID].IsDecoded.Store(true)
		set.ExistBlocks[b.BlockID].BlockData = b
		set.ExistBlocks[b.BlockID].BlockLock.Unlock()
	}
}

func (set *IDtobeDecodeSmallArchive) ReadDataBlock(id int) Block {
	var b Block
	if id >= 0 && id < set.MaxID {
		// set.ExistBlocks[id].BlockLock.Lock()
		b = set.ExistBlocks[id].BlockData.DeepCopy()
		// set.ExistBlocks[id].BlockLock.Unlock()
	}
	return b
}

// GatherBlocksFromSet builds a sparse []Block from populated strand slots [0,blocknum),
// for Reed–Solomon (TryToRecoverDataviaRSCode) and SaveBlocks. Order is not relied on by BlocksintoBits.
// Call only when no concurrent writers touch ExistBlocks (e.g. after Decode_Parallel wg.Wait); no locking.
func GatherBlocksFromSet(set *IDtobeDecodeSmallArchive, blocknum int) []Block {
	var out []Block
	n := blocknum
	if set.MaxID < n {
		n = set.MaxID
	}
	for id := 0; id < n; id++ {
		data := set.ExistBlocks[id].BlockData
		if data.BlockID >= 0 && data.BlockID < blocknum {
			out = append(out, data.DeepCopy())
		}
	}
	return out
}

func (set *IDtobeDecodeSmallArchive) Analysis() {
	count := 0
	for i := 0; i < len(set.ExistBlocks); i++ {
		if set.ExistBlocks[i].IsDecoded.Load() {
			count++
		}
	}
	fmt.Println(count, "in set have been decoded!")
}

func (set *IDtobeDecodeSmallArchive) PackageErasureCount(pkgIdx int, maxPkg int) int {
	start := pkgIdx * maxPkg
	end := start + maxPkg
	if end > set.MaxID {
		end = set.MaxID
	}
	missing := 0
	for i := start; i < end; i++ {
		if !set.ExistBlocks[i].IsDecoded.Load() {
			missing++
		}
	}
	return missing
}

func ReEncodeBlock(blockID int, fullPayload []int, hash0 int, params *Params) string {
	b := Block{BlockID: blockID}
	b.Hash = make([]int, len(params.HashLenSet))
	b.Hash[0] = hash0
	b.Payload = make([]int, len(params.PayloadLenSet))
	off := 0
	for i := 0; i < len(params.PayloadLenSet); i++ {
		b.Payload[i] = PackBitsToInt(fullPayload[off : off+params.PayloadLenSet[i]])
		off += params.PayloadLenSet[i]
	}
	for i := 1; i < len(params.HashLenSet); i++ {
		if params.HashLenSet[i] == 0 {
			continue
		}
		b.Hash[i] = HashIndex(blockID, b.Payload, i, params)
	}
	return Block2DNASmallArchive(b, params)
}

func BoundedEditDistance(s1, s2 string, maxED int) int {
	n, m := len(s1), len(s2)
	if n-m > maxED || m-n > maxED {
		return maxED + 1
	}

	prev := make([]int, m+1)
	curr := make([]int, m+1)
	for j := 0; j <= m; j++ {
		prev[j] = j
	}
	for i := 1; i <= n; i++ {
		curr[0] = i
		rowMin := curr[0]
		for j := 1; j <= m; j++ {
			cost := 1
			if s1[i-1] == s2[j-1] {
				cost = 0
			}
			v := prev[j] + 1
			if curr[j-1]+1 < v {
				v = curr[j-1] + 1
			}
			if prev[j-1]+cost < v {
				v = prev[j-1] + cost
			}
			curr[j] = v
			if v < rowMin {
				rowMin = v
			}
		}
		if rowMin > maxED {
			return maxED + 1
		}
		prev, curr = curr, prev
	}
	return prev[m]
}

func Pattern2runes(Pattern int, params *Params) []rune {
	res := make([]rune, params.PreviousNuc)
	temp := Pattern
	for i := 0; i < params.PreviousNuc; i++ {
		res[params.PreviousNuc-1-i] = Int2Nuc(temp & 3)
		temp = temp >> 2
	}

	return res
}

func Runes2Pattern(p []rune, params *Params) int {
	res := 0
	temp := 0
	for i := 0; i < params.PreviousNuc; i++ {
		res += Nuc2Int(p[params.PreviousNuc-1-i]) << temp
		temp += 2
	}

	return res
}

func decodeCoreSmallArchive(consensus []rune, Maxhypo int, EDmax int, maxPenaltyBuckets int, set *IDtobeDecodeSmallArchive, params *Params, initIDs []int) DecodeResult {
	fn, ok := smallArchiveDecoders[params.DecodeFunction]
	if !ok {
		panic(linkErr("small archive", params))
	}
	return fn(consensus, Maxhypo, EDmax, maxPenaltyBuckets, set, params, initIDs)
}

func Updateinfo_Singlethread(consensus []rune, Maxhypo int, EDmax int, maxPenaltyBuckets int, set *IDtobeDecodeSmallArchive, params *Params, initIDs []int) DecodeResult {
	return decodeCoreSmallArchive(consensus, Maxhypo, EDmax, maxPenaltyBuckets, set, params, initIDs)
}

// Decode_Parallel runs parallel decode over full Consensus; results live in set.ExistBlocks[BlockID].
// Rows with set.RowDecodeDone[i] already true are skipped (no decode work).
// Per-row success updates set.RowDecodeDone[i].
// RS recovery is intentionally not performed here; it runs only after a decode round.
func Decode_ParallelSmallArchive(Consensus []string, Maxhypo int, threads int, EDmax int, maxPenaltyBuckets int, set *IDtobeDecodeSmallArchive, params *Params) {
	blocknum := len(Consensus)
	if blocknum == 0 {
		return
	}
	if threads <= 0 {
		threads = 1
	}
	workerCount := threads
	if workerCount > blocknum {
		workerCount = blocknum
	}

	initIDs := make([]int, 0, set.MaxID)
	for i := 0; i < set.MaxID; i++ {
		if !set.ExistBlocks[i].IsDecoded.Load() {
			initIDs = append(initIDs, i)
		}
	}

	processIndex := func(index int) {
		if set.RowDecodeDone[index].Load() {
			return
		}
		result := Updateinfo_Singlethread([]rune(Consensus[index]), Maxhypo, EDmax, maxPenaltyBuckets, set, params, initIDs)
		if !result.Success {
			return
		} else {
			if len(result.Suspicious) > 0 && set.suspicious != nil {
				set.suspicious.Record(index, result.Suspicious)
			}
			set.RowDecodeDone[index].Store(true)
		}

	}

	var wg sync.WaitGroup
	wg.Add(workerCount)

	var next atomic.Int64
	for worker := 0; worker < workerCount; worker++ {
		go func() {
			defer wg.Done()
			for {
				index := int(next.Add(1) - 1)
				if index >= blocknum {
					return
				}
				processIndex(index)
			}
		}()
	}

	wg.Wait()
}
