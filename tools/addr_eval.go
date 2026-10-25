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
	"bufio"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

// AddrEval runs only the first decode round of the preset (no RS) and scores each
// noisy read's decoded address against the origin row in its Add_Error header (index_Unknown_<row>).
// Origin row r is block r, so a read is address-correct when it decodes to its own origin row.
func AddrEval(dataDir string, threads int, params *Params) {
	totalStart := time.Now()
	meta, err := LoadDecodeMeta(DecodeMetaFile(dataDir))
	if err != nil || meta.BlockNum <= 0 {
		fmt.Printf("AddrEval: DecodeMeta missing or invalid: %v\n", err)
		return
	}
	addManifest, err := LoadSequencePartsManifest(AddErrorPartsManifestFile(dataDir))
	if err != nil || len(addManifest.Parts) == 0 {
		fmt.Printf("AddrEval: Add_Error parts manifest missing (run AddNoise first): %v\n", err)
		return
	}
	rowCount := addManifest.TotalRows
	if rowCount <= 0 {
		for _, p := range addManifest.Parts {
			rowCount += p.Count
		}
	}
	totalBlocks := meta.BlockNum

	if len(params.DecodeWmax) == 0 {
		fmt.Println("AddrEval: preset has no decode rounds")
		return
	}
	evalParams := *params
	evalParams.AfterRoundRSSchedule = make([]bool, len(params.DecodeWmax))
	evalParams.KeepSuspicious = false

	set := &IDtobeDecode{}
	if err := set.InitDiskBacked(totalBlocks, rowCount, &evalParams, dataDir); err != nil {
		fmt.Printf("AddrEval: open block parts: %v\n", err)
		return
	}
	defer set.CloseBlockParts()
	set.rowDecodedID = make([]int32, rowCount)
	for i := range set.rowDecodedID {
		set.rowDecodedID[i] = -1
	}

	wmax, edmax, bucketK := params.DecodeWmax[0], params.DecodeEDmax[0], params.DecodePenaltyBucketK[0]
	fmt.Printf("──── Round 1 only (Wmax=%d, EDmax=%d, BucketK=%d), no RS ────\n", wmax, edmax, bucketK)
	decodeRoundInMemory(dataDir, threads, wmax, edmax, bucketK, set, true, addManifest)
	decodeElapsed := time.Since(totalStart)
	if err := set.FlushBlockParts(); err != nil {
		fmt.Printf("AddrEval: flush decoded blocks: %v\n", err)
		return
	}

	var total, shortDropped, decoded, correct int
	for _, p := range addManifest.Parts {
		ids, nReads, err := readFastaRowOrigins(ResolveDataFile(dataDir, p.File))
		if err != nil {
			fmt.Printf("AddrEval: read %s: %v\n", p.File, err)
			return
		}
		total += nReads
		shortDropped += nReads - len(ids)
		for i, origin := range ids {
			row := p.StartRow + i
			if row >= rowCount {
				break
			}
			got := set.rowDecodedID[row]
			if got < 0 {
				continue
			}
			decoded++
			if int(got) == origin {
				correct++
			}
		}
	}
	wrong := decoded - correct
	innerFailed := total - shortDropped - decoded
	successDecoding, precision, correctOverTotal := 0.0, 0.0, 0.0
	if total > 0 {
		successDecoding = float64(decoded) / float64(total)
		correctOverTotal = float64(correct) / float64(total)
	}
	if decoded > 0 {
		precision = float64(correct) / float64(decoded)
	}
	payloadCorrect, payloadPrecision, payloadErr := addrEvalPayloadPrecision(dataDir, meta, params, decoded)
	if payloadErr != nil {
		fmt.Printf("AddrEval: payload precision: %v\n", payloadErr)
		return
	}

	fmt.Println("============== Address Eval (no RS) ==============")
	fmt.Printf("  Total blocks:        %d\n", totalBlocks)
	fmt.Printf("  Noisy reads:         %d\n", total)
	fmt.Printf("  Short reads dropped: %d\n", shortDropped)
	fmt.Printf("  Inner decode failed: %d\n", innerFailed)
	fmt.Printf("  Decoded reads:       %d\n", decoded)
	fmt.Printf("  Address correct:     %d\n", correct)
	fmt.Printf("  Address wrong:       %d\n", wrong)
	fmt.Printf("  Success decoding:    %.6f (decoded / total)\n", successDecoding)
	fmt.Printf("  Address precision:   %.6f (correct / decoded)\n", precision)
	fmt.Printf("  Payload correct:     %d\n", payloadCorrect)
	fmt.Printf("  Payload precision:   %.6f (fully-correct payload / decoded)\n", payloadPrecision)
	fmt.Printf("  Correct / total:     %.6f\n", correctOverTotal)
	fmt.Printf("  Decode time:         %s\n", decodeElapsed)
	fmt.Printf("RESULT_CSV total=%d,short_dropped=%d,inner_failed=%d,valid=%d,correct=%d,wrong=%d,success_decoding=%.6f,address_precision=%.6f,payload_correct=%d,payload_precision=%.6f,correct_over_total=%.6f,decode_s=%.3f\n",
		total, shortDropped, innerFailed, decoded, correct, wrong, successDecoding, precision, payloadCorrect, payloadPrecision, correctOverTotal, decodeElapsed.Seconds())
}

