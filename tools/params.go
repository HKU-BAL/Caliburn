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
	"math"
	"math/bits"
	"strings"
)

type Params struct {
	Option                 int
	MaxDepth               int
	HashLen                int
	PayloadLen             int
	HashLenSet             []int
	PayloadLenSet          []int
	CheckPoint             []int
	HashMask0              int
	HashMask1              int
	HashMaskSet            []int
	PreviousNuc            int
	PatternMask            int
	Info2PatternRightshift int
	Info2PatternMask       uint64
	TempHashBits           int
	TempHashMask           uint64
	GCrightshift           int
	Depthrightshift        int
	Indexrightshift        int
	Addressrightshift      int
	Penaltyrightshift      int
	ParentMoveRightshift   int // 2-bit parent move: 0=match, 1=sub, 2=del, 3=ins
	PendingHashRightshift  int // 6-bit pending hash length/countdown
	PendingHashMask        int
	IndelCountRightshift   int // 4-bit insertion/deletion count
	IndelCountMask         int
	GCmax                  float64
	GCmin                  float64
	GCmaxNum               int // GCmax numerator (e.g. 3 for 0.6 = 3/5)
	GCmaxDen               int // GCmax denominator (e.g. 5)
	GCminNum               int // GCmin numerator (e.g. 2 for 0.4 = 2/5)
	GCminDen               int // GCmin denominator (e.g. 5)
	Balance_Bound          float64
	PayloadDepth           int
	// SegPayloadStart / SegHashStart are strand-space boundaries: the strand position (depth) where
	// payload/hash segment i starts. SegHashStart drives the pending-hash trigger in Addchild;
	// SegPayloadStart drives GlobalAddressDepth. HashIndex salts with the segment id, not this depth.
	SegPayloadStart []int
	SegHashStart    []int
	// SegDataStart[i] is payload segment i's offset in data-bit space, i.e. its index into the
	// hypothesis Bits words. Data-bit space skips hash positions entirely: only payload bits are
	// stored, because hash bits are a function of the payload (see DataBitsBefore).
	SegDataStart []int
	// DataBitsBefore[d] is the number of payload (data) bits emitted strictly before strand
	// position d; DataBitsBefore[MaxDepth] == PayloadLen. Decoders use it to map a depth to the
	// data-bit index it writes.
	DataBitsBefore []int
	// Per-segment data-bit extraction: packed int matches encode-side PackBitsToInt order (MSB first).
	// Each segment lists one mask/move pair per touched uint64 word; combine with
	// ApplyLogicalExtractMulti(bits, SegDataStart[i]>>6, ...).
	SegPayloadExtractMask [][]uint64
	SegPayloadExtractMove [][]int
	// PayloadWordCount / DedupWordCount come from the selected DecodeVariant: the number of uint64
	// words in the hypothesis Bits array and in the dedup key. PayloadWordCount can exceed
	// ceil(PayloadLen/64) when the key, not the path, is what forces a wider variant.
	PayloadWordCount int
	DedupWordCount   int
	// ExcludePatterns is true when package-level Exclude_motifs or Exclude_long_motifs is non-empty (set in compile).
	ExcludePatterns bool
	DecodeFunction  string
	MaxIndel        int // <0 disables indel-count pruning. Unset (0) is compiled to -1.
	// RSCode selects the RS implementation.
	RSCode string
	// CodeLen is symbol bit-width for current RSCode (e.g. 8 for rs-8, 14 for rs-14).
	CodeLen int
	// MaxpackageNum is RS codeword size per package for current RSCode.
	// It is fixed at CompileParams time to avoid runtime routing overhead.
	MaxpackageNum int
	// Suppseq is RS parity strand count per package (same as historical CLI "rs" / "suppseq").
	// Filled from preset; DecodeMeta may override when loading.
	Suppseq int
	// RSthreshold is copied from the preset in CompileParams: per decode round, skip RS recovery when missing count
	// exceeds the expanded schedule entry (see ExpandRSThresholdSchedule). TryToRecover* still uses Suppseq.
	RSthreshold []int
	// Precomputed per-round decode plan, built once from preset in CompileParams.
	// PoW is copied from the preset. Off keeps only decode round 1; on keeps every configured round.
	PoW bool
	// KeepSuspicious retains multi-address decode results for round-end resolution.
	KeepSuspicious bool
	// Mode is ModeNormal or ModeSmallArchive, copied from the preset.
	Mode                 string
	DecodeWmax           []int
	DecodeEDmax          []int
	DecodePenaltyBucketK []int
	// DecodeThreads[i] is the worker cap for decode round i. Zero means no cap.
	DecodeThreads           []int
	AfterRoundRSSchedule    []bool
	RSMissingThresholdRound []int

	// Compact payload packing for hash computation.
	// PayloadPackWord[i] is the target uint64 index for payload segment i.
	// PayloadPackShift[i] is the left-shift amount within that uint64.
	// PackedPayloadWordCount is the total number of uint64s needed.
	PayloadPackWord        []int
	PayloadPackShift       []int
	PackedPayloadWordCount int

	AddrHighBits int
	AddrLowBits  int

	// AddrHighSegWidth[j]: addr bits stored in MSB side of payload segment j; sum == AddrHighBits.
	// AddrHighSegRightShift[j]: LSB position of that chunk inside the addr-high integer (from GlobalToAddrHigh).
	// Segments are filled in strand/data order: payload index 1,2,...,n-1, then 0, taking from the MSB of addr first.
	AddrHighSegWidth      []int
	AddrHighSegRightShift []int

	// GlobalAddressDepth is the minimum hypothesis Depth such that all strand bits needed to recover
	// addr-high MSB chunks (extractAddrHigh) are present in Bits. Used for future global-ID pruning when
	// Depth reaches this value; 0 when AddrHighBits == 0.
	GlobalAddressDepth int
	// CompressedPayloadWordCount is the number of uint64 words needed to store
	// one full payload bitstream (including AddrHigh bits) in compressed decode state.
	CompressedPayloadWordCount int

	// Streaming caps (default mode only).
	// BatchPackages is chosen from RSCode family and capped by strand limit.
	// BatchMaxDataBytes bounds Encode/AddNoise in-memory sequence batch size.
	BatchPackages     int
	BatchMaxStrands   int
	BatchMaxDataBytes int
}

