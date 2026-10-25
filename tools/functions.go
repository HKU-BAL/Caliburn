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
	"runtime"
	"sync"
	"sync/atomic"
	"time"
)

func EncodeFile(inputfile string, outputpath string, params *Params, seqLen int, density float64, maximumseq int, presetName string, threads int) {
	os.MkdirAll(outputpath, 0755)
	_ = EnsureOutputLayout(outputpath)

	fi, err := os.Stat(inputfile)
	if err != nil {
		fmt.Printf("stat input file: %v\n", err)
		return
	}
	fileBytes := int(fi.Size())
	dataPayloadLen := params.PayloadLen - params.AddrHighBits
	symbolsPerStrand := symbolsPerStrandByBits(dataPayloadLen, params, "EncodeFile")
	suppseq := params.Suppseq
	if threads <= 0 {
		threads = 1
	}

	in, err := os.Open(inputfile)
	if err != nil {
		fmt.Printf("open input file: %v\n", err)
		return
	}
	defer in.Close()

	chunkBytes := params.BatchMaxDataBytes
	if chunkBytes <= 0 {
		chunkBytes = 1 << 20
	}

	// One worker owns one part (RS + pack + Block2DNA + write). Threads schedule parts,
	// not blocks inside a part — that is where the encode time actually is.
	jobs := planEncodeParts(fileBytes, chunkBytes, maximumseq, params)
	workerN := threads
	if workerN > len(jobs) {
		workerN = len(jobs)
	}

	counts := make([]int, len(jobs))
	var next atomic.Int64
	var firstErr atomic.Value
	var wg sync.WaitGroup
	wg.Add(workerN)
	for w := 0; w < workerN; w++ {
		go func() {
			defer wg.Done()
			for {
				i := int(next.Add(1) - 1)
				if i >= len(jobs) {
					return
				}
				nseq, e := encodeOnePart(in, jobs[i], OriginPartPath(outputpath, jobs[i].partIdx), params)
				if e != nil {
					firstErr.CompareAndSwap(nil, e)
					return
				}
				counts[i] = nseq
			}
		}()
	}
	wg.Wait()
	if v := firstErr.Load(); v != nil {
		fmt.Printf("encode part: %v\n", v.(error))
		return
	}

	totalBlocks := 0
	totalSeqs := 0
	manifest := SequencePartsManifest{Version: 1}
	for i, job := range jobs {
		totalBlocks += job.expectedBlocks
		totalSeqs += counts[i]
		manifest.Parts = append(manifest.Parts, SequencePart{
			File:     OriginPartRel(job.partIdx),
			Count:    counts[i],
			StartRow: totalSeqs - counts[i],
		})
	}

	manifest.TotalRows = totalSeqs
	_ = SaveSequencePartsManifest(OriginPartsManifestFile(outputpath), manifest)

	dataBlocks := totalBlocks
	rsBlocks := 0
	pacNum := 0
	if suppseq > 0 {
		pacNum = PkgCountFromBlockNumByParams(totalBlocks, params)
		rsBlocks = suppseq * pacNum
		dataBlocks = totalBlocks - rsBlocks
	}

	pkgN := PkgCountFromBlockNumByParams(totalBlocks, params)
	_ = SaveDecodeMeta(DecodeMetaFile(outputpath), DecodeMeta{
		Preset:       presetName,
		BlockNum:     totalBlocks,
		FileLen:      fileBytes,
		Suppseq:      params.Suppseq,
		InputPath:    inputfile,
		PkgRecovered: make([]bool, pkgN),
	})

	fmt.Println("================== Encode ==================")
	fmt.Printf("  Input file:       %s (%d bytes)\n", inputfile, fileBytes)
	fmt.Printf("  Symbols/strand:   %d (CodeLen=%d, data only)\n", symbolsPerStrand, params.CodeLen)
	fmt.Printf("  AddrHighBits:     %d\n", params.AddrHighBits)
	fmt.Printf("  AddrLowBits:      %d\n", params.AddrLowBits)
	fmt.Printf("  Data blocks:      %d\n", dataBlocks)
	if suppseq > 0 {
		fmt.Printf("  RS packages:      %d\n", pacNum)
		fmt.Printf("  RS blocks:        %d\n", rsBlocks)
	}
	fmt.Printf("  Total strands:    %d\n", totalSeqs)
	if totalSeqs > 0 {
		fmt.Printf("  Net Density:      %.2f bits/nt (raw %.2f × %d/%d)\n",
			NetDensity(density, dataBlocks, totalSeqs), density, dataBlocks, totalSeqs)
	}
	fmt.Printf("  Batch cap:        %d bytes/chunk, %d packages/chunk, <=%d strands/chunk\n",
		params.BatchMaxDataBytes, params.BatchPackages, params.BatchMaxStrands)
	fmt.Printf("  Threads:          %d (one part per worker)\n", threads)
	fmt.Printf("  Output parts:     %d (%s/part-*)\n", len(manifest.Parts), OriginDirName)
	fmt.Println("=====================================================")
}

