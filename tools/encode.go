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

import (
	"sync"
	"sync/atomic"
)

type Block struct {
	BlockID int
	Hash    []int
	Payload []int
}

func (b Block) DeepCopy() Block {
	hashCopy := make([]int, len(b.Hash))
	copy(hashCopy, b.Hash)
	payloadCopy := make([]int, len(b.Payload))
	copy(payloadCopy, b.Payload)
	return Block{
		BlockID: b.BlockID,
		Hash:    hashCopy,
		Payload: payloadCopy,
	}
}

// BlockPayloadHashEqual returns true if payload and hash segments match (BlockID ignored).
func BlockPayloadHashEqual(a, b Block) bool {
	if len(a.Payload) != len(b.Payload) {
		return false
	}
	for i := range a.Payload {
		if a.Payload[i] != b.Payload[i] {
			return false
		}
	}
	// Default-mode compressed decode may persist payload-only blocks with empty hash.
	if len(a.Hash) == 0 || len(b.Hash) == 0 {
		return true
	}
	if len(a.Hash) != len(b.Hash) {
		return false
	}
	for i := range a.Hash {
		if a.Hash[i] != b.Hash[i] {
			return false
		}
	}
	return true
}

func PackBitsToInt(bits []int) int {
	res := 0
	for i := 0; i < len(bits); i++ {
		res = (res << 1) | (bits[i] & 1)
	}
	return res
}

func UnpackIntToBits(val int, length int) []int {
	res := make([]int, length)
	for i := length - 1; i >= 0; i-- {
		res[i] = val & 1
		val >>= 1
	}
	return res
}

func UnpackIntToBitsLSB(val int, length int) []int {
	res := make([]int, length)
	for i := 0; i < length; i++ {
		res[i] = val & 1
		val >>= 1
	}
	return res
}

func BitsintoBlocksWithBaseSmallArchive(bits []int, params *Params, blockIDBase int) []Block {
	BlockNum := (len(bits) + params.PayloadLen - 1) / params.PayloadLen
	newbits := make([]int, params.PayloadLen*BlockNum)
	for i := 0; i < len(newbits); i++ {
		if i < len(bits) {
			newbits[i] = bits[i]
		} else {
			newbits[i] = 0
		}
	}

	Data := make([]Block, BlockNum)
	for i := 0; i < BlockNum; i++ {
		bits_temp := newbits[i*params.PayloadLen : (i+1)*params.PayloadLen]
		Data[i].BlockID = blockIDBase + i
		Data[i].Payload = make([]int, len(params.PayloadLenSet))
		sum := 0
		for j := 0; j < len(params.PayloadLenSet); j++ {
			Data[i].Payload[j] = PackBitsToInt(bits_temp[sum : sum+params.PayloadLenSet[j]])
			sum += params.PayloadLenSet[j]
		}

		Data[i].Hash = make([]int, len(params.HashLenSet))
		Data[i].Hash[0] = Hash0Payload(Data[i].BlockID, Data[i].Payload, params)

		for j := 1; j < len(params.HashLenSet); j++ {
			if params.HashLenSet[j] == 0 {
				continue
			}
			Data[i].Hash[j] = HashIndex(Data[i].BlockID, Data[i].Payload, j, params)
		}
	}
	return Data
}

func BitsintoBlocksSmallArchive(bits []int, params *Params) []Block {
	return BitsintoBlocksWithBaseSmallArchive(bits, params, 0)
}

func CreateNewBlock(blockID int, params *Params) Block {
	var res Block
	res.BlockID = blockID
	res.Payload = make([]int, len(params.PayloadLenSet))
	res.Hash = make([]int, len(params.HashLenSet))
	return res
}

func BlocksintoBitsSmallArchive(Data []Block, blocknum int, params *Params) (bits []int) {
	bits = make([]int, blocknum*params.PayloadLen)
	for i := 0; i < len(Data); i++ {
		if Data[i].BlockID >= 0 && Data[i].BlockID < blocknum {
			flat := UnpackPayloadToFlatSmallArchive(Data[i].Payload, params)
			for j := 0; j < params.PayloadLen; j++ {
				bits[Data[i].BlockID*params.PayloadLen+j] = flat[j]
			}
		}
	}
	return
}

func InitPattern(p int) string {
	temp := []rune(Primer)
	res := temp[len(temp)-p:]
	return string(res)
}

const pairNucMultiplier uint64 = 0x9E3779B97F4A7C15