const (
	OnlineHashMinBits      = 4
	OnlinePayloadMinBits   = 8
	MaxOnlineHashSegments  = 8
	HypothesisTempHashBits = 36
	HypothesisPatternBits  = 64 - HypothesisTempHashBits
	// HypothesisMetaBits is the width of the dedup-key metadata field, packed as
	// index(9) | strandID(15)<<9 | depth(9)<<24. Decoders OR it into the low bits of the last
	// dedup word, so a variant only holds a geometry when PayloadLen + HypothesisMetaBits
	// fits in 64*DedupWords: that is what keeps meta from aliasing path bits.
	HypothesisMetaBits = 33
)

// DecodeVariant describes one compiled-in wordA_dedupB decoder package.
// PayloadWords (A) is the number of uint64 words holding the payload path (data bits only);
// DedupWords (B) is the number of uint64 words in the dedup key.
type DecodeVariant struct {
	Name         string
	PayloadWords int
	DedupWords   int
}

// DecodeVariants lists the implemented decoders, cheapest first: a geometry is served by the first
// entry whose payload path and dedup key both fit. Adding a wordA_dedupB package means adding one
// row here plus the package (and, for Small Archive mode, its _smallarchive package).
var DecodeVariants = []DecodeVariant{
	{Name: "word1dedup2", PayloadWords: 1, DedupWords: 2},
	{Name: "word2dedup2", PayloadWords: 2, DedupWords: 2},
	{Name: "word3dedup3", PayloadWords: 3, DedupWords: 3},
}

func (v DecodeVariant) holds(payloadLen int) bool {
	return payloadLen <= 64*v.PayloadWords && payloadLen+HypothesisMetaBits <= 64*v.DedupWords
}

// DecodeVariantForPayloadBits returns the cheapest implemented decoder able to store a
// payloadLen-bit path plus dedup metadata.
func DecodeVariantForPayloadBits(payloadLen int) (DecodeVariant, error) {
	for _, v := range DecodeVariants {
		if v.holds(payloadLen) {
			return v, nil
		}
	}
	names := make([]string, 0, len(DecodeVariants))
	for _, v := range DecodeVariants {
		names = append(names, v.Name)
	}
	return DecodeVariant{}, fmt.Errorf(
		"payload %d bits + %d dedup meta bits exceed every implemented decoder (%s); add a wordAdedupB variant with A>=%d, B>=%d",
		payloadLen, HypothesisMetaBits, strings.Join(names, ", "),
		(payloadLen+63)/64, (payloadLen+HypothesisMetaBits+63)/64)
}

// LookupDecodeVariant finds a compiled-in variant by DecodeFunction name.
func LookupDecodeVariant(name string) (DecodeVariant, bool) {
	for _, v := range DecodeVariants {
		if v.Name == name {
			return v, true
		}
	}
	return DecodeVariant{}, false
}

func normalizeRSCode(code string) string {
	return code
}

func isSupportedRSCode(code string) bool {
	return isSupportedRSCodeByRouter(normalizeRSCode(code))
}

func maxPackageNumForRSCode(code string) (int, error) {
	return maxPackageNumForRSCodeByRouter(normalizeRSCode(code))
}

func codeLenForRSCode(code string) (int, error) {
	return codeLenForRSCodeByRouter(normalizeRSCode(code))
}

// RoundThreadCount applies a preset per-round cap. A missing or non-positive cap leaves requested unchanged.
func RoundThreadCount(requested int, caps []int, round int) int {
	if requested < 1 {
		requested = 1
	}
	if round < 0 || round >= len(caps) || caps[round] <= 0 {
		return requested
	}
	if requested > caps[round] {
		return caps[round]
	}
	return requested
}