func File2Bits(content string, params *Params) []int {
	bytes := File2bytes(content)
	bits := Bytes2Bits(bytes)
	dataPayloadLen := params.PayloadLen - params.AddrHighBits
	if params.Suppseq > 0 {
		bits = addParityBitsByParams(bits, dataPayloadLen, params.Suppseq, params)
	}
	return bits
}

func AddNoise(filepath string, Delrate, Insrate, ErrorRate, LossRate float64, threads int) {
	AddNoiseWithMode(filepath, Delrate, Insrate, ErrorRate, LossRate, threads, "per-seq-random")
}

func AddNoiseWithMode(filepath string, Delrate, Insrate, ErrorRate, LossRate float64, threads int, mode string) {
	switch normalizeAddNoiseMode(mode) {
	case "per-seq-random":
		addNoiseWithMutator(filepath, Delrate, Insrate, ErrorRate, LossRate, threads, "per-seq-random",
			func(seq string, seqID int, subrate, delrate, insrate, errrate float64) string {
				return addErrorForSeqDeterministic(seq, seqID, subrate, delrate, insrate, errrate)
			})
	case "random":
		addNoiseWithMutator(filepath, Delrate, Insrate, ErrorRate, LossRate, threads, "random",
			func(seq string, seqID int, subrate, delrate, insrate, errrate float64) string {
				return addErrorForSeqPerPosRandom(seq, seqID, subrate, delrate, insrate)
			})
	default:
		fmt.Printf("Unsupported AddNoise mode %q (supported: per-seq-random, random)\n", mode)
	}
}

func addNoiseWithMutator(
	filepath string,
	Delrate, Insrate, ErrorRate, LossRate float64,
	threads int,
	modeLabel string,
	mutator func(seq string, seqID int, subrate, delrate, insrate, errrate float64) string,
) {
	Subrate := ErrorRate - Delrate - Insrate
	if Subrate < 0 {
		Subrate = 0
	}
	_ = EnsureOutputLayout(filepath)
	originManifest, err := LoadSequencePartsManifest(OriginPartsManifestFile(filepath))
	if err != nil {
		// Fallback for a legacy single-file output layout.
		AddNoiseSmallArchiveWithMode(filepath, Delrate, Insrate, ErrorRate, LossRate, threads, modeLabel)
		return
	}
	partCount := len(originManifest.Parts)
	if partCount == 0 {
		return
	}
	if threads <= 0 {
		threads = 1
	}

	finalFiles := make([]*os.File, partCount)
	finalWriters := make([]*bufio.Writer, partCount)
	destMu := make([]sync.Mutex, partCount)
	for p := 0; p < partCount; p++ {
		outPath := AddErrorPartPath(filepath, p)
		f, e := os.Create(outPath)
		if e != nil {
			fmt.Printf("create addnoise part: %v\n", e)
			return
		}
		finalFiles[p] = f
		finalWriters[p] = bufio.NewWriter(f)
	}
	defer func() {
		for i := 0; i < partCount; i++ {
			if finalWriters[i] != nil {
				_ = finalWriters[i].Flush()
			}
			if finalFiles[i] != nil {
				_ = finalFiles[i].Close()
			}
		}
	}()

	partOutputCounts := make([]int, partCount)
	var totalInput, totalOutput atomic.Int64

	workerN := threads
	if workerN > partCount {
		workerN = partCount
	}
	var next atomic.Int64
	var wg sync.WaitGroup
	wg.Add(workerN)
	for w := 0; w < workerN; w++ {
		go func() {
			defer wg.Done()
			for {
				srcIdx := int(next.Add(1) - 1)
				if srcIdx >= partCount {
					return
				}
				sp := originManifest.Parts[srcIdx]
				seqs := ReadFastaRaw(ResolveDataFile(filepath, sp.File))
				totalInput.Add(int64(len(seqs)))
				for i := 0; i < len(seqs); i++ {
					globalRow := sp.StartRow + i
					if !SeqKeepAfterLoss(globalRow, LossRate) {
						continue
					}
					seedBase := splitMix64(uint64(globalRow) ^ seqLossSeedBase)
					targetPart := fastRange64(splitMix64(seedBase^0x55AA55AA), partCount)
					mutated := mutator(seqs[i], globalRow, Subrate, Delrate, Insrate, ErrorRate)
					destMu[targetPart].Lock()
					_, _ = finalWriters[targetPart].WriteString(fmt.Sprintf(">index_Unknown_%d\n%s\n", globalRow, mutated))
					partOutputCounts[targetPart]++
					destMu[targetPart].Unlock()
					totalOutput.Add(1)
				}
			}
		}()
	}
	wg.Wait()

	inCount := int(totalInput.Load())
	outCount := int(totalOutput.Load())
	lostCount := inCount - outCount

	addManifest := SequencePartsManifest{Version: 1, TotalRows: outCount}
	rowStart := 0
	for p := 0; p < partCount; p++ {
		addManifest.Parts = append(addManifest.Parts, SequencePart{
			File:     AddErrorPartRel(p),
			Count:    partOutputCounts[p],
			StartRow: rowStart,
		})
		rowStart += partOutputCounts[p]
	}
	_ = SaveSequencePartsManifest(AddErrorPartsManifestFile(filepath), addManifest)

	fmt.Println("================ Add Noise =================")
	fmt.Printf("  Source parts:      %d\n", partCount)
	fmt.Printf("  Original seqs:     %d\n", inCount)
	fmt.Printf("  Lost seqs:         %d (%.2f%%)\n", lostCount, float64(lostCount)*100/float64(max(inCount, 1)))
	fmt.Printf("  Remaining seqs:    %d\n", outCount)
	fmt.Printf("  Threads:           %d (one source part per worker)\n", threads)
	fmt.Printf("  Mode:              %s\n", modeLabel)
	fmt.Printf("  Error rates:       sub=%.2f%% ins=%.2f%% del=%.2f%% (total=%.2f%%)\n",
		Subrate*100, Insrate*100, Delrate*100, ErrorRate*100)
	fmt.Printf("  Output parts:      %s/part-*\n", AddErrorDirName)
	fmt.Println("===========================================================")
}

