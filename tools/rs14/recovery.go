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

func RecoverPackageFlat(flat []uint16, symbolsPerStrand int, erasures []int, suppseq int) ([]uint16, bool) {
	if symbolsPerStrand <= 0 {
		return nil, false
	}
	if len(flat)%symbolsPerStrand != 0 {
		return nil, false
	}
	strandsNum := len(flat) / symbolsPerStrand
	strands := make([][]uint16, strandsNum)
	for j := 0; j < strandsNum; j++ {
		strands[j] = make([]uint16, symbolsPerStrand)
		copy(strands[j], flat[j*symbolsPerStrand:(j+1)*symbolsPerStrand])
	}
	recovered, ok := RecoverPackageColumns(strands, erasures, suppseq)
	if !ok {
		return nil, false
	}
	return FlattenStrands(recovered), true
}

func RecoverPackagesFlat(symbols []uint16, symbolsPerStrand, suppseq, blockNum int, exist []bool, cutoff bool) ([]uint16, bool, []bool, int) {
	if suppseq <= 0 || symbolsPerStrand <= 0 || blockNum <= 0 {
		out := make([]uint16, len(symbols))
		copy(out, symbols)
		return out, false, nil, 0
	}

	out := make([]uint16, len(symbols))
	copy(out, symbols)

	maxPkg := MaxPackageNum()
	pacNum := (blockNum + maxPkg - 1) / maxPkg
	packageRecovered := make([]bool, pacNum)
	recoveredCount := 0
	allRecovered := true

	for i := 0; i < pacNum; i++ {
		strandsNum := maxPkg
		if blockNum-maxPkg*i < maxPkg {
			strandsNum = blockNum - maxPkg*i
		}
		erasures := make([]int, 0)
		for j := 0; j < strandsNum; j++ {
			bid := i*maxPkg + j
			if bid >= len(exist) || !exist[bid] {
				erasures = append(erasures, j)
			}
		}
		if len(erasures) > suppseq {
			allRecovered = false
			continue
		}

		startSym := i * maxPkg * symbolsPerStrand
		endSym := startSym + strandsNum*symbolsPerStrand
		recoveredFlat, ok := RecoverPackageFlat(symbols[startSym:endSym], symbolsPerStrand, erasures, suppseq)
		if !ok {
			allRecovered = false
			continue
		}

		writeSymbols := recoveredFlat
		if cutoff {
			dataStrands := strandsNum - suppseq
			if dataStrands < 0 {
				dataStrands = 0
			}
			writeSymbols = recoveredFlat[:dataStrands*symbolsPerStrand]
		}

		for j := 0; j < len(writeSymbols); j++ {
			strandID := j / symbolsPerStrand
			blockID := i*maxPkg + strandID
			if blockID < blockNum {
				out[startSym+j] = writeSymbols[j]
			}
		}
		packageRecovered[i] = true
		recoveredCount++
	}

	return out, allRecovered, packageRecovered, recoveredCount
}