func maxPackageNumByParams(params *Params) int {
	if params.MaxpackageNum > 0 {
		return params.MaxpackageNum
	}
	panic(fmt.Sprintf("invalid params.MaxpackageNum=%d for RSCode=%q; MaxpackageNum must be set in CompileParams", params.MaxpackageNum, params.RSCode))
}

// MaxPackageNumByParams returns RS package codeword size for params.RSCode.
func MaxPackageNumByParams(params *Params) int {
	return maxPackageNumByParams(params)
}

func symbolsPerStrandByBits(bitLen int, params *Params, context string) int {
	if params.CodeLen <= 0 {
		panic(fmt.Sprintf("%s: invalid CodeLen=%d (RSCode=%s)", context, params.CodeLen, params.RSCode))
	}
	if bitLen%params.CodeLen != 0 {
		panic(fmt.Sprintf("%s: bitLen=%d not divisible by CodeLen=%d (RSCode=%s)", context, bitLen, params.CodeLen, params.RSCode))
	}
	return bitLen / params.CodeLen
}

func maskForBits(bits int) int {
	if bits <= 0 {
		return 0
	}
	return (1 << bits) - 1
}

func lowUint64Bits(n int) uint64 {
	if n <= 0 {
		return 0
	}
	if n >= 64 {
		return ^uint64(0)
	}
	return (uint64(1) << uint(n)) - 1
}

// buildSegmentExtractOps builds mask/move rows for the bit range [start, start+length) of a
// word array packed MSB-first (bit k lives in word k>>6 at physical position 63-(k&63)).
// Callers pass data-space offsets (SegDataStart), matching how hypotheses store payload bits.
func buildSegmentExtractOps(start, length int) (masks []uint64, moves []int) {
	if length <= 0 {
		return nil, nil
	}
	end := start + length - 1
	firstWord := start >> 6
	lastWord := end >> 6
	for w := firstWord; w <= lastWord; w++ {
		segLo := max(start, w<<6)
		segHi := min(end, (w<<6)+63)
		n := segHi - segLo + 1
		lowPhys := 63 - (segHi & 63)
		mask := lowUint64Bits(n) << uint(lowPhys)
		masks = append(masks, mask)
		moves = append(moves, lowPhys)
	}
	return masks, moves
}

// ApplyLogicalExtractMulti extracts one payload/hash segment into an int (MSB-first packing, same as PackBitsToInt on the segment bits).
func ApplyLogicalExtractMulti(words []uint64, wordBase int, masks []uint64, moves []int) int {
	if len(masks) == 0 || len(masks) != len(moves) {
		return 0
	}
	var acc uint64
	for i := 0; i < len(masks); i++ {
		w := wordBase + i
		if w < 0 || w >= len(words) {
			break
		}
		mv := moves[i]
		var t uint64
		if mv >= 0 {
			t = (words[w] & masks[i]) >> uint(mv)
		} else {
			t = (words[w] & masks[i]) << uint(-mv)
		}
		nb := bits.OnesCount64(masks[i])
		acc = (acc << uint(nb)) | t
	}
	return int(acc)
}

const maxPayloadSegBits = 64

// splitOneSeg splits a segment of `length` bits into sub-segments each ≤ maxPayloadSegBits.
func splitOneSeg(length int) []int {
	if length <= maxPayloadSegBits {
		return []int{length}
	}
	n := (length + maxPayloadSegBits - 1) / maxPayloadSegBits
	parts := make([]int, n)
	base := length / n
	rem := length % n
	for i := 0; i < n; i++ {
		parts[i] = base
		if i < rem {
			parts[i]++
		}
	}
	return parts
}

func splitOversizePayloadSegs(payloadLenSet, hashLenSet []int, hashMaskSet []int) ([]int, []int, []int) {
	needSplit := false
	for _, l := range payloadLenSet {
		if l > maxPayloadSegBits {
			needSplit = true
			break
		}
	}
	if !needSplit {
		return payloadLenSet, hashLenSet, hashMaskSet
	}

	// Process segments 1..N first (in order), then segment 0.
	var newPayload, newHash, newMask []int
	var payload0Tail, hash0Tail, mask0Tail []int

	for i := 0; i < len(payloadLenSet); i++ {
		if payloadLenSet[i] <= maxPayloadSegBits {
			if i == 0 {
				newPayload = append(newPayload, payloadLenSet[0])
				newHash = append(newHash, hashLenSet[0])
				newMask = append(newMask, hashMaskSet[0])
			} else {
				newPayload = append(newPayload, payloadLenSet[i])
				newHash = append(newHash, hashLenSet[i])
				newMask = append(newMask, hashMaskSet[i])
			}
			continue
		}
		parts := splitOneSeg(payloadLenSet[i])
		if i == 0 {
			// payload0: first part stays at index 0, remaining go to the end
			newPayload = append(newPayload, parts[0])
			newHash = append(newHash, hashLenSet[0])
			newMask = append(newMask, hashMaskSet[0])
			for _, p := range parts[1:] {
				payload0Tail = append(payload0Tail, p)
				hash0Tail = append(hash0Tail, 0)
				mask0Tail = append(mask0Tail, 0)
			}
		} else {
			// other segments: first part keeps original hash, rest get hash=0
			newPayload = append(newPayload, parts[0])
			newHash = append(newHash, hashLenSet[i])
			newMask = append(newMask, hashMaskSet[i])
			for _, p := range parts[1:] {
				newPayload = append(newPayload, p)
				newHash = append(newHash, 0)
				newMask = append(newMask, 0)
			}
		}
	}

	// Append payload0's overflow sub-segments at the end
	newPayload = append(newPayload, payload0Tail...)
	newHash = append(newHash, hash0Tail...)
	newMask = append(newMask, mask0Tail...)

	return newPayload, newHash, newMask
}