func countRowDecodeDone(set *IDtobeDecode) int {
	return set.rowDone.count()
}

func decodeRowPlan(filepath string) (usePartDecode bool, manifest SequencePartsManifest, rowCount int) {
	_, errorName := Genfilename(filepath)
	m, err := LoadSequencePartsManifest(AddErrorPartsManifestFile(filepath))
	if err == nil && len(m.Parts) > 0 {
		usePartDecode = true
		manifest = m
		rowCount = m.TotalRows
		if rowCount <= 0 {
			for _, p := range m.Parts {
				rowCount += p.Count
			}
		}
		return
	}
	seqs := ReadFastaRaw(errorName)
	return false, SequencePartsManifest{}, len(seqs)
}

func saveRowDonePartStates(dataDir string, set *IDtobeDecode, manifest SequencePartsManifest) error {
	for _, p := range manifest.Parts {
		if p.Count <= 0 {
			continue
		}
		buf := set.rowDone.packRange(p.StartRow, p.Count)
		if err := writeBitRangeFile(PartRowStateFile(dataDir, p.File), buf); err != nil {
			return err
		}
	}
	return nil
}

func applyRowDonePartStates(set *IDtobeDecode, dataDir string, manifest SequencePartsManifest) {
	for _, p := range manifest.Parts {
		if p.Count <= 0 {
			continue
		}
		data, err := readBitRangeFile(ResolvePartStateFile(dataDir, p.File))
		if err != nil {
			continue
		}
		set.rowDone.unpackRange(p.StartRow, data, p.Count)
	}
}

func applySingleFileRowState(set *IDtobeDecode, dataDir string) {
	data, err := readBitRangeFile(LocalRowStateFile(dataDir))
	if err != nil {
		return
	}
	set.rowDone.unpackRange(0, data, set.RowCount())
}

func persistDecodeProgress(dataDir string, meta DecodeMeta, set *IDtobeDecode, pkgRecovered []bool, usePartDecode bool, addManifest SequencePartsManifest) {
	_ = set.FlushBlockParts()
	if usePartDecode {
		_ = saveRowDonePartStates(dataDir, set, addManifest)
	} else {
		_ = writeBitRangeFile(LocalRowStateFile(dataDir), set.rowDone.packRange(0, set.RowCount()))
	}
	_ = SaveDecodeMeta(DecodeMetaFile(dataDir), DecodeMeta{
		Preset:       meta.Preset,
		BlockNum:     meta.BlockNum,
		FileLen:      meta.FileLen,
		Suppseq:      meta.Suppseq,
		InputPath:    meta.InputPath,
		PkgRecovered: pkgRecovered,
	})
}

func loadRowFlags(set *IDtobeDecode, dataDir string, usePartDecode bool, manifest SequencePartsManifest) {
	if usePartDecode {
		applyRowDonePartStates(set, dataDir, manifest)
		return
	}
	applySingleFileRowState(set, dataDir)
}

func decodeRoundInMemory(filepath string, threads int, Wmax int, EDmax int, maxPenaltyBuckets int, set *IDtobeDecode, usePartDecode bool, manifest SequencePartsManifest) {
	_, errorName := Genfilename(filepath)
	if usePartDecode {
		for _, p := range manifest.Parts {
			seqs := ReadFastaRaw(ResolveDataFile(filepath, p.File))
			Decode_ParallelWithOffset(seqs, p.StartRow, Wmax, threads, EDmax, maxPenaltyBuckets, set, set.params)
		}
		return
	}
	errSeqs := ReadFastaRaw(errorName)
	Decode_Parallel(errSeqs, Wmax, threads, EDmax, maxPenaltyBuckets, set, set.params)
}