// addrEvalPayloadPrecision compares every decoded block with the exact payload generated from the
// original input. A decoded sequence contributes one only when its complete payload is identical.
// AddrEval starts from an empty output directory, so decoded blocks and successfully decoded reads
// are one-to-one except for address collisions; collisions conservatively count as payload errors.
func addrEvalPayloadPrecision(dataDir string, meta DecodeMeta, params *Params, decodedReads int) (int, float64, error) {
	if meta.InputPath == "" {
		return 0, 0, fmt.Errorf("DecodeMeta has no inputPath")
	}
	br, err := newChunkBitReader(meta.InputPath, meta.FileLen)
	if err != nil {
		return 0, 0, err
	}
	defer br.close()

	blocknum := meta.BlockNum
	maxPkg := maxPackageNumByParams(params)
	pkgNum := PkgCountFromBlockNumByParams(blocknum, params)
	dataPayloadLen := params.PayloadLen - params.AddrHighBits
	partCap := blockPartCap(params)
	stride := payloadStride(params)
	var cache *partBlockCache
	curPart := -1
	payloadCorrect := 0

	for pkgIdx := 0; pkgIdx < pkgNum; pkgIdx++ {
		startID := pkgIdx * maxPkg
		strands := PkgStrandsCount(pkgIdx, blocknum, params)
		dataCount := PkgDataCount(pkgIdx, blocknum, params)
		dataBits := br.readBits(dataCount * dataPayloadLen)
		truthBits := dataBits
		if params.Suppseq > 0 {
			truthBits = addParityBitsByParams(dataBits, dataPayloadLen, params.Suppseq, params)
		}

		partIdx := partIndexForBlock(startID, partCap)
		if partIdx != curPart || cache == nil {
			curPart = partIdx
			cache, err = loadPartBlockCache(BlocksPartPath(dataDir, partIdx), stride, partCap, partIdx)
			if err != nil {
				if os.IsNotExist(err) {
					cache = newPartBlockCache(partIdx*partCap, partCap, stride)
				} else {
					return 0, 0, err
				}
			}
		}

		for j := 0; j < strands; j++ {
			bid := startID + j
			got, ok := cache.CompressedBlock(bid)
			if !ok {
				continue
			}
			want := CompressedBlock{
				BlockID:      bid,
				PayloadWords: buildTruthCompressedPayloadWords(truthBits, j*dataPayloadLen, dataPayloadLen, bid, params),
			}
			if compressedPayloadEqual(got, want) {
				payloadCorrect++
			}
		}
	}

	precision := 0.0
	if decodedReads > 0 {
		precision = float64(payloadCorrect) / float64(decodedReads)
	}
	return payloadCorrect, precision, nil
}

// readFastaRowOrigins returns the origin row of every read ReadFastaRaw would keep (same order,
// same >50 length filter) plus the number of reads in the file.
func readFastaRowOrigins(path string) (ids []int, nReads int, err error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, 0, err
	}
	defer f.Close()
	const prefix = ">index_Unknown_"
	origin := -1
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := sc.Text()
		if strings.HasPrefix(line, ">") {
			origin = -1
			if strings.HasPrefix(line, prefix) {
				if v, e := strconv.Atoi(strings.TrimSpace(line[len(prefix):])); e == nil {
					origin = v
				}
			}
			continue
		}
		nReads++
		if len(line) > 50 {
			ids = append(ids, origin)
		}
	}
	return ids, nReads, sc.Err()
}