func distributeEvenly(total, buckets int) []int {
	res := make([]int, buckets)
	if buckets <= 0 {
		return res
	}
	base := total / buckets
	rem := total % buckets
	for i := 0; i < buckets; i++ {
		res[i] = base
		if i < rem {
			res[i]++
		}
	}
	return res
}

// CompileParams builds Params from a preset (same geometry rules as the encode CLI).
func (preset ParamsPreset) CompileParams(option int) (Params, error) {
	if preset.Length <= 0 {
		return Params{}, fmt.Errorf("preset %q: invalid length %d", preset.Name, preset.Length)
	}
	if preset.RawDensity <= 0 || preset.RawDensity >= 1.0 {
		return Params{}, fmt.Errorf("preset %q: invalid raw density %v (want (0,1))", preset.Name, preset.RawDensity)
	}
	rsCode := normalizeRSCode(preset.RSCode)
	if rsCode == "" {
		return Params{}, fmt.Errorf("preset %q: empty RSCode", preset.Name)
	}
	if !isSupportedRSCode(rsCode) {
		return Params{}, fmt.Errorf("preset %q: unsupported RS code %q", preset.Name, rsCode)
	}
	codeLen, err := codeLenForRSCode(rsCode)
	if err != nil {
		return Params{}, fmt.Errorf("preset %q: %w", preset.Name, err)
	}
	if codeLen <= 0 {
		return Params{}, fmt.Errorf("preset %q: invalid CodeLen %d for RSCode %q", preset.Name, codeLen, rsCode)
	}
	dataPayloadLen := int(math.Round(float64(preset.Length) * preset.RawDensity))
	totalPayloadLen := dataPayloadLen + preset.AddrHighBits
	hashLen := preset.Length - totalPayloadLen
	if hashLen < 0 {
		return Params{}, fmt.Errorf("preset %q: density too high for length %d", preset.Name, preset.Length)
	}
	if dataPayloadLen%codeLen != 0 {
		return Params{}, fmt.Errorf("preset %q: data payload bits %d not multiple of CodeLen %d (RSCode=%s)", preset.Name, dataPayloadLen, codeLen, rsCode)
	}

	var params Params
	params.Option = option
	params.MaxDepth = hashLen + totalPayloadLen
	params.HashLen = hashLen
	params.PayloadLen = totalPayloadLen
	Maxhash0 := int(math.Ceil(float64(params.MaxDepth)*0.15)) + 5

	if hashLen <= Maxhash0 {
		params.HashLenSet = make([]int, 1)
		params.HashLenSet[0] = hashLen
		params.PayloadLenSet = make([]int, 1)
		params.PayloadLenSet[0] = totalPayloadLen
		params.CheckPoint = make([]int, 1)
		params.CheckPoint[0] = params.MaxDepth
		params.HashMaskSet = make([]int, 1)
		params.HashMaskSet[0] = maskForBits(params.HashLenSet[0])
		params.HashMask0 = params.HashMaskSet[0]
		params.HashMask1 = 0
	} else {
		remainingHash := hashLen - Maxhash0
		stageCount := remainingHash / OnlineHashMinBits
		if stageCount < 1 {
			stageCount = 1
		}
		maxPayloadStages := totalPayloadLen / OnlinePayloadMinBits
		if maxPayloadStages < 1 {
			maxPayloadStages = 1
		}
		if stageCount > maxPayloadStages {
			stageCount = maxPayloadStages
		}
		if stageCount > MaxOnlineHashSegments {
			stageCount = MaxOnlineHashSegments
		}
		if stageCount > remainingHash {
			stageCount = remainingHash
		}

		params.HashLenSet = make([]int, stageCount+1)
		params.PayloadLenSet = make([]int, stageCount+1)
		params.HashLenSet[0] = Maxhash0

		hashParts := distributeEvenly(remainingHash, stageCount)
		for i := 0; i < stageCount; i++ {
			params.HashLenSet[i+1] = hashParts[i]
		}

		payloadBase := totalPayloadLen / (stageCount + 1)
		payloadRem := totalPayloadLen % (stageCount + 1)
		for i := 1; i <= stageCount; i++ {
			params.PayloadLenSet[i] = payloadBase
		}
		params.PayloadLenSet[0] = payloadBase + payloadRem

		params.HashMaskSet = make([]int, stageCount+1)
		for i := 0; i < len(params.HashLenSet); i++ {
			params.HashMaskSet[i] = maskForBits(params.HashLenSet[i])
		}
		params.HashMask0 = params.HashMaskSet[0]
		if len(params.HashMaskSet) > 1 {
			params.HashMask1 = params.HashMaskSet[1]
		} else {
			params.HashMask1 = 0
		}

		// New layout: [Payload_1,Hash_1] [Payload_2,Hash_2] ... [Payload_N,Hash_N] Payload_0 Hash_0
		// CheckPoint[k] = depth at end of Hash_k (for k>=1), CheckPoint[0] = MaxDepth
		params.CheckPoint = make([]int, stageCount+1)
		params.CheckPoint[0] = params.MaxDepth
		depth := 0
		for i := 1; i <= stageCount; i++ {
			depth += params.PayloadLenSet[i] + params.HashLenSet[i]
			params.CheckPoint[i] = depth
		}
	}

	if len(params.HashMaskSet) == 0 {
		params.HashMaskSet = make([]int, len(params.HashLenSet))
		for i := 0; i < len(params.HashLenSet); i++ {
			params.HashMaskSet[i] = maskForBits(params.HashLenSet[i])
		}
	}

	// Split any payload segment exceeding 64 bits into multiple ≤64-bit sub-segments.
	// Sub-segments get HashLenSet=0 (no online hash check).
	// For payload0: overflow sub-segments go to the end of the arrays.
	// For other segments: overflow sub-segments follow immediately after the original.
	params.PayloadLenSet, params.HashLenSet, params.HashMaskSet = splitOversizePayloadSegs(
		params.PayloadLenSet, params.HashLenSet, params.HashMaskSet)

	// Recompute HashMask0/HashMask1 after potential split
	params.HashMask0 = params.HashMaskSet[0]
	if len(params.HashMaskSet) > 1 {
		params.HashMask1 = params.HashMaskSet[1]
	} else {
		params.HashMask1 = 0
	}

	// Recompute CheckPoint after split
	numSeg := len(params.HashLenSet)
	params.CheckPoint = make([]int, numSeg)
	params.CheckPoint[0] = params.MaxDepth

	// Compute segment boundary arrays and PayloadDepth
	params.SegPayloadStart = make([]int, numSeg)
	params.SegHashStart = make([]int, numSeg)
	// Layout order: for k=1..N: Payload_k then Hash_k; then Payload_0; then Hash_0
	pos := 0
	for k := 1; k < numSeg; k++ {
		params.SegPayloadStart[k] = pos
		pos += params.PayloadLenSet[k]
		params.SegHashStart[k] = pos
		pos += params.HashLenSet[k]
		params.CheckPoint[k] = pos
	}
	params.SegPayloadStart[0] = pos
	pos += params.PayloadLenSet[0]
	params.SegHashStart[0] = pos
	// PayloadDepth is where Hash_0 starts, so pos + HashLenSet[0] == MaxDepth. Every strand position
	// at or beyond it carries Hash_0 bits, which the decoder derives from the payload rather than
	// searching over.
	params.PayloadDepth = pos

	// Data-bit space: payload segments packed back-to-back in strand order (1..N, then 0), with
	// hash positions skipped. Hypotheses store exactly these bits, so segment extraction and the
	// dedup key both address data-bit space.
	params.SegDataStart = make([]int, numSeg)
	dataPos := 0
	for k := 1; k < numSeg; k++ {
		params.SegDataStart[k] = dataPos
		dataPos += params.PayloadLenSet[k]
	}
	params.SegDataStart[0] = dataPos
	dataPos += params.PayloadLenSet[0]
	if dataPos != params.PayloadLen {
		return Params{}, fmt.Errorf("preset %q: payload segments cover %d bits, want PayloadLen %d", preset.Name, dataPos, params.PayloadLen)
	}

	// DataBitsBefore maps a strand position to the number of payload bits before it, following the
	// same [Payload_k, Hash_k] ... Payload_0, Hash_0 walk.
	params.DataBitsBefore = make([]int, params.MaxDepth+1)
	strandPos, dataCount := 0, 0
	appendRun := func(n int, isData bool) {
		for i := 0; i < n; i++ {
			params.DataBitsBefore[strandPos] = dataCount
			if isData {
				dataCount++
			}
			strandPos++
		}
	}
	for k := 1; k < numSeg; k++ {
		appendRun(params.PayloadLenSet[k], true)
		appendRun(params.HashLenSet[k], false)
	}
	appendRun(params.PayloadLenSet[0], true)
	appendRun(params.HashLenSet[0], false)
	if strandPos != params.MaxDepth || dataCount != params.PayloadLen {
		return Params{}, fmt.Errorf("preset %q: segment walk covers %d positions / %d data bits, want %d / %d",
			preset.Name, strandPos, dataCount, params.MaxDepth, params.PayloadLen)
	}
	params.DataBitsBefore[params.MaxDepth] = dataCount

	params.SegPayloadExtractMask = make([][]uint64, numSeg)
	params.SegPayloadExtractMove = make([][]int, numSeg)
	for i := 0; i < numSeg; i++ {
		if params.PayloadLenSet[i] > maxPayloadSegBits {
			return Params{}, fmt.Errorf("preset %q: payload segment %d has %d bits (max %d)", preset.Name, i, params.PayloadLenSet[i], maxPayloadSegBits)
		}
		params.SegPayloadExtractMask[i], params.SegPayloadExtractMove[i] = buildSegmentExtractOps(params.SegDataStart[i], params.PayloadLenSet[i])
	}

	// Precompute compact payload packing for hash functions.
	// Pack all payload segments (each PayloadLenSet[i] bits) into minimal uint64 words.
	params.PayloadPackWord = make([]int, numSeg)
	params.PayloadPackShift = make([]int, numSeg)
	wordIdx := 0
	bitsUsed := 0
	for i := 0; i < numSeg; i++ {
		bits := params.PayloadLenSet[i]
		if bitsUsed+bits > 64 {
			wordIdx++
			bitsUsed = 0
		}
		params.PayloadPackWord[i] = wordIdx
		params.PayloadPackShift[i] = bitsUsed
		bitsUsed += bits
	}
	params.PackedPayloadWordCount = wordIdx + 1

	// Depth is stored in a 9-bit hypothesis field and terminal hypotheses hold depth == MaxDepth.
	if params.MaxDepth > Uint9Mask {
		return Params{}, fmt.Errorf("preset %q: MaxDepth %d exceeds the 9-bit depth field (max %d)", preset.Name, params.MaxDepth, Uint9Mask)
	}
	variant, err := DecodeVariantForPayloadBits(params.PayloadLen)
	if err != nil {
		return Params{}, fmt.Errorf("preset %q: %w", preset.Name, err)
	}
	params.PayloadWordCount = variant.PayloadWords
	params.DedupWordCount = variant.DedupWords

	params.PreviousNuc = HomopolymerLen
	for i := 0; i < len(Exclude_motifs); i++ {
		if params.PreviousNuc < len(Exclude_motifs[i])-1 {
			params.PreviousNuc = len(Exclude_motifs[i]) - 1
		}
	}
	for i := 0; i < len(Exclude_long_motifs); i++ {
		if params.PreviousNuc < len(Exclude_long_motifs[i])-1 {
			params.PreviousNuc = len(Exclude_long_motifs[i]) - 1
		}
	}
	params.PatternMask = (1 << (2 * params.PreviousNuc)) - 1
	params.Info2PatternRightshift = HypothesisTempHashBits
	params.Info2PatternMask = lowUint64Bits(2 * params.PreviousNuc)
	params.TempHashBits = HypothesisTempHashBits
	params.TempHashMask = lowUint64Bits(HypothesisTempHashBits)
	if 2*params.PreviousNuc > HypothesisPatternBits {
		return Params{}, fmt.Errorf("preset %q: PreviousNuc=%d needs %d pattern bits, but Info2 only has %d pattern bits", preset.Name, params.PreviousNuc, 2*params.PreviousNuc, HypothesisPatternBits)
	}
	maxHashBits := 0
	for _, h := range params.HashLenSet {
		if h > maxHashBits {
			maxHashBits = h
		}
	}
	if maxHashBits > HypothesisTempHashBits {
		return Params{}, fmt.Errorf("preset %q: max hash segment bits %d exceed TempHash capacity %d", preset.Name, maxHashBits, HypothesisTempHashBits)
	}
	// Keep pair-seed state in the low 24 bits so one fixed mask extracts
	// depth(9) | localID(15). GC occupies bits 24..31 and does not affect the seed.
	params.Depthrightshift = 0
	params.Addressrightshift = params.Depthrightshift + 9
	params.GCrightshift = params.Addressrightshift + 15
	params.Indexrightshift = params.GCrightshift + 8
	params.Penaltyrightshift = params.Indexrightshift + 9
	params.ParentMoveRightshift = params.Penaltyrightshift + 8
	params.PendingHashRightshift = params.ParentMoveRightshift + 2
	params.PendingHashMask = Uint6Mask
	params.IndelCountRightshift = params.PendingHashRightshift + 6
	params.IndelCountMask = Uint4Mask

	params.GCmax = 0.6
	params.GCmin = 0.4
	params.GCmaxNum = 3
	params.GCmaxDen = 5
	params.GCminNum = 2
	params.GCminDen = 5
	params.Balance_Bound = 1.0
	params.ExcludePatterns = len(Exclude_motifs) > 0 || len(Exclude_long_motifs) > 0
	params.AddrHighBits = preset.AddrHighBits
	params.AddrLowBits = preset.AddrLowBits
	params.Mode = preset.Mode
	switch preset.Mode {
	case ModeNormal:
	case ModeSmallArchive:
		if preset.AddrHighBits != 0 {
			return Params{}, fmt.Errorf("preset %q: Small Archive mode requires AddrHighBits=0, got %d", preset.Name, preset.AddrHighBits)
		}
	default:
		return Params{}, fmt.Errorf("preset %q: Mode %q must be %q or %q", preset.Name, preset.Mode, ModeNormal, ModeSmallArchive)
	}
	// The local strand id shares a 15-bit hypothesis field and the same 15 bits of dedup metadata.
	// In Normal mode that bounds AddrLowBits; in Small Archive mode it bounds the strand count (BlockNum).
	if params.AddrLowBits < 0 || params.AddrLowBits > 15 {
		return Params{}, fmt.Errorf("preset %q: AddrLowBits %d outside the 15-bit local strand id field", preset.Name, params.AddrLowBits)
	}
	params.MaxIndel = preset.MaxIndel
	if params.MaxIndel == 0 {
		params.MaxIndel = -1
	}
	// DecodeFunction is derived from the payload geometry; an explicit preset value must agree so a
	// preset edit can never silently pick a decoder whose Bits or dedup key is too narrow.
	if preset.DecodeFunction == "" {
		params.DecodeFunction = variant.Name
	} else {
		params.DecodeFunction = preset.DecodeFunction
		if params.DecodeFunction != variant.Name {
			return Params{}, fmt.Errorf("preset %q: DecodeFunction %q but %d payload bits need %q",
				preset.Name, params.DecodeFunction, params.PayloadLen, variant.Name)
		}
	}
	params.DecodeWmax = append([]int(nil), preset.DecodeWmax...)
	params.DecodeEDmax = append([]int(nil), preset.DecodeEDmax...)
	params.DecodePenaltyBucketK = append([]int(nil), preset.DecodePenaltyBucketK...)
	params.RSCode = rsCode
	params.CodeLen = codeLen
	maxPkg, err := maxPackageNumForRSCode(params.RSCode)
	if err != nil {
		return Params{}, fmt.Errorf("preset %q: %w", preset.Name, err)
	}
	params.MaxpackageNum = maxPkg
	params.Suppseq = preset.Suppseq
	if params.Suppseq <= 0 {
		return Params{}, fmt.Errorf("preset %q: invalid Suppseq %d", preset.Name, preset.Suppseq)
	}
	if params.Suppseq >= params.MaxpackageNum {
		return Params{}, fmt.Errorf(
			"preset %q: invalid Suppseq %d for RSCode=%s (must be < MaxpackageNum=%d)",
			preset.Name, preset.Suppseq, params.RSCode, params.MaxpackageNum,
		)
	}
	if len(preset.RSthreshold) > 0 {
		params.RSthreshold = append([]int(nil), preset.RSthreshold...)
	}
	numRounds := len(params.DecodeWmax)
	if len(params.DecodeEDmax) < numRounds {
		numRounds = len(params.DecodeEDmax)
	}
	if len(params.DecodePenaltyBucketK) < numRounds {
		numRounds = len(params.DecodePenaltyBucketK)
	}
	if numRounds <= 0 {
		return Params{}, fmt.Errorf("preset %q: empty decode round config", preset.Name)
	}
	// Validate every configured round, including rounds skipped while PoW is off.
	maxEDmax := 0
	for _, v := range params.DecodeEDmax[:numRounds] {
		if v > maxEDmax {
			maxEDmax = v
		}
	}
	if params.MaxDepth+maxEDmax >= Uint9Mask {
		return Params{}, fmt.Errorf("preset %q: MaxDepth %d + max EDmax %d leaves no room in the 9-bit consensus index field (max %d)",
			preset.Name, params.MaxDepth, maxEDmax, Uint9Mask-1)
	}
	params.PoW = preset.PoW
	params.KeepSuspicious = preset.KeepSuspicious
	if !params.PoW {
		numRounds = 1
	}
	params.DecodeWmax = params.DecodeWmax[:numRounds]
	params.DecodeEDmax = params.DecodeEDmax[:numRounds]
	params.DecodePenaltyBucketK = params.DecodePenaltyBucketK[:numRounds]
	params.DecodeThreads = make([]int, numRounds)
	for i := 0; i < numRounds && i < len(preset.DecodeThreads); i++ {
		params.DecodeThreads[i] = preset.DecodeThreads[i]
	}
	params.AfterRoundRSSchedule = expandAfterRoundRSFromPreset(preset.AfterRoundRS, numRounds)
	params.RSMissingThresholdRound = ExpandRSThresholdSchedule(params.RSthreshold, numRounds)
	if err := InitAddrHighLayout(&params); err != nil {
		return Params{}, err
	}
	params.CompressedPayloadWordCount = (params.PayloadLen + 63) / 64
	if params.AddrHighBits > 0 && params.CompressedPayloadWordCount > 4 {
		return Params{}, fmt.Errorf("preset %q: payload bits %d require %d words (>4 unsupported in compressed decode)", preset.Name, params.PayloadLen, params.CompressedPayloadWordCount)
	}
	if params.AddrHighBits > 0 {
		k := 11 // rs-8 default
		if normalizeRSCode(params.RSCode) == "rs-14" {
			k = 5
		}
		pkgByK := 1 << uint(k)
		pkgByCap := 1000000 / params.MaxpackageNum
		if pkgByCap < 1 {
			pkgByCap = 1
		}
		params.BatchPackages = min(pkgByK, pkgByCap)
		params.BatchMaxStrands = params.BatchPackages * params.MaxpackageNum

		dataPayloadLen := params.PayloadLen - params.AddrHighBits
		dataPerPkg := params.MaxpackageNum - params.Suppseq
		maxDataBits := params.BatchPackages * dataPerPkg * dataPayloadLen
		params.BatchMaxDataBytes = maxDataBits / 8
		if params.BatchMaxDataBytes <= 0 {
			params.BatchMaxDataBytes = 1 << 20
		}
	}
	return params, nil
}

