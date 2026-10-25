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

// RecoverPackageFlat decodes one package represented as flat bytes.
// flat must be strandsNum*bytesPerStrand bytes in row-major strand order.
func RecoverPackageFlat(flat []byte, bytesPerStrand int, erasures []int, suppseq int) ([]byte, bool) {
	if bytesPerStrand <= 0 {
		return nil, false
	}
	if len(flat)%bytesPerStrand != 0 {
		return nil, false
	}
	strandsNum := len(flat) / bytesPerStrand
	strands := make([][]byte, strandsNum)
	for j := 0; j < strandsNum; j++ {
		strands[j] = make([]byte, bytesPerStrand)
		copy(strands[j], flat[j*bytesPerStrand:(j+1)*bytesPerStrand])
	}
	recovered, ok := RecoverPackageColumns(strands, erasures, suppseq)
	if !ok {
		return nil, false
	}
	return FlattenStrands(recovered), true
}

// RecoverPackagesFlat performs package-wise RS recovery over all blocks.
// It returns merged bytes, whether all packages succeeded, per-package success, and count of recovered packages.
func RecoverPackagesFlat(bytes []byte, bytesPerStrand, suppseq, blockNum int, exist []bool, cutoff bool) ([]byte, bool, []bool, int) {
	if suppseq <= 0 || bytesPerStrand <= 0 || blockNum <= 0 {
		out := make([]byte, len(bytes))
		copy(out, bytes)
		return out, false, nil, 0
	}

	out := make([]byte, len(bytes))
	copy(out, bytes)

	pacNum := (blockNum + 255 - 1) / 255
	packageRecovered := make([]bool, pacNum)
	recoveredCount := 0
	allRecovered := true

	for i := 0; i < pacNum; i++ {
		strandsNum := 255
		if blockNum-255*i < 255 {
			strandsNum = blockNum - 255*i
		}
		erasures := make([]int, 0)
		for j := 0; j < strandsNum; j++ {
			bid := i*255 + j
			if bid >= len(exist) || !exist[bid] {
				erasures = append(erasures, j)
			}
		}
		if len(erasures) > suppseq {
			allRecovered = false
			continue
		}

		startByte := i * 255 * bytesPerStrand
		endByte := startByte + strandsNum*bytesPerStrand
		recoveredFlat, ok := RecoverPackageFlat(bytes[startByte:endByte], bytesPerStrand, erasures, suppseq)
		if !ok {
			allRecovered = false
			continue
		}

		writeBytes := recoveredFlat
		if cutoff {
			dataStrands := strandsNum - suppseq
			if dataStrands < 0 {
				dataStrands = 0
			}
			writeBytes = recoveredFlat[:dataStrands*bytesPerStrand]
		}

		for j := 0; j < len(writeBytes); j++ {
			strandID := j / bytesPerStrand
			blockID := i*255 + strandID
			if blockID < blockNum {
				out[startByte+j] = writeBytes[j]
			}
		}
		packageRecovered[i] = true
		recoveredCount++
	}

	return out, allRecovered, packageRecovered, recoveredCount
}