func afterRoundRSInMemory(set *IDtobeDecode, threads int, params *Params, rsMissingThreshold int, pkgRecovered []bool) int {
	if set != nil && set.sink != nil {
		if err := set.sink.flush(); err != nil {
			fmt.Printf("  [After-round RS] flush: %v\n", err)
		}
		return afterRoundRSByParts(set, threads, params, rsMissingThreshold, pkgRecovered)
	}
	blocknum := set.MaxID
	blocksBefore := countDecodedBlocks(set, blocknum)
	pkgNum := PkgCountFromBlockNumByParams(blocknum, params)

	type pkgResult struct {
		PkgIdx      int
		Recovered   bool
		AllBlocks   []CompressedBlock
		ZeroMissing bool
	}

	candidates := make([]int, 0, pkgNum)
	maxPkg := maxPackageNumByParams(params)
	missLim := rsMissingThreshold
	if missLim <= 0 {
		missLim = params.Suppseq
	}
	for pkgIdx := 0; pkgIdx < pkgNum; pkgIdx++ {
		if pkgRecovered[pkgIdx] {
			continue
		}
		missing := set.PackageErasureCount(pkgIdx, maxPkg)
		if missing > missLim {
			continue
		}
		candidates = append(candidates, pkgIdx)
	}

	rsStart := time.Now()
	results := make([]pkgResult, len(candidates))
	workerMax := threads
	if workerMax <= 0 {
		workerMax = 1
	}
	if workerMax > len(candidates) {
		workerMax = len(candidates)
	}
	sem := make(chan struct{}, workerMax)
	var wg sync.WaitGroup
	wg.Add(len(candidates))
	for ci, pkgIdx := range candidates {
		sem <- struct{}{}
		go func(ci int, pkgIdx int) {
			defer wg.Done()
			defer func() { <-sem }()
			res := pkgResult{PkgIdx: pkgIdx}

			missing := set.PackageErasureCount(pkgIdx, maxPkg)
			allRecoveredBlocks, _, ok := TryToRecoverSinglePackage(set, pkgIdx, params)
			if !ok {
				res.ZeroMissing = (missing == 0)
				results[ci] = res
				return
			}

			res.Recovered = true
			res.AllBlocks = allRecoveredBlocks
			results[ci] = res
		}(ci, pkgIdx)
	}
	wg.Wait()
	rsElapsed := time.Since(rsStart)

	recoveredPkgs := 0
	for _, res := range results {
		if res.Recovered {
			pkgRecovered[res.PkgIdx] = true
			recoveredPkgs++
			for _, rb := range res.AllBlocks {
				set.OverwriteCompressedDataBlock(rb)
			}
		} else if res.ZeroMissing {
			pkgRecovered[res.PkgIdx] = true
		}
	}

	// Reported even when nothing was recovered: a failed attempt costs the same as a successful one,
	// so staying silent would hide the whole RS phase from the round timings.
	if len(candidates) > 0 {
		fmt.Printf("  [After-round RS] %d/%d packages recovered from %d attempted in %v (%d workers)\n",
			recoveredPkgs, pkgNum, len(candidates), rsElapsed.Round(time.Millisecond), workerMax)
	}
	if recoveredPkgs > 0 {
		blocksAfter := countDecodedBlocks(set, blocknum)
		fmt.Printf("  [After-round RS] decoded blocks: %d -> %d (+%d)\n",
			blocksBefore, blocksAfter, blocksAfter-blocksBefore)
	}
	return recoveredPkgs
}

func CompressedBlocksintoBits(data []CompressedBlock, blocknum int, params *Params) []int {
	dataPayloadLen := params.PayloadLen - params.AddrHighBits
	bits := make([]int, blocknum*dataPayloadLen)
	for i := 0; i < len(data); i++ {
		if data[i].BlockID < 0 || data[i].BlockID >= blocknum {
			continue
		}
		payload := unpackWordsToPayloadSegs(data[i].PayloadWords, params)
		flat := UnpackPayloadToFlat(payload, params)
		copy(bits[data[i].BlockID*dataPayloadLen:(data[i].BlockID+1)*dataPayloadLen], flat)
	}
	return bits
}

