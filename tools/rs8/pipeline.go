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

package rs8

// AddParityFlat applies RS-8 parity package-by-package and returns flattened bytes.
// Data is grouped in packages of (255-suppseq) data strands and suppseq parity strands.
func AddParityFlat(content []byte, bytesPerStrand, suppseq int) []byte {
	if suppseq <= 0 {
		out := make([]byte, len(content))
		copy(out, content)
		return out
	}
	if bytesPerStrand <= 0 {
		return nil
	}

	dataPerPack := 255 - suppseq
	blockNum := (len(content) + bytesPerStrand - 1) / bytesPerStrand
	if blockNum == 0 {
		return []byte{}
	}

	padded := make([]byte, blockNum*bytesPerStrand)
	copy(padded, content)

	pacNum := (blockNum + dataPerPack - 1) / dataPerPack
	out := make([]byte, 0, (blockNum+pacNum*suppseq)*bytesPerStrand)

	for i := 0; i < pacNum; i++ {
		strandsNum := dataPerPack
		if remain := blockNum - dataPerPack*i; remain < dataPerPack {
			strandsNum = remain
		}
		totalStrands := strandsNum + suppseq
		strands := make([][]byte, totalStrands)
		for j := 0; j < totalStrands; j++ {
			strands[j] = make([]byte, bytesPerStrand)
		}

		for j := 0; j < strandsNum; j++ {
			start := (dataPerPack*i + j) * bytesPerStrand
			copy(strands[j], padded[start:start+bytesPerStrand])
		}

		for kk := 0; kk < bytesPerStrand; kk++ {
			col := make([]byte, strandsNum)
			for jj := 0; jj < strandsNum; jj++ {
				col[jj] = strands[jj][kk]
			}
			encoded, _ := RSEncode(col, suppseq, EncodeOptions{Verbose: false})
			for jj := strandsNum; jj < totalStrands; jj++ {
				strands[jj][kk] = encoded[jj]
			}
		}

		out = append(out, FlattenStrands(strands)...)
	}

	return out
}

// RecoverPackageColumns performs per-column RS decode for one package.
// strands must contain all strand slots for that package (missing strands can be zero-filled).
func RecoverPackageColumns(strands [][]byte, erasures []int, suppseq int) ([][]byte, bool) {
	if len(strands) == 0 {
		return [][]byte{}, true
	}
	bytesPerStrand := len(strands[0])
	recovered := make([][]byte, len(strands))
	for i := range recovered {
		recovered[i] = make([]byte, bytesPerStrand)
	}

	for kk := 0; kk < bytesPerStrand; kk++ {
		col := make([]byte, len(strands))
		for jj := 0; jj < len(strands); jj++ {
			col[jj] = strands[jj][kk]
		}
		decoded, _, ok := RSDecode(col, suppseq, DecodeOptions{Erasures: erasures, Verbose: false})
		if !ok {
			return nil, false
		}
		for jj := 0; jj < len(strands); jj++ {
			recovered[jj][kk] = decoded[jj]
		}
	}

	return recovered, true
}

func FlattenStrands(strands [][]byte) []byte {
	size := 0
	for _, s := range strands {
		size += len(s)
	}
	out := make([]byte, 0, size)
	for _, s := range strands {
		out = append(out, s...)
	}
	return out
}
