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

const HomopolymerLen = 3

var Exclude_motifs = []string{
	// *******************
	// "GTGCAC",
	// "TCTAGA",
	// "CTCGAG",
	// "GAAGAC",
	// "GGTCTC",
	// "GTCTTC",
	// "GAGACC",
	// "GATATC",
	// "GAATTC",
	// "AAGCTT",
	// "CCATGG",
	// "GCGGGC",
	// "CTGCAG",
	// "CAGCTG",
	// "GTCGAC",
	// "CCCGGG",
	// "TTTAAA",
	// *******************
}

var Exclude_long_motifs = []string{
	// *******************
	// "GCCNNNNNGGC",
	// "CCTNNNNNAGG",
	// *******************
}

func Existance(r rune, s []rune) bool {
	for i := 0; i < len(s); i++ {
		if r == s[i] {
			return true
		}
	}
	return false
}

func patternRuneAt(pattern int, idx int, pn int) rune {
	return Int2Nuc((pattern >> (2 * (pn - 1 - idx))) & 3)
}

// CheckMotifs returns nucleotide exclusions for homopolymer and configured motifs; pattern is the packed PreviousNuc-wide window (same encoding as Pattern2runes / hypothesis Pattern field).
func CheckMotifs(pattern int, params *Params) []rune {
	pn := params.PreviousNuc
	res := make([]rune, 0)
	if pn <= 0 {
		return res
	}
	if last, ok := CheckHomopolymerPattern(pattern, params); ok {
		res = append(res, last)
	}
	for i := 0; i < len(Exclude_motifs); i++ {
		fixed_motif_pre := len(Exclude_motifs[i]) - 1
		if fixed_motif_pre > pn {
			continue
		}
		from := pn - fixed_motif_pre
		match := true
		for j := 0; j < fixed_motif_pre; j++ {
			if rune(Exclude_motifs[i][j]) != patternRuneAt(pattern, from+j, pn) {
				match = false
				break
			}
		}
		if match {
			temp := []rune(Exclude_motifs[i])[fixed_motif_pre]
			if !Existance(temp, res) {
				res = append(res, temp)
			}
		}
	}

	for i := 0; i < len(Exclude_long_motifs); i++ {
		long_motif_pre := len(Exclude_long_motifs[i]) - 1
		motif := []rune(Exclude_long_motifs[i])
		match := true
		for j := 0; j < long_motif_pre; j++ {
			if motif[i] == 'N' {
				continue
			}
			if motif[i] != patternRuneAt(pattern, params.PreviousNuc-long_motif_pre+i, pn) {
				match = false
				break
			}
		}
		if match {
			temp := motif[long_motif_pre]
			if !Existance(temp, res) {
				res = append(res, temp)
			}
		}
	}

	return res
}

// CheckHomopolymerPattern reports whether the trailing HomopolymerLen bases of the packed window are identical.
// If ok is true, last is that repeated nucleotide (the same value CheckMotifs would append for homopolymer exclusion).
func CheckHomopolymerPattern(pattern int, params *Params) (last rune, ok bool) {
	// Extract the lowest HomopolymerLen nucleotides (2 bits each) from the pattern.
	// They are identical iff all 2-bit slots equal the lowest 2 bits.
	low := pattern & 0x3F // lowest 3 nucleotides = 6 bits
	nuc := low & 3
	// Build expected value: nuc repeated 3 times
	expected := nuc | (nuc << 2) | (nuc << 4)
	if low == expected {
		return Int2Nuc(nuc), true
	}
	return 0, false
}