// ParamsFromDecodeMeta builds Params from DecodeMeta.Preset via LookupPreset (geometry comes only from the preset table).
func ParamsFromDecodeMeta(meta DecodeMeta) (Params, error) {
	if meta.Preset == "" {
		return Params{}, fmt.Errorf("decode meta: empty preset")
	}
	preset, ok := LookupPreset(meta.Preset)
	if !ok {
		return Params{}, fmt.Errorf("decode meta: unknown preset %q", meta.Preset)
	}
	params, err := preset.CompileParams(Caliburn_Default_Params)
	if err != nil {
		return Params{}, err
	}
	return params, nil
}

// InitAddrHighLayout fills AddrHighSegWidth / AddrHighSegRightShift after Compile and AddrHighBits are set.
// Addr high is split across payload segments in index order 1,2,...,n-1,0, consuming from the MSB of the addr integer first.
func InitAddrHighLayout(p *Params) error {
	n := len(p.PayloadLenSet)
	p.AddrHighSegWidth = make([]int, n)
	p.AddrHighSegRightShift = make([]int, n)
	if p.AddrHighBits <= 0 {
		p.GlobalAddressDepth = 0
		return nil
	}
	order := make([]int, 0, n)
	for j := 1; j < n; j++ {
		order = append(order, j)
	}
	order = append(order, 0)

	rem := p.AddrHighBits
	consumedFromTop := 0
	for _, j := range order {
		if rem <= 0 {
			break
		}
		L := p.PayloadLenSet[j]
		if L <= 0 {
			continue
		}
		w := rem
		if w > L {
			w = L
		}
		shift := p.AddrHighBits - consumedFromTop - w
		if shift < 0 {
			return fmt.Errorf("addr layout: internal shift %d", shift)
		}
		p.AddrHighSegWidth[j] = w
		p.AddrHighSegRightShift[j] = shift
		consumedFromTop += w
		rem -= w
	}
	if rem > 0 {
		return fmt.Errorf("AddrHighBits=%d: %d bits do not fit in payload segments (increase density/length or reduce AddrHighBits)", p.AddrHighBits, rem)
	}
	d := 0
	for j := 0; j < len(p.AddrHighSegWidth); j++ {
		w := p.AddrHighSegWidth[j]
		if w <= 0 {
			continue
		}
		if j >= len(p.SegPayloadStart) {
			continue
		}
		cand := p.SegPayloadStart[j] + w
		if cand > d {
			d = cand
		}
	}
	p.GlobalAddressDepth = d
	return nil
}

