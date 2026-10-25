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

// TryToRecoverSinglePackage attempts to recover one package if erasure count is in recoverable range.
// Returns: (all_recovered_blocks_in_package_order, erasures, success).
func TryToRecoverSinglePackageSmallArchive(set *IDtobeDecodeSmallArchive, pkgIdx int, params *Params) ([]Block, []int, bool) {
	suppseq := params.Suppseq
	maxPkg := maxPackageNumByParams(params)
	strandsNum := maxPkg
	if set.MaxID-maxPkg*pkgIdx < maxPkg {
		strandsNum = set.MaxID - maxPkg*pkgIdx
	}

	start := pkgIdx * maxPkg
	erasures := make([]int, 0)
	for i := start; i < start+strandsNum; i++ {
		if !set.ExistBlocks[i].IsDecoded.Load() {
			erasures = append(erasures, i-start)
		}
	}
	if len(erasures) > suppseq {
		return nil, nil, false
	}

	blocks := make([]Block, 0, strandsNum)
	for i := start; i < start+strandsNum; i++ {
		if set.ExistBlocks[i].IsDecoded.Load() {
			b := set.ReadDataBlock(i)
			b.BlockID -= start
			blocks = append(blocks, b)
		}
	}

	bits := BlocksintoBitsSmallArchive(blocks, strandsNum, params)
	recoveredBits, ok := recoverPackageBitsByParams(bits, params.PayloadLen, erasures, suppseq, params)
	if !ok {
		return nil, nil, false
	}

	recoveredBlocks := make([]Block, 0, strandsNum)
	for j := 0; j < strandsNum; j++ {
		blockID := start + j
		if blockID >= set.MaxID {
			continue
		}
		startBit := j * params.PayloadLen
		endBit := startBit + params.PayloadLen
		blockBits := recoveredBits[startBit:endBit]

		block := Block{BlockID: blockID}
		block.Payload = make([]int, len(params.PayloadLenSet))
		sum := 0
		for k := 0; k < len(params.PayloadLenSet); k++ {
			block.Payload[k] = PackBitsToInt(blockBits[sum : sum+params.PayloadLenSet[k]])
			sum += params.PayloadLenSet[k]
		}
		block.Hash = make([]int, len(params.HashLenSet))
		block.Hash[0] = Hash0Payload(blockID, block.Payload, params)
		for k := 1; k < len(params.HashLenSet); k++ {
			if params.HashLenSet[k] == 0 {
				continue
			}
			block.Hash[k] = HashIndex(blockID, block.Payload, k, params)
		}
		recoveredBlocks = append(recoveredBlocks, block)
	}

	return recoveredBlocks, erasures, true
}

// TryToRecoverDataviaRSCode recovers missing blocks with configured RS implementation.
// Returns: (recovered_blocks, all_packages_recovered, package_recovery_status)
func TryToRecoverDataviaRSCode(blocks []Block, blocknum int, params *Params, cutoff bool) ([]Block, bool, []bool) {
	suppseq := params.Suppseq
	maxPkg := maxPackageNumByParams(params)
	exist := make([]bool, blocknum)
	existCount := 0
	for i := 0; i < len(blocks); i++ {
		if blocks[i].BlockID > -1 && blocks[i].BlockID < blocknum {
			exist[blocks[i].BlockID] = true
			existCount++
		}
	}

	if existCount >= blocknum {
		return blocks, true, nil
	}

	bits := BlocksintoBitsSmallArchive(blocks, blocknum, params)
	recoveredBits, allRecovered, packageRecovered, recoveredCount := recoverPackagesBitsByParams(
		bits, params.PayloadLen, suppseq, blocknum, exist, cutoff, params,
	)

	if recoveredCount > 0 {
		newBlocks := BitsintoBlocksSmallArchive(recoveredBits, params)
		if allRecovered {
			return newBlocks, true, packageRecovered
		}

		for i := 0; i < len(newBlocks); i++ {
			blockID := newBlocks[i].BlockID
			if blockID >= 0 && !exist[blockID] {
				pkgIdx := blockID / maxPkg
				if pkgIdx < len(packageRecovered) && !packageRecovered[pkgIdx] {
					newBlocks[i].BlockID = -1
				}
			}
		}

		validBlocks := make([]Block, 0, len(newBlocks))
		for _, b := range newBlocks {
			if b.BlockID >= 0 {
				validBlocks = append(validBlocks, b)
			}
		}
		return validBlocks, recoveredCount > 0, packageRecovered
	}
	return blocks, false, nil
}
