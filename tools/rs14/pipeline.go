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

package rs14

// AddParityFlat applies RS-14 parity package-by-package and returns flattened symbols.
func AddParityFlat(content []uint16, symbolsPerStrand, suppseq int) []uint16 {
	if suppseq <= 0 {
		out := make([]uint16, len(content))
		copy(out, content)
		return out
	}
	if symbolsPerStrand <= 0 {
		return nil
	}

	dataPerPack := MaxPackageNum() - suppseq
	blockNum := (len(content) + symbolsPerStrand - 1) / symbolsPerStrand
	if blockNum == 0 {
		return []uint16{}
	}

	padded := make([]uint16, blockNum*symbolsPerStrand)
	copy(padded, content)

	pacNum := (blockNum + dataPerPack - 1) / dataPerPack
	out := make([]uint16, 0, (blockNum+pacNum*suppseq)*symbolsPerStrand)

	for i := 0; i < pacNum; i++ {
		strandsNum := dataPerPack
		if remain := blockNum - dataPerPack*i; remain < dataPerPack {
			strandsNum = remain
		}
		totalStrands := strandsNum + suppseq
		strands := make([][]uint16, totalStrands)
		for j := 0; j < totalStrands; j++ {
			strands[j] = make([]uint16, symbolsPerStrand)
		}

		for j := 0; j < strandsNum; j++ {
			start := (dataPerPack*i + j) * symbolsPerStrand
			copy(strands[j], padded[start:start+symbolsPerStrand])
		}

		// Encoding one column is a sequential recurrence, so unlike decode the only parallelism
		// available is across columns. Workers touch disjoint kk indices of each strand.
		parallelFor(symbolsPerStrand, func(kk int) {
			col := make([]uint16, strandsNum)
			for jj := 0; jj < strandsNum; jj++ {
				col[jj] = strands[jj][kk]
			}
			encoded, _ := RSEncode(col, suppseq, EncodeOptions{Verbose: false})
			for jj := strandsNum; jj < totalStrands; jj++ {
				strands[jj][kk] = encoded[jj]
			}
		})
		out = append(out, FlattenStrands(strands)...)
	}
	return out
}

// RecoverPackageColumns performs per-column RS decode for one package. The columns run one after
// another; the parallelism lives inside each column's decode (see parallel.go).
func RecoverPackageColumns(strands [][]uint16, erasures []int, suppseq int) ([][]uint16, bool) {
	if len(strands) == 0 {
		return [][]uint16{}, true
	}
	symbolsPerStrand := len(strands[0])
	recovered := make([][]uint16, len(strands))
	for i := range recovered {
		recovered[i] = make([]uint16, symbolsPerStrand)
	}

	// Every column of a package has its gaps in the same strands, so the position half of the
	// correction - the errata locator and each gap's Forney denominator, both quadratic in the gap
	// count - is computed once here rather than once per column.
	codec := NewRSCodec(suppseq)
	plan := codec.newErasurePlan(len(strands), erasures)

	col := make([]uint16, len(strands))
	for kk := 0; kk < symbolsPerStrand; kk++ {
		for jj := 0; jj < len(strands); jj++ {
			col[jj] = strands[jj][kk]
		}
		_, decoded, _, err := codec.decode(col, erasures, false, plan)
		if err != nil {
			return nil, false
		}
		for jj := 0; jj < len(strands); jj++ {
			recovered[jj][kk] = decoded[jj]
		}
	}

	return recovered, true
}

func FlattenStrands(strands [][]uint16) []uint16 {
	size := 0
	for _, s := range strands {
		size += len(s)
	}
	out := make([]uint16, 0, size)
	for _, s := range strands {
		out = append(out, s...)
	}
	return out
}