func DealWithError(filepath string, threads int, Wmax int, EDmax int, maxPenaltyBuckets int, params *Params) (int, int) {
	_, Error_Name := Genfilename(filepath)

	meta, _ := LoadDecodeMeta(DecodeMetaFile(filepath))
	blocknum := meta.BlockNum

	addManifest, merr := LoadSequencePartsManifest(AddErrorPartsManifestFile(filepath))
	usePartDecode := merr == nil && len(addManifest.Parts) > 0
	rowCount := 0
	if usePartDecode {
		rowCount = addManifest.TotalRows
		if rowCount <= 0 {
			for _, p := range addManifest.Parts {
				rowCount += p.Count
			}
		}
	} else {
		errSeqs := ReadFastaRaw(Error_Name)
		rowCount = len(errSeqs)
	}

	set := &IDtobeDecode{}
	if err := set.InitDiskBacked(blocknum, rowCount, params, filepath); err != nil {
		fmt.Printf("open block parts: %v\n", err)
		return blocknum, 0
	}
	defer set.CloseBlockParts()
	loadRowFlags(set, filepath, usePartDecode, addManifest)

	seq0 := countRowDecodeDone(set)
	blocks0 := countDecodedBlocks(set, blocknum)

	now := time.Now()
	if usePartDecode {
		for _, p := range addManifest.Parts {
			seqs := ReadFastaRaw(ResolveDataFile(filepath, p.File))
			Decode_ParallelWithOffset(seqs, p.StartRow, Wmax, threads, EDmax, maxPenaltyBuckets, set, params)
		}
	} else {
		errSeqs := ReadFastaRaw(Error_Name)
		Decode_Parallel(errSeqs, Wmax, threads, EDmax, maxPenaltyBuckets, set, params)
	}
	decodeTime := time.Since(now)

	seq1 := countRowDecodeDone(set)
	blocks1 := countDecodedBlocks(set, blocknum)
	_ = saveCompressedBlocksFromSet(filepath, set, blocknum, params)

	persistDecodeProgress(filepath, meta, set, meta.PkgRecovered, usePartDecode, addManifest)

	fmt.Printf("  Decode: seqs %d -> %d / %d, blocks %d -> %d\n", seq0, seq1, rowCount, blocks0, blocks1)
	fmt.Printf("  Decode total:     %s\n", decodeTime)

	decoded := blocks1
	fail := blocknum - decoded
	if fail < 0 {
		fail = 0
	}
	return fail, decoded
}

func afterRoundRS(filepath string, threads int, params *Params, rsMissingThreshold int) {
	meta, _ := LoadDecodeMeta(DecodeMetaFile(filepath))
	usePartDecode, addManifest, rowLen := decodeRowPlan(filepath)
	set := &IDtobeDecode{}
	if err := set.InitDiskBacked(meta.BlockNum, rowLen, params, filepath); err != nil {
		fmt.Printf("  [After-round RS] open parts: %v\n", err)
		return
	}
	defer set.CloseBlockParts()
	loadRowFlags(set, filepath, usePartDecode, addManifest)
	pkgNum := PkgCountFromBlockNumByParams(meta.BlockNum, params)
	pkgRecovered := make([]bool, pkgNum)
	for i := 0; i < len(meta.PkgRecovered) && i < pkgNum; i++ {
		pkgRecovered[i] = meta.PkgRecovered[i]
	}
	if afterRoundRSInMemory(set, threads, params, rsMissingThreshold, pkgRecovered) > 0 {
		persistDecodeProgress(filepath, meta, set, pkgRecovered, usePartDecode, addManifest)
	}
}