// PairSyncInfoMask extracts depth(9) | localID(15) from Hypothesis.Info1.
// GC is deliberately outside this low-24-bit seed field.
const PairSyncInfoMask uint64 = (1 << 24) - 1

func PairSyncInfo(depth, localID int) uint64 {
	return uint64((depth & Uint9Mask) | ((localID & Uint15Mask) << 9))
}

// removeLatestPairBit clears the newest payload bit and returns its value. The caller adds the bit
// back as a two-step offset on the A,C,T,G cycle, guaranteeing disjoint next candidate pairs for
// sibling payload paths while the rest of the full prefix still participates in the Horner mix.
func removeLatestPairBit(word uint64, dataCount int) (uint64, int) {
	if dataCount <= 0 {
		return word, 0
	}
	shift := uint(63 - ((dataCount - 1) & 63))
	bit := int((word >> shift) & 1)
	return word ^ (uint64(bit) << shift), bit
}

// PairNucStart1/2/3 use a small fixed-width Horner mix. Every input is multiplied at least once
// before the high two bits are selected; decoder variants call their matching static form.
func PairNucStart1(b0, syncInfo uint64, dataCount int) int {
	var latest int
	b0, latest = removeLatestPairBit(b0, dataCount)
	h := b0*pairNucMultiplier + syncInfo
	h ^= h >> 33
	h *= pairNucMultiplier
	return (int(h>>62) + (latest << 1)) & 3
}

func PairNucStart2(b0, b1, syncInfo uint64, dataCount int) int {
	latest := 0
	if dataCount > 64 {
		b1, latest = removeLatestPairBit(b1, dataCount)
	} else {
		b0, latest = removeLatestPairBit(b0, dataCount)
	}
	h := b0*pairNucMultiplier + b1
	h = h*pairNucMultiplier + syncInfo
	h ^= h >> 33
	h *= pairNucMultiplier
	return (int(h>>62) + (latest << 1)) & 3
}

func PairNucStart3(b0, b1, b2, syncInfo uint64, dataCount int) int {
	latest := 0
	if dataCount > 128 {
		b2, latest = removeLatestPairBit(b2, dataCount)
	} else if dataCount > 64 {
		b1, latest = removeLatestPairBit(b1, dataCount)
	} else {
		b0, latest = removeLatestPairBit(b0, dataCount)
	}
	h := b0*pairNucMultiplier + b1
	h = h*pairNucMultiplier + b2
	h = h*pairNucMultiplier + syncInfo
	h ^= h >> 33
	h *= pairNucMultiplier
	return (int(h>>62) + (latest << 1)) & 3
}

func pairFromStart(start int) (rune, rune) {
	return Int2Nuc(start), Int2Nuc((start + 1) & 3)
}

func extendPairFromStart(start int, forbid rune) (rune, rune) {
	var c1, c2 rune
	n := 0
	for i := 0; i < 4; i++ {
		c := Int2Nuc((i + start) & 3)
		if c != forbid {
			if n == 0 {
				c1 = c
				n = 1
			} else {
				return c1, c
			}
		}
	}
	return c1, c2
}

// GenNextC applies biological constraints to a precomputed A,C,T,G cycle start.
func GenNextC(gc, depth int, pattern int, pairStart int, params *Params) (c1, c2 rune) {

	if params.ExcludePatterns {
		Exclude := CheckMotifs(pattern, params)

		if len(Exclude) == 1 {
			return extendPairFromStart(pairStart, Exclude[0])
		} else if len(Exclude) == 2 {
			n := 0
			var a rune
			for i := 0; i < 4; i++ {
				c := Int2Nuc(i)
				if !Existance(c, Exclude) {
					if n == 0 {
						a = c
						n = 1
					} else {
						return a, c
					}
				}
			}
		} else if len(Exclude) == 3 {
			for i := 0; i < 4; i++ {
				c := Int2Nuc(i)
				if !Existance(c, Exclude) {
					return c, c
				}
			}
		}
	}

	homo, withhomo := CheckHomopolymerPattern(pattern, params)
	if withhomo {
		return extendPairFromStart(pairStart, homo)
	}

	at := depth - gc
	symbol := JudgeGC(gc, at, params)
	if symbol == 1 {
		return 'G', 'C'
	} else if symbol == 0 {
		return 'A', 'T'
	}

	return pairFromStart(pairStart)
}