// AddrHighChunk returns the w-bit chunk for payload segment j from the addr-high integer (LSB-aligned chunk at AddrHighSegRightShift[j]).
func AddrHighChunk(addrHigh int, p *Params, j int) int {
	if j < 0 || j >= len(p.AddrHighSegWidth) || j >= len(p.AddrHighSegRightShift) {
		return 0
	}
	w := p.AddrHighSegWidth[j]
	if w <= 0 {
		return 0
	}
	shift := p.AddrHighSegRightShift[j]
	return (addrHigh >> uint(shift)) & maskForBits(w)
}

// PayloadDataMSBChunk extracts the top w bits from an L-bit payload segment integer (MSB-first packing).
func PayloadDataMSBChunk(payloadInt int, L int, w int) int {
	if w <= 0 || L <= 0 || w > L {
		return 0
	}
	return (payloadInt >> (L - w)) & maskForBits(w)
}

const Caliburn_Default_Params = 0
const Primer = "TCGAAGTCAGCGTGTATTGTATG"

const Uint40Mask = (1 << 40) - 1
const Uint2Mask = (1 << 2) - 1
const Uint4Mask = (1 << 4) - 1
const Uint6Mask = (1 << 6) - 1
const Uint8Mask = (1 << 8) - 1
const Uint9Mask = (1 << 9) - 1
const Uint11Mask = (1 << 11) - 1
const Uint14Mask = (1 << 14) - 1
const Uint15Mask = (1 << 15) - 1
const Uint16Mask = (1 << 16) - 1
const ShardCountDefaultLog = 12
const ShardMask = (1 << ShardCountDefaultLog) - 1

func GlobalToLocalID(globalID int, params *Params) int {
	if params.AddrHighBits == 0 {
		return globalID
	}
	return globalID & ((1 << params.AddrLowBits) - 1)
}

func GlobalToAddrHigh(globalID int, params *Params) int {
	if params.AddrHighBits == 0 {
		return 0
	}
	return globalID >> params.AddrLowBits
}
