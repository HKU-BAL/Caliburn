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

// Package word3_dedup3 is the default-mode strand decoder for payload geometries that need
// three 64-bit payload words and fit a three-word dedup key, i.e. tools.DecodeVariant "word3dedup3"
// (96 <= PayloadLen <= 159). See tools.DecodeVariants for the full variant table.
package word3_dedup3

import "Caliburn/tools"

const (
	payloadWords = 3
	dedupWords   = 3
)

// Hypothesis is one search state.
//
// Bits stores only the payload (data) bits decided so far, packed MSB-first: data bit j lives in
// Bits[j/64] at physical position 63-(j&63). Hash positions are not stored at all - the encoder
// derives every hash bit from the payload, the local strand id and the strand position, so keeping
// them out of Bits (and out of the dedup key) loses no information. Un-consumed hash bits sit in
// Info2's tempHash field until they are compared against the consensus.
//
// Info1 packs gc(8) | depth(9) | index(9) | strandID(15) | penalty(8) | parentMove(2) |
// pendingHash(6) | indelCount(4); Info2 packs tempHash(36) | pattern.
type Hypothesis struct {
	Info1 int
	Info2 uint64
	Bits  [payloadWords]uint64
}

type HypoSet struct {
	hypos     []Hypothesis
	valid_num int
}

// AddchildSlots holds up to five child hypotheses from Addchild (X1,X2,D1,D2,I).
// Has* reports which slots this call filled.
type AddchildSlots struct {
	X1, X2, D1, D2, I                Hypothesis
	HasX1, HasX2, HasD1, HasD2, HasI bool
	Finished                         bool
}

func (hypo *Hypothesis) Pattern(params *tools.Params) int {
	return int((hypo.Info2 >> uint(params.Info2PatternRightshift)) & params.Info2PatternMask)
}

func (hypo *Hypothesis) setPattern(pattern int, params *tools.Params) {
	hypo.Info2 = (hypo.Info2 & params.TempHashMask) | ((uint64(pattern) & params.Info2PatternMask) << uint(params.Info2PatternRightshift))
}

func (hypo *Hypothesis) tempHash(params *tools.Params) uint64 {
	return hypo.Info2 & params.TempHashMask
}

func (hypo *Hypothesis) setTempHash(tempHash uint64, params *tools.Params) {
	hypo.Info2 = (hypo.Info2 & ^params.TempHashMask) | (tempHash & params.TempHashMask)
}

func (hypo *Hypothesis) GC(params *tools.Params) int {
	return (hypo.Info1 >> params.GCrightshift) & tools.Uint8Mask
}

func (hypo *Hypothesis) Depth(params *tools.Params) int {
	return (hypo.Info1 >> params.Depthrightshift) & tools.Uint9Mask
}

func (hypo *Hypothesis) Index(params *tools.Params) int {
	return (hypo.Info1 >> params.Indexrightshift) & tools.Uint9Mask
}

func (hypo *Hypothesis) GenStrandID_Local(params *tools.Params) int {
	return (hypo.Info1 >> params.Addressrightshift) & tools.Uint15Mask
}

func (hypo *Hypothesis) GenStrandID_Global(params *tools.Params) int {
	localID := hypo.GenStrandID_Local(params)
	if params.AddrHighBits == 0 {
		return localID
	}
	addrHigh := hypo.extractAddrHigh(params)
	return (addrHigh << params.AddrLowBits) | localID
}

// extractAddrHigh rebuilds the address high bits that ride in the MSB side of payload segments.
// Reading it is only meaningful once depth >= params.GlobalAddressDepth, the point where every
// chunk it touches has been written.
func (hypo *Hypothesis) extractAddrHigh(params *tools.Params) int {
	if params.AddrHighBits == 0 {
		return 0
	}
	addr := 0
	for j := 0; j < len(params.PayloadLenSet); j++ {
		w := 0
		if j < len(params.AddrHighSegWidth) {
			w = params.AddrHighSegWidth[j]
		}
		if w <= 0 {
			continue
		}
		L := params.PayloadLenSet[j]
		full := hypo.GenPayloadIndex(j, params)
		part := tools.PayloadDataMSBChunk(full, L, w)
		shift := 0
		if j < len(params.AddrHighSegRightShift) {
			shift = params.AddrHighSegRightShift[j]
		}
		addr |= part << uint(shift)
	}
	return addr
}

