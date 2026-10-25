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
	"Caliburn/tools/rs14"
	"Caliburn/tools/rs8"
	"fmt"
)

func defaultRSCode() string {
	return "rs-8"
}

const defaultRSMaxPackageNum = 255
const defaultRSCodeLen = 8
const rs14MaxPackageNum = rs14.DefaultNSize
const rs14CodeLen = 14

func isSupportedRSCodeByRouter(code string) bool {
	switch code {
	case "rs-8":
		return true
	case "rs-14":
		return true
	default:
		return false
	}
}

func maxPackageNumForRSCodeByRouter(code string) (int, error) {
	switch code {
	case "rs-8":
		return defaultRSMaxPackageNum, nil
	case "rs-14":
		return rs14MaxPackageNum, nil
	default:
		return 0, fmt.Errorf("unsupported RS code %q", code)
	}
}

func codeLenForRSCodeByRouter(code string) (int, error) {
	switch code {
	case "rs-8":
		return defaultRSCodeLen, nil
	case "rs-14":
		return rs14CodeLen, nil
	default:
		return 0, fmt.Errorf("unsupported RS code %q", code)
	}
}

func requireByteCodeLen(params *Params, context string) {
	if params.CodeLen != defaultRSCodeLen {
		panic(fmt.Sprintf("%s requires CodeLen=%d for byte-path backend, got %d (RSCode=%s)", context, defaultRSCodeLen, params.CodeLen, params.RSCode))
	}
}

func bitsToUint14Symbols(bits []int, pad bool) []uint16 {
	if len(bits) == 0 {
		return []uint16{}
	}
	if !pad && len(bits)%rs14CodeLen != 0 {
		panic(fmt.Sprintf("bitsToUint14Symbols requires bit length multiple of 14, got %d", len(bits)))
	}
	symbolsLen := len(bits) / rs14CodeLen
	if len(bits)%rs14CodeLen != 0 {
		symbolsLen++
	}
	symbols := make([]uint16, symbolsLen)
	for i := 0; i < symbolsLen; i++ {
		var val uint16
		for j := 0; j < rs14CodeLen; j++ {
			idx := i*rs14CodeLen + j
			if idx >= len(bits) {
				break
			}
			if bits[idx] != 0 {
				val |= (1 << uint(j))
			}
		}
		symbols[i] = val
	}
	return symbols
}

func uint14SymbolsToBits(symbols []uint16) []int {
	bits := make([]int, len(symbols)*rs14CodeLen)
	for i, symbol := range symbols {
		val := symbol
		for j := 0; j < rs14CodeLen; j++ {
			bits[i*rs14CodeLen+j] = int((val >> uint(j)) & 1)
		}
	}
	return bits
}

// addParityBitsByParams applies RS parity on bit stream using payload bit width from params.
func addParityBitsByParams(contentBits []int, payloadBits int, suppseq int, params *Params) []int {
	switch normalizeRSCode(params.RSCode) {
	case "rs-8":
		requireByteCodeLen(params, "addParityBitsByParams")
		return Bytes2Bits(addParityFlatByParams(Bits2Bytes(contentBits), payloadBits/8, suppseq, params))
	case "rs-14":
		symbolsPerStrand := symbolsPerStrandByBits(payloadBits, params, "addParityBitsByParams")
		symbols := bitsToUint14Symbols(contentBits, true)
		return uint14SymbolsToBits(rs14.AddParityFlat(symbols, symbolsPerStrand, suppseq))
	default:
		panic("unsupported RSCode: " + params.RSCode)
	}
}

// addParityFlatByParams routes encode-side package RS parity by params.RSCode.
func addParityFlatByParams(content []byte, bytesPerStrand, suppseq int, params *Params) []byte {
	switch normalizeRSCode(params.RSCode) {
	case "rs-8":
		requireByteCodeLen(params, "addParityFlatByParams")
		return rs8.AddParityFlat(content, bytesPerStrand, suppseq)
	default:
		panic("unsupported RSCode: " + params.RSCode)
	}
}

// recoverPackageColumnsByParams routes package-column RS decode by params.RSCode.
func recoverPackageColumnsByParams(strands [][]byte, erasures []int, suppseq int, params *Params) ([][]byte, bool) {
	switch normalizeRSCode(params.RSCode) {
	case "rs-8":
		requireByteCodeLen(params, "recoverPackageColumnsByParams")
		return rs8.RecoverPackageColumns(strands, erasures, suppseq)
	default:
		panic("unsupported RSCode: " + params.RSCode)
	}
}

func flattenStrandsByParams(strands [][]byte, params *Params) []byte {
	switch normalizeRSCode(params.RSCode) {
	case "rs-8":
		requireByteCodeLen(params, "flattenStrandsByParams")
		return rs8.FlattenStrands(strands)
	default:
		panic("unsupported RSCode: " + params.RSCode)
	}
}

func recoverPackageFlatByParams(flat []byte, bytesPerStrand int, erasures []int, suppseq int, params *Params) ([]byte, bool) {
	switch normalizeRSCode(params.RSCode) {
	case "rs-8":
		requireByteCodeLen(params, "recoverPackageFlatByParams")
		return rs8.RecoverPackageFlat(flat, bytesPerStrand, erasures, suppseq)
	default:
		panic("unsupported RSCode: " + params.RSCode)
	}
}

func recoverPackagesFlatByParams(bytes []byte, bytesPerStrand, suppseq, blockNum int, exist []bool, cutoff bool, params *Params) ([]byte, bool, []bool, int) {
	switch normalizeRSCode(params.RSCode) {
	case "rs-8":
		requireByteCodeLen(params, "recoverPackagesFlatByParams")
		return rs8.RecoverPackagesFlat(bytes, bytesPerStrand, suppseq, blockNum, exist, cutoff)
	default:
		panic("unsupported RSCode: " + params.RSCode)
	}
}