// 0: too much gc - add at; 1: too much at - add gc; -1: no need for balance
func JudgeGC(gc, at int, params *Params) int {
	total := gc + at
	if total == 0 {
		return -1
	}
	if gc*params.GCmaxDen > total*params.GCmaxNum {
		return 0
	}
	if gc*params.GCminDen < total*params.GCminNum {
		return 1
	}
	return -1
}

type pairPrefix struct {
	words     [3]uint64
	dataCount int
}

func (p *pairPrefix) start(depth, localID int, params *Params) int {
	syncInfo := PairSyncInfo(depth, localID)
	switch params.PayloadWordCount {
	case 1:
		return PairNucStart1(p.words[0], syncInfo, p.dataCount)
	case 2:
		return PairNucStart2(p.words[0], p.words[1], syncInfo, p.dataCount)
	case 3:
		return PairNucStart3(p.words[0], p.words[1], p.words[2], syncInfo, p.dataCount)
	default:
		panic("unsupported payload word count")
	}
}

func (p *pairPrefix) append(bit int) {
	p.words[p.dataCount>>6] |= uint64(bit&1) << uint(63-(p.dataCount&63))
	p.dataCount++
}

// emitBits writes nbits nucleotides, one per input bit. Only payload bits join pairPrefix; hash
// bits are deterministic from the payload and therefore do not need separate path storage.
func emitBits(runes []rune, bits []int, nbits int, gc, at, index int,
	localID int, Pattern []rune, params *Params, isData bool, prefix *pairPrefix) ([]rune, int, int, int) {
	for i := 0; i < nbits; i++ {
		bit := 0
		if i < len(bits) {
			bit = bits[i]
		}
		start := prefix.start(gc+at, localID, params)
		nc1, nc2 := GenNextC(gc, gc+at, Runes2Pattern(Pattern, params), start, params)
		var thisC rune
		if bit == 0 {
			thisC = nc1
		} else {
			thisC = nc2
		}
		if thisC == 'G' || thisC == 'C' {
			gc++
		} else {
			at++
		}
		runes[index] = thisC
		Pattern = append(Pattern[1:], thisC)
		if isData {
			prefix.append(bit)
		}
		index++
	}
	return Pattern, gc, at, index
}

// New layout: [Payload_1,Hash_1] [Payload_2,Hash_2] ... Payload_0, Hash_0
func Block2DNASmallArchive(input Block, params *Params) string {
	Pattern := []rune(InitPattern(params.PreviousNuc))
	runes := make([]rune, params.MaxDepth)
	gc, at, index := 0, 0, 0
	var prefix pairPrefix

	payloadBits := func(k int) []int {
		if len(input.Payload) == 0 {
			return nil
		}
		return UnpackIntToBits(input.Payload[k], params.PayloadLenSet[k])
	}
	hashBits := func(k int) []int {
		if len(input.Hash) == 0 {
			return nil
		}
		return UnpackIntToBitsLSB(input.Hash[k], params.HashLenSet[k])
	}

	for k := 1; k < len(params.HashLenSet); k++ {
		Pattern, gc, at, index = emitBits(runes, payloadBits(k), params.PayloadLenSet[k], gc, at, index, input.BlockID, Pattern, params, true, &prefix)
		Pattern, gc, at, index = emitBits(runes, hashBits(k), params.HashLenSet[k], gc, at, index, input.BlockID, Pattern, params, false, &prefix)
	}
	Pattern, gc, at, index = emitBits(runes, payloadBits(0), params.PayloadLenSet[0], gc, at, index, input.BlockID, Pattern, params, true, &prefix)
	_, _, _, _ = emitBits(runes, hashBits(0), params.HashLenSet[0], gc, at, index, input.BlockID, Pattern, params, false, &prefix)

	return string(runes)
}

// New layout: [Payload_1,Hash_1] [Payload_2,Hash_2] ... Payload_0, Hash_0
func BlockBits(input Block, params *Params) []int {
	res := make([]int, 0, params.MaxDepth)

	appendPayload := func(k int) {
		if k < len(input.Payload) {
			res = append(res, UnpackIntToBits(input.Payload[k], params.PayloadLenSet[k])...)
		} else {
			res = append(res, make([]int, params.PayloadLenSet[k])...)
		}
	}
	appendHash := func(k int) {
		if k < len(input.Hash) {
			res = append(res, UnpackIntToBitsLSB(input.Hash[k], params.HashLenSet[k])...)
		} else {
			res = append(res, make([]int, params.HashLenSet[k])...)
		}
	}

	for k := 1; k < len(params.HashLenSet); k++ {
		appendPayload(k)
		appendHash(k)
	}
	appendPayload(0)
	appendHash(0)

	return res
}