func (hypo *Hypothesis) Penalty(params *tools.Params) int {
	return (hypo.Info1 >> params.Penaltyrightshift) & tools.Uint8Mask
}

func (hypo *Hypothesis) ParentMove(params *tools.Params) int {
	return (hypo.Info1 >> params.ParentMoveRightshift) & tools.Uint2Mask
}

func (hypo *Hypothesis) PendingHashBits(params *tools.Params) int {
	return (hypo.Info1 >> params.PendingHashRightshift) & params.PendingHashMask
}

func (hypo *Hypothesis) IndelCount(params *tools.Params) int {
	return (hypo.Info1 >> params.IndelCountRightshift) & params.IndelCountMask
}

func allowIndelChild(indelCount int, params *tools.Params) bool {
	return params.MaxIndel < 0 || indelCount < params.MaxIndel
}

func (hypo *Hypothesis) BuildInfo(pattern, gc, depth, index, strandID, penalty, parentMove, pendingHashBits int, indelCount int, params *tools.Params) int {
	hypo.setPattern(pattern, params)
	res := 0
	res |= (gc & tools.Uint8Mask) << params.GCrightshift
	res |= (depth & tools.Uint9Mask) << params.Depthrightshift
	res |= (index & tools.Uint9Mask) << params.Indexrightshift
	res |= (strandID & tools.Uint15Mask) << params.Addressrightshift
	res |= (penalty & tools.Uint8Mask) << params.Penaltyrightshift
	res |= (parentMove & tools.Uint2Mask) << params.ParentMoveRightshift
	res |= (pendingHashBits & params.PendingHashMask) << params.PendingHashRightshift
	res |= (indelCount & params.IndelCountMask) << params.IndelCountRightshift
	return res
}

// hypoMeta packs the non-path part of the dedup key into tools.HypothesisMetaBits low bits.
func hypoMeta(info int, params *tools.Params) uint64 {
	index := (info >> params.Indexrightshift) & tools.Uint9Mask
	depth := (info >> params.Depthrightshift) & tools.Uint9Mask
	strandID := (info >> params.Addressrightshift) & tools.Uint15Mask
	return (uint64(depth) << 24) | (uint64(strandID) << 9) | uint64(index)
}

func (hypo *Hypothesis) buildDedupKey(params *tools.Params) hypoDedupKey {
	return hypoDedupKey{K0: hypo.Bits[0], K1: hypo.Bits[1], K2: hypo.Bits[2] | hypoMeta(hypo.Info1, params)}
}

// setDataBit records one payload bit. Each data index is written at most once along a path (depth
// only ever advances past a data position once), so OR-ing into zeroed Bits is enough.
func (hypo *Hypothesis) setDataBit(bit int, dataIndex int) {
	hypo.Bits[dataIndex>>6] |= uint64(bit) << uint(63-(dataIndex&63))
}

func (hypo *Hypothesis) GenPayloadIndex(payloadindex int, params *tools.Params) int {
	wordBase := params.SegDataStart[payloadindex] >> 6
	return tools.ApplyLogicalExtractMulti(hypo.Bits[:], wordBase, params.SegPayloadExtractMask[payloadindex], params.SegPayloadExtractMove[payloadindex])
}

func (hypo *Hypothesis) GenPayload(params *tools.Params) []int {
	res := make([]int, len(params.PayloadLenSet))
	for i := range res {
		res[i] = hypo.GenPayloadIndex(i, params)
	}
	return res
}

// getPrewriteHashBits returns the hash segment that starts at this depth, if any. The bits are
// forced from here on: the hypothesis stops branching and replays them one per depth step.
func getPrewriteHashBits(hypo *Hypothesis, depth int, localID int, terminalDepth int, params *tools.Params) (tempHash uint64, pendingBits int, ok bool) {
	for k := 1; k < len(params.SegHashStart); k++ {
		if depth == params.SegHashStart[k] && params.HashLenSet[k] > 0 {
			return uint64(tools.HashFromBits(hypo.Bits[:], localID, k, params)), params.HashLenSet[k], true
		}
	}
	if terminalDepth == params.MaxDepth && depth == params.PayloadDepth {
		return uint64(tools.HashFromBits(hypo.Bits[:], localID, 0, params)), params.HashLenSet[0], true
	}
	return 0, 0, false
}

