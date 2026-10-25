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
	"sync"
	"sync/atomic"
)

type IDtobeDecode struct {
	blocks     blockStore
	MaxID      int
	rowDone    *rowBitset
	params     *Params
	sink       *blockPartAppender
	suspicious *SuspiciousSet
	// rowDecodedID[row] is the global address a read decoded to (-1 = not decoded); nil disables recording.
	rowDecodedID []int32
}

func (set *IDtobeDecode) CollectsSuspicious() bool {
	return set != nil && set.suspicious != nil
}

func (set *IDtobeDecode) initRows(rowCount int, rowDone []bool) {
	rl := rowCount
	if rl <= 0 {
		rl = set.MaxID
	}
	set.rowDone = newRowBitset(rl)
	set.rowDone.applyBools(rowDone)
}

func (set *IDtobeDecode) RowDone(i int) bool {
	return set.rowDone.get(i)
}

func (set *IDtobeDecode) SetRowDone(i int, v bool) {
	set.rowDone.set(i, v)
}

func (set *IDtobeDecode) RowCount() int {
	return set.rowDone.len()
}

func (set *IDtobeDecode) Init(maxid int, rowCount int, params *Params) {
	set.MaxID = maxid
	set.params = params
	set.sink = nil
	set.blocks = newBlockStore(maxid, params)
	set.initRows(rowCount, nil)
}

func (set *IDtobeDecode) InitDiskBacked(maxid int, rowCount int, params *Params, dataDir string) error {
	set.MaxID = maxid
	set.params = params
	set.blocks = newBlockStoreFlagsOnly(maxid, params)
	set.initRows(rowCount, nil)
	app, err := openBlockPartAppender(dataDir, blockPartCap(params), payloadStride(params))
	if err != nil {
		return err
	}
	set.sink = app
	return applyAppendPartFlags(set, dataDir)
}

func (set *IDtobeDecode) FlushBlockParts() error {
	if set == nil || set.sink == nil {
		return nil
	}
	return set.sink.flushAndManifest(set.MaxID)
}

func (set *IDtobeDecode) CloseBlockParts() error {
	if set == nil || set.sink == nil {
		return nil
	}
	_ = set.sink.flushAndManifest(set.MaxID)
	err := set.sink.close()
	set.sink = nil
	return err
}

func (set *IDtobeDecode) InitWithBlocks(maxid int, blocks []Block, rowCount int, rowDone []bool, params *Params) {
	set.MaxID = maxid
	set.params = params
	set.blocks = newBlockStore(maxid, params)
	for _, b := range blocks {
		c := CompressBlock(b, params)
		set.blocks.put(c.BlockID, c.PayloadWords, true)
	}
	set.initRows(rowCount, rowDone)
}

func (set *IDtobeDecode) InitWithCompressedBlocks(maxid int, blocks []CompressedBlock, rowCount int, rowDone []bool, params *Params) {
	set.MaxID = maxid
	set.params = params
	set.blocks = newBlockStore(maxid, params)
	for _, b := range blocks {
		set.blocks.put(b.BlockID, b.PayloadWords, true)
	}
	set.initRows(rowCount, rowDone)
}

func (set *IDtobeDecode) BlockDecoded(id int) bool {
	return set.blocks.decoded(id)
}

func (set *IDtobeDecode) CompressedBlock(id int) (CompressedBlock, bool) {
	return set.blocks.block(id)
}

func (set *IDtobeDecode) ClearDecodedBlocks() {
	set.blocks.clearAll()
}

func (set *IDtobeDecode) commitBlock(b CompressedBlock, overwrite bool) {
	if !overwrite && set.blocks.decoded(b.BlockID) {
		return
	}
	if set.sink != nil {
		_ = set.sink.append(b)
	}
	set.blocks.put(b.BlockID, b.PayloadWords, overwrite)
}

func (set *IDtobeDecode) UpdateDataBlock(b Block) {
	set.commitBlock(CompressBlock(b, set.params), false)
}

func (set *IDtobeDecode) OverwriteDataBlock(b Block) {
	set.commitBlock(CompressBlock(b, set.params), true)
}

func (set *IDtobeDecode) UpdateCompressedDataBlock(b CompressedBlock) {
	set.commitBlock(b, false)
}

func (set *IDtobeDecode) OverwriteCompressedDataBlock(b CompressedBlock) {
	set.commitBlock(b, true)
}

func (set *IDtobeDecode) RowDecodeDoneBools() []bool {
	n := set.RowCount()
	if n == 0 {
		return nil
	}
	out := make([]bool, n)
	for i := 0; i < n; i++ {
		out[i] = set.rowDone.get(i)
	}
	return out
}

func (set *IDtobeDecode) Analysis() {
	fmt.Println(set.blocks.decodedCount(set.MaxID), "in set have been decoded!")
}

func countDecodedBlocks(set *IDtobeDecode, blocknum int) int {
	n := blocknum
	if set.MaxID < n {
		n = set.MaxID
	}
	return set.blocks.decodedCount(n)
}

func (set *IDtobeDecode) PackageErasureCount(pkgIdx int, maxPkg int) int {
	start := pkgIdx * maxPkg
	end := start + maxPkg
	if end > set.MaxID {
		end = set.MaxID
	}
	missing := 0
	for i := start; i < end; i++ {
		if !set.BlockDecoded(i) {
			missing++
		}
	}
	return missing
}

func decodeCore(consensus []rune, Maxhypo int, EDmax int, maxPenaltyBuckets int, set *IDtobeDecode, params *Params, rootHypos any) DecodeResult {
	d, ok := registeredDecoders[params.DecodeFunction]
	if !ok {
		panic(linkErr("default", params))
	}
	return d.decode(consensus, Maxhypo, EDmax, maxPenaltyBuckets, set, params, rootHypos)
}

func Decode_Parallel(Consensus []string, Maxhypo int, threads int, EDmax int, maxPenaltyBuckets int, set *IDtobeDecode, params *Params) {
	Decode_ParallelWithOffset(Consensus, 0, Maxhypo, threads, EDmax, maxPenaltyBuckets, set, params)
}

func Decode_ParallelWithOffset(Consensus []string, rowOffset int, Maxhypo int, threads int, EDmax int, maxPenaltyBuckets int, set *IDtobeDecode, params *Params) {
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

	initLocalIDs := make([]int, 1<<params.AddrLowBits)
	for i := range initLocalIDs {
		initLocalIDs[i] = i
	}
	rootHypoTemplate := GenRootHypos(initLocalIDs, params)

	processIndex := func(index int) {
		globalRow := rowOffset + index
		if globalRow < 0 || globalRow >= set.RowCount() {
			return
		}
		if set.RowDone(globalRow) {
			return
		}
		result := decodeCore([]rune(Consensus[index]), Maxhypo, EDmax, maxPenaltyBuckets, set, params, rootHypoTemplate)
		if result.Success {
			if len(result.Suspicious) > 0 && set.suspicious != nil {
				set.suspicious.Record(globalRow, result.Suspicious)
			}
			set.SetRowDone(globalRow, true)
			if set.rowDecodedID != nil {
				set.rowDecodedID[globalRow] = int32(result.Address)
			}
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