func BitsToInt(bits []int) int {
	res := 0
	for i := 0; i < len(bits); i++ {
		res += (bits[i] << i)
	}
	return res
}

// Encode converts each block to a DNA strand. When threads > 1 and blocknum > 1,
// Block2DNASmallArchive runs in parallel over block indices. Default-mode file encode does not use
// this: EncodeFile schedules one worker per output part instead.
func EncodeSmallArchive(Data []Block, params *Params, threads int) []string {
	blocknum := len(Data)
	dna := make([]string, blocknum)
	if threads <= 1 || blocknum <= 1 {
		for i := 0; i < blocknum; i++ {
			dna[i] = Block2DNASmallArchive(Data[i], params)
		}
		return dna
	}
	w := threads
	if w > blocknum {
		w = blocknum
	}
	var wg sync.WaitGroup
	var next atomic.Int64
	wg.Add(w)
	for i := 0; i < w; i++ {
		go func() {
			defer wg.Done()
			for {
				j := int(next.Add(1)) - 1
				if j >= blocknum {
					return
				}
				dna[j] = Block2DNASmallArchive(Data[j], params)
			}
		}()
	}
	wg.Wait()
	return dna
}

var int2nucTable = [4]rune{'A', 'C', 'T', 'G'}

func Int2Nuc(a int) rune {
	if uint(a) < 4 {
		return int2nucTable[a]
	}
	return 'N'
}

var nuc2intTable [128]int

func init() {
	for i := range nuc2intTable {
		nuc2intTable[i] = -1
	}
	nuc2intTable['A'] = 0
	nuc2intTable['C'] = 1
	nuc2intTable['T'] = 2
	nuc2intTable['G'] = 3
}

func Nuc2Int(a rune) int {
	if uint(a) < 128 {
		return nuc2intTable[a]
	}
	return -1
}

func GenRevString(s string) string {
	temp := []rune(s)
	res := make([]rune, len(temp))
	for i := 0; i < len(temp); i++ {
		if temp[len(temp)-1-i] == 'A' {
			res[i] = 'T'
		} else if temp[len(temp)-1-i] == 'T' {
			res[i] = 'A'
		} else if temp[len(temp)-1-i] == 'C' {
			res[i] = 'G'
		} else if temp[len(temp)-1-i] == 'G' {
			res[i] = 'C'
		}

	}
	return string(res)

}

func BitsintoBlocks(bits []int, params *Params) []Block {
	return BitsintoBlocksWithBase(bits, params, 0)
}

func BitsintoBlocksWithBase(bits []int, params *Params, blockIDBase int) []Block {
	dataPayloadLen := params.PayloadLen - params.AddrHighBits
	BlockNum := (len(bits) + dataPayloadLen - 1) / dataPayloadLen
	newbits := make([]int, dataPayloadLen*BlockNum)
	for i := 0; i < len(newbits); i++ {
		if i < len(bits) {
			newbits[i] = bits[i]
		}
	}

	Data := make([]Block, BlockNum)
	for i := 0; i < BlockNum; i++ {
		dataBits := newbits[i*dataPayloadLen : (i+1)*dataPayloadLen]
		globalID := blockIDBase + i
		Data[i].BlockID = globalID
		localID := GlobalToLocalID(globalID, params)
		addrHigh := GlobalToAddrHigh(globalID, params)

		Data[i].Payload = make([]int, len(params.PayloadLenSet))
		dataOff := 0
		for j := 0; j < len(params.PayloadLenSet); j++ {
			segLen := params.PayloadLenSet[j]
			w := 0
			if j < len(params.AddrHighSegWidth) {
				w = params.AddrHighSegWidth[j]
			}
			if w > 0 {
				part := AddrHighChunk(addrHigh, params, j)
				addrBits := UnpackIntToBits(part, w)
				dataCount := segLen - w
				combined := make([]int, segLen)
				copy(combined, addrBits)
				copy(combined[w:], dataBits[dataOff:dataOff+dataCount])
				Data[i].Payload[j] = PackBitsToInt(combined)
				dataOff += dataCount
			} else {
				Data[i].Payload[j] = PackBitsToInt(dataBits[dataOff : dataOff+segLen])
				dataOff += segLen
			}
		}

		Data[i].Hash = make([]int, len(params.HashLenSet))
		Data[i].Hash[0] = Hash0Payload(localID, Data[i].Payload, params)
		for j := 1; j < len(params.HashLenSet); j++ {
			if params.HashLenSet[j] == 0 {
				continue
			}
			Data[i].Hash[j] = HashIndex(localID, Data[i].Payload, j, params)
		}
	}
	return Data
}