func DecodeWithEDmax(filepath string, threads int, params *Params, saveEachRound bool) {
	totalStart := time.Now()
	meta, _ := LoadDecodeMeta(DecodeMetaFile(filepath))
	totalBlocks := meta.BlockNum
	usePartDecode, addManifest, rowCount := decodeRowPlan(filepath)

	set := &IDtobeDecode{}
	if err := set.InitDiskBacked(totalBlocks, rowCount, params, filepath); err != nil {
		fmt.Printf("open block parts: %v\n", err)
		return
	}
	defer set.CloseBlockParts()
	loadRowFlags(set, filepath, usePartDecode, addManifest)
	if params.KeepSuspicious {
		suspicious, err := LoadPartSuspiciousSet(filepath, addManifest)
		if err != nil {
			fmt.Printf("load suspicious results: %v\n", err)
			return
		}
		set.suspicious = suspicious
		suspicious.MarkRowsDone(set.SetRowDone)
	}

	pkgNum := PkgCountFromBlockNumByParams(totalBlocks, params)
	pkgRecovered := make([]bool, pkgNum)
	for i := 0; i < len(meta.PkgRecovered) && i < pkgNum; i++ {
		pkgRecovered[i] = meta.PkgRecovered[i]
	}

	decodeWmax := params.DecodeWmax
	decodeEDmax := params.DecodeEDmax
	decodeBucketK := params.DecodePenaltyBucketK

	numRounds := len(decodeWmax)
	afterRoundRSSchedule := params.AfterRoundRSSchedule
	rsThSched := params.RSMissingThresholdRound

	type roundConfig struct {
		Name    string
		Wmax    int
		EDmax   int
		BucketK int
		Threads int
	}
	rounds := make([]roundConfig, numRounds)
	for i := 0; i < numRounds; i++ {
		rounds[i] = roundConfig{
			Name:    fmt.Sprintf("Round %d", i+1),
			Wmax:    decodeWmax[i],
			EDmax:   decodeEDmax[i],
			BucketK: decodeBucketK[i],
			Threads: RoundThreadCount(threads, params.DecodeThreads, i),
		}
	}

	fmt.Printf("  PoW:               %v\n", params.PoW)
	fmt.Printf("  Total rounds:      %d\n", numRounds)
	fmt.Printf("  Addressing: %v\n", params.AddrHighBits > 0)
	fmt.Printf("  AddrHighBits:      %d\n", params.AddrHighBits)
	fmt.Printf("  AddrLowBits:       %d\n", params.AddrLowBits)
	fmt.Printf("  After RS / round:  %s\n", formatBoolSlice(afterRoundRSSchedule))
	fmt.Printf("  Save each round:   %v\n", saveEachRound)

	var fail int
	for ri, r := range rounds {
		fmt.Printf("──── %s (Wmax=%d, EDmax=%d, BucketK=%d, Threads=%d) ────\n", r.Name, r.Wmax, r.EDmax, r.BucketK, r.Threads)
		roundStart := time.Now()
		seq0 := countRowDecodeDone(set)
		blocks0 := countDecodedBlocks(set, totalBlocks)
		now := time.Now()
		decodeRoundInMemory(filepath, r.Threads, r.Wmax, r.EDmax, r.BucketK, set, usePartDecode, addManifest)
		if set.suspicious != nil && set.suspicious.Err() != nil {
			fmt.Printf("write suspicious results: %v\n", set.suspicious.Err())
			return
		}
		decodeTime := time.Since(now)
		seq1 := countRowDecodeDone(set)
		blocks1 := countDecodedBlocks(set, totalBlocks)
		fmt.Printf("  Decode: seqs %d -> %d / %d, blocks %d -> %d\n", seq0, seq1, rowCount, blocks0, blocks1)
		fmt.Printf("  Decode total:     %s\n", decodeTime)

		if set.suspicious != nil {
			passes := 1
			forceLast := false
			if ri == len(rounds)-1 {
				passes = 3
				forceLast = true
			}
			stats := set.suspicious.Resolve(
				passes,
				forceLast,
				set.BlockDecoded,
				func(candidate DecodeCandidate) { set.UpdateDataBlock(candidate.Block()) },
				set.SetRowDone,
			)
			fmt.Printf("  Suspicious: filled=%d forced=%d reset=%d remaining=%d (passes=%d)\n",
				stats.Filled, stats.Forced, stats.Reset, stats.Remaining, passes)
		}
		if params.Suppseq > 0 && afterRoundRSSchedule[ri] {
			_ = afterRoundRSInMemory(set, r.Threads, params, rsThSched[ri], pkgRecovered)
		}
		fail = totalBlocks - countDecodedBlocks(set, totalBlocks)
		if fail < 0 {
			fail = 0
		}

		if saveEachRound {
			_ = saveCompressedBlocksFromSet(filepath, set, totalBlocks, params)
			persistDecodeProgress(filepath, meta, set, pkgRecovered, usePartDecode, addManifest)
		}

		fmt.Printf("  Round time:       %s\n", time.Since(roundStart))
		if fail == 0 {
			fmt.Println("  All blocks filled, skipping remaining rounds.")
			break
		}
	}

	_ = saveCompressedBlocksFromSet(filepath, set, totalBlocks, params)
	persistDecodeProgress(filepath, meta, set, pkgRecovered, usePartDecode, addManifest)
	fmt.Printf("  Total decode:       %s\n", time.Since(totalStart))
}

func compressedPayloadEqual(a CompressedBlock, b CompressedBlock) bool {
	return a.BlockID == b.BlockID && a.PayloadWords == b.PayloadWords
}

func appendBitToWords(words *[4]uint64, bitPos *int, bit int) {
	if bit == 1 {
		idx := *bitPos / 64
		off := *bitPos % 64
		if idx >= 0 && idx < len(words) {
			words[idx] |= uint64(1) << uint(63-off)
		}
	}
	*bitPos = *bitPos + 1
}

func buildTruthCompressedPayloadWords(dataBits []int, dataStart int, dataPayloadLen int, blockID int, params *Params) [4]uint64 {
	addrHigh := GlobalToAddrHigh(blockID, params)
	var words [4]uint64
	bitPos := 0
	dataOff := 0
	for k := 0; k < len(params.PayloadLenSet); k++ {
		segLen := params.PayloadLenSet[k]
		w := 0
		if k < len(params.AddrHighSegWidth) {
			w = params.AddrHighSegWidth[k]
		}
		if w > 0 {
			part := AddrHighChunk(addrHigh, params, k)
			for b := w - 1; b >= 0; b-- {
				appendBitToWords(&words, &bitPos, (part>>b)&1)
			}
			dataCount := segLen - w
			for j := 0; j < dataCount; j++ {
				idx := dataStart + dataOff + j
				if idx >= 0 && idx < dataStart+dataPayloadLen && idx < len(dataBits) {
					appendBitToWords(&words, &bitPos, dataBits[idx]&1)
				} else {
					appendBitToWords(&words, &bitPos, 0)
				}
			}
			dataOff += dataCount
		} else {
			for j := 0; j < segLen; j++ {
				idx := dataStart + dataOff + j
				if idx >= 0 && idx < dataStart+dataPayloadLen && idx < len(dataBits) {
					appendBitToWords(&words, &bitPos, dataBits[idx]&1)
				} else {
					appendBitToWords(&words, &bitPos, 0)
				}
			}
			dataOff += segLen
		}
	}
	return words
}