func bytesPerStrandByParams(payloadBits int, params *Params, context string) int {
	symbolsPerStrand := symbolsPerStrandByBits(payloadBits, params, context)
	switch normalizeRSCode(params.RSCode) {
	case "rs-8":
		requireByteCodeLen(params, context)
		return symbolsPerStrand
	case "rs-14":
		panic(context + " uses byte-path and is not valid for rs-14")
	default:
		panic("unsupported RSCode: " + params.RSCode)
	}
}

// addParityContentByParams applies RS parity on flat content using payload bit width from params.
func addParityContentByParams(content []byte, payloadBits int, suppseq int, params *Params) []byte {
	if normalizeRSCode(params.RSCode) == "rs-14" {
		panic("addParityContentByParams is byte-path only; use addParityBitsByParams for rs-14")
	}
	bytesPerStrand := bytesPerStrandByParams(payloadBits, params, "addParityContentByParams")
	return addParityFlatByParams(content, bytesPerStrand, suppseq, params)
}

// recoverPackageBitsByParams decodes one package from packed block bits.
func recoverPackageBitsByParams(packageBits []int, payloadBits int, erasures []int, suppseq int, params *Params) ([]int, bool) {
	switch normalizeRSCode(params.RSCode) {
	case "rs-8":
		bytesPerStrand := bytesPerStrandByParams(payloadBits, params, "recoverPackageBitsByParams")
		flat := Bits2Bytes(packageBits)
		recoveredFlat, ok := recoverPackageFlatByParams(flat, bytesPerStrand, erasures, suppseq, params)
		if !ok {
			return nil, false
		}
		return Bytes2Bits(recoveredFlat), true
	case "rs-14":
		symbolsPerStrand := symbolsPerStrandByBits(payloadBits, params, "recoverPackageBitsByParams")
		flat := bitsToUint14Symbols(packageBits, false)
		recoveredFlat, ok := rs14.RecoverPackageFlat(flat, symbolsPerStrand, erasures, suppseq)
		if !ok {
			return nil, false
		}
		return uint14SymbolsToBits(recoveredFlat), true
	default:
		panic("unsupported RSCode: " + params.RSCode)
	}
}

// recoverPackagesBitsByParams decodes all packages from packed block bits.
func recoverPackagesBitsByParams(bits []int, payloadBits int, suppseq, blockNum int, exist []bool, cutoff bool, params *Params) ([]int, bool, []bool, int) {
	switch normalizeRSCode(params.RSCode) {
	case "rs-8":
		bytesPerStrand := bytesPerStrandByParams(payloadBits, params, "recoverPackagesBitsByParams")
		flat := Bits2Bytes(bits)
		recoveredFlat, allRecovered, packageRecovered, recoveredCount := recoverPackagesFlatByParams(
			flat, bytesPerStrand, suppseq, blockNum, exist, cutoff, params,
		)
		return Bytes2Bits(recoveredFlat), allRecovered, packageRecovered, recoveredCount
	case "rs-14":
		symbolsPerStrand := symbolsPerStrandByBits(payloadBits, params, "recoverPackagesBitsByParams")
		flat := bitsToUint14Symbols(bits, false)
		recoveredFlat, allRecovered, packageRecovered, recoveredCount := rs14.RecoverPackagesFlat(
			flat, symbolsPerStrand, suppseq, blockNum, exist, cutoff,
		)
		return uint14SymbolsToBits(recoveredFlat), allRecovered, packageRecovered, recoveredCount
	default:
		panic("unsupported RSCode: " + params.RSCode)
	}
}

func payloadBitsToDataBytesByParams(payloadBits []int, strandPayloadBits int, params *Params) []byte {
	switch normalizeRSCode(params.RSCode) {
	case "rs-8":
		bytesPerStrand := bytesPerStrandByParams(strandPayloadBits, params, "payloadBitsToDataBytesByParams")
		return Bits2Bytes(payloadBits)[:bytesPerStrand]
	case "rs-14":
		panic("payloadBitsToDataBytesByParams should not be used per-strand for rs-14; use bit aggregation path")
	default:
		panic("unsupported RSCode: " + params.RSCode)
	}
}

func pkgCountFromBlockNumByParams(blockNum int, params *Params) int {
	switch normalizeRSCode(params.RSCode) {
	case "rs-8":
		return rs8.PkgCountFromBlockNum(blockNum)
	case "rs-14":
		return rs14.PkgCountFromBlockNum(blockNum)
	default:
		panic("unsupported RSCode: " + params.RSCode)
	}
}

func pkgStrandsCountByParams(pkgIdx, blockNum int, params *Params) int {
	switch normalizeRSCode(params.RSCode) {
	case "rs-8":
		return rs8.PkgStrandsCount(pkgIdx, blockNum)
	case "rs-14":
		return rs14.PkgStrandsCount(pkgIdx, blockNum)
	default:
		panic("unsupported RSCode: " + params.RSCode)
	}
}

func pkgDataCountByParams(pkgIdx, blockNum int, params *Params) int {
	switch normalizeRSCode(params.RSCode) {
	case "rs-8":
		return rs8.PkgDataCount(pkgIdx, blockNum, params.Suppseq)
	case "rs-14":
		return rs14.PkgDataCount(pkgIdx, blockNum, params.Suppseq)
	default:
		panic("unsupported RSCode: " + params.RSCode)
	}
}