func GenRootHypo(localID int, params *tools.Params) Hypothesis {
	var hypo Hypothesis
	pattern := tools.Runes2Pattern([]rune(tools.InitPattern(params.PreviousNuc)), params)
	// index starts at the Uint9Mask sentinel: "before consensus position 0".
	hypo.Info1 = hypo.BuildInfo(pattern, 0, 0, tools.Uint9Mask, localID, 0, 0, 0, 0, params)
	return hypo
}

// Addchild expands one hypothesis by one strand position. terminalDepth must be params.MaxDepth
// (DecodeCore checks this): getPrewriteHashBits relies on it to arm the final Hash_0 segment, and
// without that the decoder would treat Hash_0 positions as free payload bits and write past Bits.
func (hypo *Hypothesis) Addchild(DataC []rune, set *tools.IDtobeDecode, EDmax int, terminalDepth int, params *tools.Params, out *AddchildSlots) {
	*out = AddchildSlots{}
	depth := hypo.Depth(params)
	if depth >= terminalDepth {
		out.X1 = *hypo
		out.HasX1 = true
		out.Finished = true
		return
	}

	pattern := hypo.Pattern(params)
	gc := hypo.GC(params)
	index := hypo.Index(params)
	localID := hypo.GenStrandID_Local(params)
	penalty := hypo.Penalty(params)
	parentMove := hypo.ParentMove(params)
	pending := hypo.PendingHashBits(params)
	indelCount := hypo.IndelCount(params)
	allowIndel := allowIndelChild(indelCount, params)

	current := *hypo
	if pending == 0 {
		if th, nPending, ok := getPrewriteHashBits(hypo, depth, localID, terminalDepth, params); ok {
			current.setTempHash(th, params)
			pending = nPending
			current.Info1 = current.BuildInfo(pattern, gc, depth, index, localID, penalty, parentMove, pending, indelCount, params)
		}
	}

	pairStart := tools.PairNucStart3(hypo.Bits[0], hypo.Bits[1], hypo.Bits[2], uint64(hypo.Info1)&tools.PairSyncInfoMask, params.DataBitsBefore[depth])
	c1, c2 := tools.GenNextC(gc, depth, pattern, pairStart, params)

	// pending > 0 means this strand position carries a hash bit: the selector comes from tempHash
	// instead of branching, and nothing is written to Bits.
	if pending > 0 {
		tempHash := current.tempHash(params)
		sel := int(tempHash & 1)
		nextTemp := tempHash >> 1
		var thisFromSel rune
		if sel == 0 {
			thisFromSel = c1
		} else {
			thisFromSel = c2
		}

		newDepth := depth + 1
		newPattern := ((pattern << 2) + tools.Nuc2Int(thisFromSel)) & params.PatternMask
		newGC := gc
		if thisFromSel == 'C' || thisFromSel == 'G' {
			newGC++
		}
		isTerminal := terminalDepth == params.MaxDepth && newDepth == terminalDepth

		if index != len(DataC)-1 {
			var childX Hypothesis
			x_index := (index + 1) & tools.Uint9Mask
			x_penalty := penalty
			if thisFromSel != DataC[x_index] {
				x_penalty++
			}
			if isTerminal {
				x_penalty += len(DataC) - 1 - x_index
				x_index = len(DataC) - 1
			}
			x_parentMove := 0
			if thisFromSel != DataC[x_index] {
				x_parentMove = 1
			}
			if !(x_parentMove == 1 && (parentMove == 2 || parentMove == 3)) && x_penalty <= EDmax {
				childX.Bits = current.Bits
				childX.Info2 = current.Info2
				childX.setTempHash(nextTemp, params)
				childX.Info1 = childX.BuildInfo(newPattern, newGC, newDepth, x_index, localID, x_penalty, x_parentMove, pending-1, indelCount, params)
				out.X1 = childX
				out.HasX1 = true
			}
		}

		if allowIndel && parentMove != 3 && penalty < EDmax {
			var childD Hypothesis
			d_index := index
			d_penalty := penalty + 1
			if isTerminal {
				d_penalty += len(DataC) - 1 - d_index
				d_index = len(DataC) - 1
			}
			if d_penalty <= EDmax {
				childD.Bits = current.Bits
				childD.Info2 = current.Info2
				childD.setTempHash(nextTemp, params)
				childD.Info1 = childD.BuildInfo(newPattern, newGC, newDepth, d_index, localID, d_penalty, 2, pending-1, indelCount+1, params)
				out.D1 = childD
				out.HasD1 = true
			}
		}

		if allowIndel && index != len(DataC)-1 && parentMove != 2 && penalty < EDmax {
			var insH Hypothesis
			insH.Bits = current.Bits
			insH.Info2 = current.Info2
			i_index := index + 1
			i_penalty := penalty + 1
			insH.Info1 = insH.BuildInfo(pattern, gc, depth, i_index, localID, i_penalty, 3, pending, indelCount+1, params)
			out.I = insH
			out.HasI = true
		}

		return
	}

	// pending == 0: a free payload bit, so both selector values branch.
	newDepth := depth + 1
	dataIndex := params.DataBitsBefore[depth]
	isTerminal := terminalDepth == params.MaxDepth && newDepth == terminalDepth

	pat1 := ((pattern << 2) + tools.Nuc2Int(c1)) & params.PatternMask
	pat2 := ((pattern << 2) + tools.Nuc2Int(c2)) & params.PatternMask
	gc1 := gc
	if c1 == 'C' || c1 == 'G' {
		gc1++
	}
	gc2 := gc
	if c2 == 'C' || c2 == 'G' {
		gc2++
	}

	if index != len(DataC)-1 {
		dataAtNext := DataC[(index+1)&tools.Uint9Mask]
		for i := 0; i < 2; i++ {
			var ThisC rune
			var xPat, xGC int
			if i == 0 {
				ThisC = c1
				xPat = pat1
				xGC = gc1
			} else {
				ThisC = c2
				xPat = pat2
				xGC = gc2
			}
			x_index := (index + 1) & tools.Uint9Mask
			x_penalty := penalty
			if ThisC != dataAtNext {
				x_penalty++
			}
			if isTerminal {
				x_penalty += len(DataC) - 1 - x_index
				x_index = len(DataC) - 1
			}
			x_parentMove := 0
			if ThisC != DataC[x_index] {
				x_parentMove = 1
			}
			if x_parentMove == 1 && (parentMove == 2 || parentMove == 3) {
				continue
			}
			if x_penalty > EDmax {
				continue
			}
			var childX Hypothesis
			childX.Bits = current.Bits
			childX.setDataBit(i, dataIndex)
			childX.Info2 = current.Info2
			if newDepth == params.GlobalAddressDepth {
				addrHigh := childX.extractAddrHigh(params)
				Global_ID := (addrHigh << params.AddrLowBits) | localID
				if Global_ID >= set.MaxID {
					continue
				}
				if set.BlockDecoded(Global_ID) {
					continue
				}
			}
			childX.Info1 = childX.BuildInfo(xPat, xGC, newDepth, x_index, localID, x_penalty, x_parentMove, 0, indelCount, params)
			if i == 0 {
				out.X1 = childX
				out.HasX1 = true
			} else {
				out.X2 = childX
				out.HasX2 = true
			}
		}
	}

	if allowIndel && parentMove != 3 && penalty < EDmax {
		for i := 0; i < 2; i++ {
			var xPat, xGC int
			if i == 0 {
				xPat = pat1
				xGC = gc1
			} else {
				xPat = pat2
				xGC = gc2
			}
			d_index := index
			d_penalty := penalty + 1
			if isTerminal {
				d_penalty += len(DataC) - 1 - d_index
				d_index = len(DataC) - 1
			}
			if d_penalty > EDmax {
				continue
			}
			var childD Hypothesis
			childD.Bits = current.Bits
			childD.setDataBit(i, dataIndex)
			childD.Info2 = current.Info2
			if newDepth == params.GlobalAddressDepth {
				addrHigh := childD.extractAddrHigh(params)
				Global_ID := (addrHigh << params.AddrLowBits) | localID
				if Global_ID >= set.MaxID {
					continue
				}
				if set.BlockDecoded(Global_ID) {
					continue
				}
			}
			childD.Info1 = childD.BuildInfo(xPat, xGC, newDepth, d_index, localID, d_penalty, 2, 0, indelCount+1, params)
			if i == 0 {
				out.D1 = childD
				out.HasD1 = true
			} else {
				out.D2 = childD
				out.HasD2 = true
			}
		}
	}

	if allowIndel && index != len(DataC)-1 && parentMove != 2 && penalty < EDmax {
		var insH Hypothesis
		insH.Bits = current.Bits
		insH.Info2 = current.Info2
		i_index := index + 1
		i_penalty := penalty + 1
		insH.Info1 = insH.BuildInfo(pattern, gc, depth, i_index, localID, i_penalty, 3, 0, indelCount+1, params)
		out.I = insH
		out.HasI = true
	}
}

