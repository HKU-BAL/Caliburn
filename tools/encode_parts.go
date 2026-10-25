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
	"io"
	"os"
)

// encodePartJob is one encode output part. Block IDs are assigned at plan time
// so workers can encode parts concurrently without coordinating on blockBase.
type encodePartJob struct {
	offset         int64
	nbytes         int
	partIdx        int
	blockBase      int
	expectedBlocks int
	limitBlocks    int // >0 truncates after BitsintoBlocks (maximumseq)
}

// predictBlockCount is the strand count EncodeFile would emit for a raw input
// chunk of nbytes: Bytes2Bits, optional package RS, then ceil(bits / dataPayloadLen).
func predictBlockCount(nbytes int, params *Params) int {
	if nbytes <= 0 || params == nil {
		return 0
	}
	dataPayloadLen := params.PayloadLen - params.AddrHighBits
	if dataPayloadLen <= 0 {
		return 0
	}
	if params.Suppseq <= 0 {
		return (nbytes*8 + dataPayloadLen - 1) / dataPayloadLen
	}
	dataPerPack := params.MaxpackageNum - params.Suppseq
	if dataPerPack <= 0 {
		return 0
	}
	switch normalizeRSCode(params.RSCode) {
	case "rs-14":
		symbolsLen := (nbytes*8 + rs14CodeLen - 1) / rs14CodeLen
		sps := symbolsPerStrandByBits(dataPayloadLen, params, "predictBlockCount")
		blockNum := (symbolsLen + sps - 1) / sps
		if blockNum == 0 {
			return 0
		}
		pacNum := (blockNum + dataPerPack - 1) / dataPerPack
		return blockNum + pacNum*params.Suppseq
	case "rs-8":
		bps := symbolsPerStrandByBits(dataPayloadLen, params, "predictBlockCount")
		blockNum := (nbytes + bps - 1) / bps
		if blockNum == 0 {
			return 0
		}
		pacNum := (blockNum + dataPerPack - 1) / dataPerPack
		return blockNum + pacNum*params.Suppseq
	default:
		return 0
	}
}

// StrandCountsForEncode estimates the data-strand and total-strand counts Encode will emit.
// Small Archive RS-encodes the whole file. Normal mode RS-encodes each batch separately, then
// counts data strands from the combined total the same way EncodeFile does.
func StrandCountsForEncode(fileBytes int, params *Params) (data, total int) {
	if fileBytes <= 0 || params == nil {
		return 0, 0
	}
	if params.Mode == ModeSmallArchive {
		total = predictBlockCount(fileBytes, params)
	} else {
		chunk := params.BatchMaxDataBytes
		if chunk <= 0 {
			chunk = 1 << 20
		}
		remaining := fileBytes
		for remaining > 0 {
			n := chunk
			if n > remaining {
				n = remaining
			}
			total += predictBlockCount(n, params)
			remaining -= n
		}
	}
	return DataStrandsFromTotal(total, params), total
}

// DataStrandsFromTotal removes RS parity strands counted by package from a total strand count.
func DataStrandsFromTotal(total int, params *Params) int {
	if total <= 0 || params == nil || params.Suppseq <= 0 {
		if total < 0 {
			return 0
		}
		return total
	}
	data := total - params.Suppseq*PkgCountFromBlockNumByParams(total, params)
	if data < 0 {
		return 0
	}
	return data
}

// NetDensity is raw density times data strands over total strands.
func NetDensity(rawDensity float64, dataStrands, totalStrands int) float64 {
	if totalStrands <= 0 {
		return 0
	}
	return rawDensity * float64(dataStrands) / float64(totalStrands)
}

func planEncodeParts(fileBytes, chunkBytes, maximumseq int, params *Params) []encodePartJob {
	if fileBytes <= 0 || chunkBytes <= 0 {
		return nil
	}
	var jobs []encodePartJob
	offset := int64(0)
	blockBase := 0
	partIdx := 0
	remaining := fileBytes
	for remaining > 0 {
		n := chunkBytes
		if n > remaining {
			n = remaining
		}
		nBlocks := predictBlockCount(n, params)
		limit := 0
		if maximumseq > 0 {
			if blockBase >= maximumseq {
				break
			}
			if blockBase+nBlocks > maximumseq {
				limit = maximumseq - blockBase
				nBlocks = limit
			}
		}
		if nBlocks > 0 {
			jobs = append(jobs, encodePartJob{
				offset:         offset,
				nbytes:         n,
				partIdx:        partIdx,
				blockBase:      blockBase,
				expectedBlocks: nBlocks,
				limitBlocks:    limit,
			})
			blockBase += nBlocks
			partIdx++
		}
		offset += int64(n)
		remaining -= n
	}
	return jobs
}

func encodeOnePart(in *os.File, job encodePartJob, partPath string, params *Params) (int, error) {
	buf := make([]byte, job.nbytes)
	n, err := in.ReadAt(buf, job.offset)
	if n != job.nbytes {
		if err != nil && err != io.EOF {
			return 0, fmt.Errorf("read encode part %d: %w", job.partIdx, err)
		}
		return 0, fmt.Errorf("short read encode part %d: got %d want %d", job.partIdx, n, job.nbytes)
	}
	dataPayloadLen := params.PayloadLen - params.AddrHighBits
	bits := Bytes2Bits(buf)
	if params.Suppseq > 0 {
		bits = addParityBitsByParams(bits, dataPayloadLen, params.Suppseq, params)
	}
	blocks := BitsintoBlocksWithBase(bits, params, job.blockBase)
	if job.limitBlocks > 0 && len(blocks) > job.limitBlocks {
		blocks = blocks[:job.limitBlocks]
	}
	if len(blocks) != job.expectedBlocks {
		return 0, fmt.Errorf("encode part %d: got %d blocks, planned %d", job.partIdx, len(blocks), job.expectedBlocks)
	}
	if len(blocks) == 0 {
		return 0, nil
	}
	// Part-level parallelism: one worker owns the whole part, including Block2DNA.
	seqs := Encode(blocks, params, 1)
	GenFastaRaw(seqs, partPath)
	return len(seqs), nil
}