type compressedPartIter struct {
	dataDir    string
	manifest   CompressedBlockPartsManifest
	blocknum   int
	partIdx    int
	reader     *CompressedBlockStreamReader
	lastBlock  int
	readerOpen bool
}

func newCompressedPartIter(dataDir string, manifest CompressedBlockPartsManifest, blocknum int) *compressedPartIter {
	return &compressedPartIter{
		dataDir:    dataDir,
		manifest:   manifest,
		blocknum:   blocknum,
		partIdx:    0,
		lastBlock:  -1,
		readerOpen: false,
	}
}

func (it *compressedPartIter) next() (CompressedBlock, bool) {
	for {
		if it.partIdx >= len(it.manifest.Parts) {
			return CompressedBlock{}, false
		}
		if !it.readerOpen {
			partFile := ResolveDataFile(it.dataDir, it.manifest.Parts[it.partIdx].File)
			r, err := OpenCompressedBlockStream(partFile)
			if err != nil {
				it.partIdx = len(it.manifest.Parts)
				return CompressedBlock{}, false
			}
			it.reader = r
			it.readerOpen = true
		}
		b, ok, err := it.reader.Next()
		if err != nil {
			_ = it.reader.Close()
			it.partIdx = len(it.manifest.Parts)
			it.readerOpen = false
			return CompressedBlock{}, false
		}
		if !ok {
			_ = it.reader.Close()
			it.readerOpen = false
			it.reader = nil
			it.partIdx++
			continue
		}
		if b.BlockID < 0 || b.BlockID >= it.blocknum {
			continue
		}
		if b.BlockID <= it.lastBlock {
			continue
		}
		it.lastBlock = b.BlockID
		return b, true
	}
}

func (it *compressedPartIter) close() {
	if it != nil && it.readerOpen && it.reader != nil {
		_ = it.reader.Close()
		it.readerOpen = false
		it.reader = nil
	}
}

type chunkBitReader struct {
	file         *os.File
	remainBytes  int // <0 means unlimited
	pendingBits  []int
	readBufBytes int
}

func newChunkBitReader(path string, fileLen int) (*chunkBitReader, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	remain := -1
	if fileLen > 0 {
		remain = fileLen
	}
	return &chunkBitReader{
		file:         f,
		remainBytes:  remain,
		pendingBits:  make([]int, 0, 1<<20),
		readBufBytes: 1 << 20,
	}, nil
}

func (r *chunkBitReader) close() {
	if r != nil && r.file != nil {
		_ = r.file.Close()
	}
}

func (r *chunkBitReader) fillPendingUntil(needBits int) {
	for len(r.pendingBits) < needBits {
		if r.remainBytes == 0 {
			break
		}
		toRead := r.readBufBytes
		if r.remainBytes > 0 && toRead > r.remainBytes {
			toRead = r.remainBytes
		}
		if toRead <= 0 {
			break
		}
		buf := make([]byte, toRead)
		n, err := r.file.Read(buf)
		if n > 0 {
			bits := Bytes2Bits(buf[:n])
			r.pendingBits = append(r.pendingBits, bits...)
			if r.remainBytes > 0 {
				r.remainBytes -= n
			}
		}
		if err != nil || n == 0 {
			break
		}
	}
}

func (r *chunkBitReader) readBits(n int) []int {
	if n <= 0 {
		return nil
	}
	r.fillPendingUntil(n)
	out := make([]int, n)
	copyN := n
	if copyN > len(r.pendingBits) {
		copyN = len(r.pendingBits)
	}
	copy(out[:copyN], r.pendingBits[:copyN])
	if copyN > 0 {
		r.pendingBits = r.pendingBits[copyN:]
	}
	return out
}