func Block2DNA(input Block, params *Params) string {
	Pattern := []rune(InitPattern(params.PreviousNuc))
	runes := make([]rune, params.MaxDepth)
	gc, at, index := 0, 0, 0
	localID := GlobalToLocalID(input.BlockID, params)
	var prefix pairPrefix

	payloadBits := func(k int) []int {
		if len(input.Payload) == 0 {
			return nil
		}
		return UnpackIntToBits(input.Payload[k], params.PayloadLenSet[k])
	}
	hashBits := func(k int) []int {
		if len(input.Hash) == 0 {
			return nil
		}
		return UnpackIntToBitsLSB(input.Hash[k], params.HashLenSet[k])
	}

	for k := 1; k < len(params.HashLenSet); k++ {
		Pattern, gc, at, index = emitBits(runes, payloadBits(k), params.PayloadLenSet[k], gc, at, index, localID, Pattern, params, true, &prefix)
		Pattern, gc, at, index = emitBits(runes, hashBits(k), params.HashLenSet[k], gc, at, index, localID, Pattern, params, false, &prefix)
	}
	Pattern, gc, at, index = emitBits(runes, payloadBits(0), params.PayloadLenSet[0], gc, at, index, localID, Pattern, params, true, &prefix)
	_, _, _, _ = emitBits(runes, hashBits(0), params.HashLenSet[0], gc, at, index, localID, Pattern, params, false, &prefix)

	return string(runes)
}

func BlocksintoBits(Data []Block, blocknum int, params *Params) (bits []int) {
	dataPayloadLen := params.PayloadLen - params.AddrHighBits
	bits = make([]int, blocknum*dataPayloadLen)
	for i := 0; i < len(Data); i++ {
		if Data[i].BlockID >= 0 && Data[i].BlockID < blocknum {
			flat := UnpackPayloadToFlat(Data[i].Payload, params)
			for j := 0; j < dataPayloadLen; j++ {
				bits[Data[i].BlockID*dataPayloadLen+j] = flat[j]
			}
		}
	}
	return
}

func UnpackPayloadToFlat(payload []int, params *Params) []int {
	dataPayloadLen := params.PayloadLen - params.AddrHighBits
	flat := make([]int, dataPayloadLen)
	offset := 0
	for i := 0; i < len(params.PayloadLenSet); i++ {
		allBits := UnpackIntToBits(payload[i], params.PayloadLenSet[i])
		w := 0
		if i < len(params.AddrHighSegWidth) {
			w = params.AddrHighSegWidth[i]
		}
		if w > 0 {
			dataBits := allBits[w:]
			copy(flat[offset:], dataBits)
			offset += len(dataBits)
		} else {
			copy(flat[offset:], allBits)
			offset += len(allBits)
		}
	}
	return flat
}

// Encode uses Block2DNA. EncodeFile calls this
// with threads=1; parallelism is across parts, not blocks inside a part.
func Encode(Data []Block, params *Params, threads int) []string {
	blocknum := len(Data)
	dna := make([]string, blocknum)
	if threads <= 1 || blocknum <= 1 {
		for i := 0; i < blocknum; i++ {
			dna[i] = Block2DNA(Data[i], params)
		}
		return dna
	}
	w := threads
	if w > blocknum {
		w = blocknum
	}
	var wg sync.WaitGroup
	var next atomic.Int64
	wg.Add(w)
	for i := 0; i < w; i++ {
		go func() {
			defer wg.Done()
			for {
				j := int(next.Add(1)) - 1
				if j >= blocknum {
					return
				}
				dna[j] = Block2DNA(Data[j], params)
			}
		}()
	}
	wg.Wait()
	return dna
}

func Calgc(dna []string) []float64 {
	res := make([]float64, len(dna))
	for i := 0; i < len(dna); i++ {
		at := 0
		gc := 0
		temp := []rune(dna[i])
		for j := 0; j < len(temp); j++ {
			if temp[j] == 'A' || temp[j] == 'T' {
				at++
			} else {
				gc++
			}
		}
		res[i] = float64(gc) / float64(at+gc)
	}
	return res
}