func (hypo *Hypothesis) TracebackAtPayloadDepth(params *tools.Params) (b tools.Block) {
	localID := hypo.GenStrandID_Local(params)
	b.BlockID = hypo.GenStrandID_Global(params)
	b.Payload = hypo.GenPayload(params)
	b.Hash = make([]int, len(params.HashLenSet))

	b.Hash[0] = tools.HashFromBits(hypo.Bits[:], localID, 0, params)
	for i := 1; i < len(b.Hash); i++ {
		if params.HashLenSet[i] == 0 {
			continue
		}
		b.Hash[i] = tools.HashFromBitsPrefix(hypo.Bits[:], localID, i, params)
	}
	return
}

func (hypo *Hypothesis) TracebackCompressedAtPayloadDepth(params *tools.Params) tools.CompressedBlock {
	return tools.CompressedBlock{
		BlockID:      hypo.GenStrandID_Global(params),
		PayloadWords: tools.PackPayloadSegsForCompressed(hypo.GenPayload(params), params),
	}
}

func wmaxTruncate(qlist *HypoSet, Maxhypo int, EDmax int, maxPenaltyBuckets int, params *tools.Params, reuseResult []Hypothesis, reuseCounts []int) (count int, out []Hypothesis) {
	if qlist.valid_num <= Maxhypo {
		n := qlist.valid_num
		if cap(reuseResult) >= n {
			out = reuseResult[:n]
			copy(out, qlist.hypos[:n])
			return n, out
		}
		out = make([]Hypothesis, n)
		copy(out, qlist.hypos[:n])
		return n, out
	}
	uppbound := EDmax + 2
	if cap(reuseCounts) < uppbound {
		reuseCounts = make([]int, uppbound)
	} else {
		reuseCounts = reuseCounts[:uppbound]
		for i := 0; i < uppbound; i++ {
			reuseCounts[i] = 0
		}
	}
	sumlist := reuseCounts
	penShift := uint(params.Penaltyrightshift)
	hypos := qlist.hypos
	n := qlist.valid_num
	for k := 0; k < n; k++ {
		sumlist[(hypos[k].Info1>>penShift)&tools.Uint8Mask]++
	}
	count = 0
	maxpenal := 0
	for k := 0; k < uppbound; k++ {
		count += sumlist[k]
		if count > Maxhypo {
			count -= sumlist[k]
			maxpenal = k - 1
			// Penalty bucket 0 alone can exceed Maxhypo (many candidate strands early on);
			// keeping it whole is what stops the search from collapsing to nothing.
			if k == 0 && n > 0 {
				maxpenal = 0
				count = sumlist[0]
			}
			break
		}
	}
	if maxPenaltyBuckets > 0 {
		bucketCount := 0
		for p := 0; p <= maxpenal && p < uppbound; p++ {
			if sumlist[p] == 0 {
				continue
			}
			bucketCount++
		}
		if bucketCount > maxPenaltyBuckets {
			kept := 0
			newMaxpenal := maxpenal
			newCount := 0
			for p := 0; p <= maxpenal && p < uppbound; p++ {
				if sumlist[p] == 0 {
					continue
				}
				kept++
				newCount += sumlist[p]
				newMaxpenal = p
				if kept == maxPenaltyBuckets {
					break
				}
			}
			maxpenal = newMaxpenal
			count = newCount
		}
	}
	if cap(reuseResult) >= count {
		out = reuseResult[:count]
	} else {
		out = make([]Hypothesis, count)
	}
	iter := 0
	for k := 0; k < n; k++ {
		if (hypos[k].Info1>>penShift)&tools.Uint8Mask <= maxpenal {
			out[iter] = hypos[k]
			iter++
		}
	}
	return count, out
}