func analysisDefault(filepath string, params *Params) {
	meta, err := LoadDecodeMeta(DecodeMetaFile(filepath))
	if err != nil || meta.BlockNum <= 0 {
		fmt.Println("Analysis: DecodeMeta missing or invalid blockNum")
		return
	}
	blocknum := meta.BlockNum
	decodedSlots := 0
	failBlocks := 0
	mistakeBlocks := 0
	correctBlocks := 0
	hasTruth := meta.InputPath != ""
	maxPkg := maxPackageNumByParams(params)
	pkgNum := PkgCountFromBlockNumByParams(blocknum, params)
	dataPayloadLen := params.PayloadLen - params.AddrHighBits
	partCap := blockPartCap(params)
	stride := payloadStride(params)
	var cache *partBlockCache
	curPart := -1
	loadPkgPart := func(pkgIdx int) {
		idx := partIndexForBlock(pkgIdx*maxPkg, partCap)
		if idx == curPart && cache != nil {
			return
		}
		curPart = idx
		c, err := loadPartBlockCache(BlocksPartPath(filepath, idx), stride, partCap, idx)
		if err != nil {
			cache = newPartBlockCache(idx*partCap, partCap, stride)
			return
		}
		cache = c
	}

	var br *chunkBitReader
	if hasTruth {
		br, err = newChunkBitReader(meta.InputPath, meta.FileLen)
		if err != nil {
			fmt.Printf("Analysis: open inputPath failed: %v\n", err)
			hasTruth = false
		}
	}
	if br != nil {
		defer br.close()
	}

	for pkgIdx := 0; pkgIdx < pkgNum; pkgIdx++ {
		startID := pkgIdx * maxPkg
		strands := PkgStrandsCount(pkgIdx, blocknum, params)
		loadPkgPart(pkgIdx)
		decodedPkg := make(map[int]CompressedBlock, strands)
		for bid := startID; bid < startID+strands; bid++ {
			if b, ok := cache.CompressedBlock(bid); ok {
				decodedPkg[bid] = b
			}
		}

		decodedInPkg := len(decodedPkg)
		decodedSlots += decodedInPkg
		failBlocks += strands - decodedInPkg

		if !hasTruth {
			continue
		}

		dataCount := PkgDataCount(pkgIdx, blocknum, params)
		dataBits := br.readBits(dataCount * dataPayloadLen)
		dataAllEqual := true
		dataAllPresent := true
		for j := 0; j < dataCount; j++ {
			bid := startID + j
			db, ok := decodedPkg[bid]
			if !ok {
				dataAllEqual = false
				dataAllPresent = false
				continue
			}
			startBit := j * dataPayloadLen
			truth := CompressedBlock{
				BlockID:      bid,
				PayloadWords: buildTruthCompressedPayloadWords(dataBits, startBit, dataPayloadLen, bid, params),
			}
			if !compressedPayloadEqual(db, truth) {
				dataAllEqual = false
			}
		}
		if dataAllEqual && dataAllPresent {
			correctBlocks += decodedInPkg
			continue
		}

		truthBits := dataBits
		if params.Suppseq > 0 {
			truthBits = addParityBitsByParams(dataBits, dataPayloadLen, params.Suppseq, params)
		}
		for j := 0; j < strands; j++ {
			bid := startID + j
			db, ok := decodedPkg[bid]
			if !ok {
				continue
			}
			startBit := j * dataPayloadLen
			tb := CompressedBlock{
				BlockID:      bid,
				PayloadWords: buildTruthCompressedPayloadWords(truthBits, startBit, dataPayloadLen, bid, params),
			}
			if compressedPayloadEqual(db, tb) {
				correctBlocks++
			} else {
				mistakeBlocks++
			}
		}
	}

	recall := 0.0
	if blocknum > 0 {
		recall = float64(decodedSlots) / float64(blocknum)
	}
	precision := 0.0
	dataRecovery := 0.0
	if hasTruth && decodedSlots > 0 {
		precision = float64(correctBlocks) / float64(decodedSlots)
	}
	if hasTruth && blocknum > 0 {
		dataRecovery = float64(correctBlocks) / float64(blocknum)
	}

	fmt.Println("============== Analysis ==============")
	fmt.Printf("  Total blocks:       %d\n", blocknum)
	fmt.Printf("  Decoded blocks:     %d\n", decodedSlots)
	fmt.Printf("  Missing block slots: %d\n", failBlocks)
	fmt.Printf("  Recall:             %.6f (decoded / total)\n", recall)
	if hasTruth {
		fmt.Printf("  Mistaken blocks:    %d\n", mistakeBlocks)
		fmt.Printf("  Correct blocks:     %d\n", correctBlocks)
		fmt.Printf("  Precision:          %.6f (correct / decoded)\n", precision)
		fmt.Printf("  Data recovery:      %.6f (correct / total)\n", dataRecovery)
	} else {
		fmt.Println("  Mistaken/Correct/Precision/Data recovery: skipped (DecodeMeta.inputPath empty)")
	}
}

func ReconstructFile(filepath string, params *Params) {
	meta, _ := LoadDecodeMeta(DecodeMetaFile(filepath))
	blocknum := meta.BlockNum
	loadedBlocks := 0
	for _, idx := range listBlockPartIndexes(filepath) {
		if cache, err := loadPartBlockCache(BlocksPartPath(filepath, idx), payloadStride(params), blockPartCap(params), idx); err == nil {
			loadedBlocks += cache.count()
		}
	}

	fmt.Println("============= Reconstruction ==============")
	fmt.Printf("  Total blocks:     %d\n", blocknum)
	fmt.Printf("  Loaded blocks:    %d\n", loadedBlocks)
	fmt.Printf("  Part workers:     %d\n", runtime.GOMAXPROCS(0))

	if err := reconstructFileByParts(filepath, runtime.GOMAXPROCS(0), blocknum, params, meta); err != nil {
		fmt.Printf("  reconstruct failed: %v\n", err)
	}
}
