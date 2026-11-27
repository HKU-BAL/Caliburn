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

func (set *IDtobeDecode) BlockDecoded(id int) bool {
	return set.blocks.decoded(id)
}

func (set *IDtobeDecode) CompressedBlock(id int) (CompressedBlock, bool) {
	return set.blocks.block(id)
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

func (set *IDtobeDecode) UpdateCompressedDataBlock(b CompressedBlock) {
	set.commitBlock(b, false)
}

func (set *IDtobeDecode) OverwriteCompressedDataBlock(b CompressedBlock) {
	set.commitBlock(b, true)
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

func decodeCore(consensus []rune, hmax int, EDmax int, maxPenaltyBuckets int, set *IDtobeDecode, params *Params, rootHypos any) DecodeResult {
	d, ok := registeredDecoders[params.DecodeFunction]
	if !ok {
		panic(linkErr("default", params))
	}
	return d.decode(consensus, hmax, EDmax, maxPenaltyBuckets, set, params, rootHypos)
}

func Decode_Parallel(Consensus []string, hmax int, threads int, EDmax int, maxPenaltyBuckets int, set *IDtobeDecode, params *Params) {
	Decode_ParallelWithOffset(Consensus, 0, hmax, threads, EDmax, maxPenaltyBuckets, set, params)
}

func Decode_ParallelWithOffset(Consensus []string, rowOffset int, hmax int, threads int, EDmax int, maxPenaltyBuckets int, set *IDtobeDecode, params *Params) {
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
		result := decodeCore([]rune(Consensus[index]), hmax, EDmax, maxPenaltyBuckets, set, params, rootHypoTemplate)
		if result.Success {
			if len(result.Suspicious) > 0 && set.suspicious != nil {
				set.suspicious.Record(globalRow, result.Suspicious)
			}
			set.SetRowDone(globalRow, true)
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