func dedupInsert(qlist *HypoSet, m *dedupMap, temp Hypothesis, penShift uint, params *tools.Params) {
	key := temp.buildDedupKey(params)
	if existingIdx, existed := m.Insert(key, qlist.valid_num); existed {
		existing := qlist.hypos[existingIdx]
		tempPenalty := (temp.Info1 >> penShift) & tools.Uint8Mask
		existingPenalty := (existing.Info1 >> penShift) & tools.Uint8Mask
		tempIndel := temp.IndelCount(params)
		existingIndel := existing.IndelCount(params)
		if tempPenalty < existingPenalty || (tempPenalty == existingPenalty && tempIndel < existingIndel) {
			qlist.hypos[existingIdx] = temp
		}
	} else {
		qlist.hypos[qlist.valid_num] = temp
		qlist.valid_num++
	}
}

func DecodeCore(consensus []rune, Maxhypo int, EDmax int, maxPenaltyBuckets int, set *tools.IDtobeDecode, params *tools.Params, rootHypos any) tools.DecodeResult {
	if params.PayloadWordCount != payloadWords || params.DedupWordCount != dedupWords {
		panic("word3dedup3: params geometry mismatch; DecodeFunction and Params disagree")
	}
	template := rootHypos.([]Hypothesis)
	hypotreePlist := make([]Hypothesis, len(template))
	copy(hypotreePlist, template)

	totalSteps := len(consensus) + EDmax
	termDepth := params.MaxDepth

	// Each parent contributes at most five children (X1,X2,D1,D2,I), and the first step expands
	// every local strand id, which can outnumber Maxhypo.
	var hypotreeQlist HypoSet
	slotCap := 5 * max(Maxhypo, len(hypotreePlist))
	hypotreeQlist.hypos = make([]Hypothesis, slotCap)
	hypoMap := newDedupMap(slotCap)

	reuseResult := make([]Hypothesis, Maxhypo)
	reuseCounts := make([]int, EDmax+2)

	penShift := uint(params.Penaltyrightshift)

	for i := 0; i < totalSteps; i++ {
		if need := 5 * len(hypotreePlist); need > slotCap {
			slotCap = need
			hypotreeQlist.hypos = make([]Hypothesis, slotCap)
			hypoMap = newDedupMap(slotCap)
		}
		hypoMap.Clear()
		hypotreeQlist.valid_num = 0

		finished := true
		var slots AddchildSlots
		for j := 0; j < len(hypotreePlist); j++ {
			hypotreePlist[j].Addchild(consensus, set, EDmax, termDepth, params, &slots)
			if finished && !slots.Finished {
				finished = false
			}
			if slots.HasX1 {
				dedupInsert(&hypotreeQlist, hypoMap, slots.X1, penShift, params)
			}
			if slots.HasX2 {
				dedupInsert(&hypotreeQlist, hypoMap, slots.X2, penShift, params)
			}
			if slots.HasD1 {
				dedupInsert(&hypotreeQlist, hypoMap, slots.D1, penShift, params)
			}
			if slots.HasD2 {
				dedupInsert(&hypotreeQlist, hypoMap, slots.D2, penShift, params)
			}
			if slots.HasI {
				dedupInsert(&hypotreeQlist, hypoMap, slots.I, penShift, params)
			}
		}
		if finished {
			break
		}

		_, hypotreePlist = wmaxTruncate(&hypotreeQlist, Maxhypo, EDmax, maxPenaltyBuckets, params, reuseResult, reuseCounts)
	}

	if params.KeepSuspicious && set.CollectsSuspicious() {
		candidates := make([]tools.DecodeCandidate, 0)
		for i := range hypotreePlist {
			h := hypotreePlist[i]
			if h.Depth(params) != params.MaxDepth {
				continue
			}
			candidates = append(candidates, tools.CandidateFromBlock(
				h.TracebackAtPayloadDepth(params), h.Penalty(params)))
		}
		selected, suspicious, ok := tools.SelectDecodeResult(candidates, true)
		if !ok {
			return tools.DecodeResult{Address: -1}
		}
		if len(suspicious) > 0 {
			return tools.DecodeResult{Address: -1, Success: true, Suspicious: suspicious}
		}
		set.UpdateDataBlock(selected.Block())
		return tools.DecodeResult{Address: selected.Address, Success: true}
	}

	bestIdx := -1
	bestPen := 2*EDmax + 1
	for i := range hypotreePlist {
		h := hypotreePlist[i]
		if h.Depth(params) != params.MaxDepth {
			continue
		}
		p := h.Penalty(params)
		if bestIdx < 0 || p < bestPen {
			bestIdx = i
			bestPen = p
		}
	}
	if bestIdx >= 0 {
		cblock := hypotreePlist[bestIdx].TracebackCompressedAtPayloadDepth(params)
		set.UpdateCompressedDataBlock(cblock)
		return tools.DecodeResult{Address: cblock.BlockID, Success: true}
	}
	return tools.DecodeResult{Address: -1}
}
