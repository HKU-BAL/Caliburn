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
	"bufio"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"time"
)

func Genfilename(dataDir string) (string, string) {
	return LocalOriginFile(dataDir), LocalAddErrorFile(dataDir)
}

func normalizeAddNoiseMode(mode string) string {
	mode = strings.TrimSpace(strings.ToLower(mode))
	if mode == "" {
		return "per-seq-random"
	}
	return mode
}

func persistSmallArchiveDecodeProgress(dataDir string, meta DecodeMeta, set *IDtobeDecodeSmallArchive) {
	_ = saveLocalRowState(dataDir, set)
	_ = SaveDecodeMeta(DecodeMetaFile(dataDir), DecodeMeta{
		Preset:       meta.Preset,
		BlockNum:     meta.BlockNum,
		FileLen:      meta.FileLen,
		Suppseq:      meta.Suppseq,
		InputPath:    meta.InputPath,
		PkgRecovered: set.PkgRecoveredBools(),
	})
}

func saveLocalRowState(dataDir string, set *IDtobeDecodeSmallArchive) error {
	n := len(set.RowDecodeDone)
	buf := make([]byte, (n+7)/8)
	suspiciousRows := set.suspicious.Rows()
	for i := 0; i < n; i++ {
		if _, suspicious := suspiciousRows[i]; suspicious {
			continue
		}
		if set.RowDecodeDone[i].Load() {
			buf[i/8] |= 1 << uint(i&7)
		}
	}
	return writeBitRangeFile(LocalRowStateFile(dataDir), buf)
}

func loadLocalRowDone(dataDir string, n int) []bool {
	out := make([]bool, n)
	data, err := readBitRangeFile(LocalRowStateFile(dataDir))
	if err != nil {
		return out
	}
	for i := 0; i < n; i++ {
		if i/8 >= len(data) {
			break
		}
		if ((data[i/8] >> uint(i&7)) & 1) == 1 {
			out[i] = true
		}
	}
	return out
}

func EncodeFileSmallArchive(inputfile string, outputpath string, params *Params, seqLen int, density float64, maximumseq int, presetName string, threads int) {

	os.MkdirAll(outputpath, 0755)
	_ = EnsureOutputLayout(outputpath)

	Origin_Name, _ := Genfilename(outputpath)

	file := Readfile(inputfile)
	fileBytes := len(file)
	symbolsPerStrand := symbolsPerStrandByBits(params.PayloadLen, params, "EncodeFile")
	suppseq := params.Suppseq

	b := File2BitsSmallArchive(file, params)

	d := BitsintoBlocksSmallArchive(b, params)

	totalBlocks := len(d)
	dataBlocks := totalBlocks
	rsBlocks := 0
	pacNum := 0
	if suppseq > 0 {
		pacNum = PkgCountFromBlockNumByParams(totalBlocks, params)
		dataBlocks = totalBlocks - suppseq*pacNum
		rsBlocks = suppseq * pacNum
	}

	if maximumseq > 0 && maximumseq < len(d) {
		d = d[:maximumseq]
	}

	pkgN := PkgCountFromBlockNumByParams(len(d), params)
	_ = SaveDecodeMeta(DecodeMetaFile(outputpath), DecodeMeta{
		Preset:       presetName,
		BlockNum:     len(d),
		FileLen:      fileBytes,
		Suppseq:      params.Suppseq,
		InputPath:    inputfile,
		PkgRecovered: make([]bool, pkgN),
	})

	ori_seqs := EncodeSmallArchive(d, params, threads)

	GenFastaRaw(ori_seqs, Origin_Name)

	fmt.Println("================== Encode ==================")
	fmt.Printf("  Input file:       %s (%d bytes)\n", inputfile, fileBytes)
	fmt.Printf("  Symbols/strand:   %d (CodeLen=%d)\n", symbolsPerStrand, params.CodeLen)
	fmt.Printf("  Data blocks:      %d\n", dataBlocks)
	if suppseq > 0 {
		maxPkg := maxPackageNumByParams(params)
		fmt.Printf("  RS packages:      %d (data=%d + rs=%d per package)\n", pacNum, maxPkg-suppseq, suppseq)
		fmt.Printf("  RS blocks:        %d\n", rsBlocks)
	}
	fmt.Printf("  Total strands:    %d\n", len(d))
	if len(d) > 0 {
		fmt.Printf("  Net Density:      %.2f bits/nt (raw %.2f × %d/%d)\n",
			NetDensity(density, dataBlocks, len(d)), density, dataBlocks, len(d))
	}
	fmt.Printf("  Output:           %s\n", Origin_Name)
	fmt.Println("============================================")
}

func AddNoiseSmallArchive(filepath string, Delrate, Insrate, ErrorRate, LossRate float64, threads int) {
	AddNoiseSmallArchiveWithMode(filepath, Delrate, Insrate, ErrorRate, LossRate, threads, "per-seq-random")
}

func AddNoiseSmallArchiveWithMode(filepath string, Delrate, Insrate, ErrorRate, LossRate float64, threads int, mode string) {
	switch normalizeAddNoiseMode(mode) {
	case "per-seq-random":
		addNoisePerSeqRandom(filepath, Delrate, Insrate, ErrorRate, LossRate, threads)
	case "random":
		addNoiseRandom(filepath, Delrate, Insrate, ErrorRate, LossRate, threads)
	default:
		fmt.Printf("Unsupported AddNoise mode %q (supported: per-seq-random, random)\n", mode)
	}
}

func addNoisePerSeqRandom(filepath string, Delrate, Insrate, ErrorRate, LossRate float64, threads int) {
	_ = EnsureOutputLayout(filepath)
	Origin_Name, Error_Name := Genfilename(filepath)

	ori_seqs := ReadFastaRaw(Origin_Name)
	totalOriginal := len(ori_seqs)
	Subrate := ErrorRate - Delrate - Insrate
	if Subrate < 0 {
		Subrate = 0
	}

	keptIdx := make([]int, 0, totalOriginal)
	for i := 0; i < totalOriginal; i++ {
		if SeqKeepAfterLoss(i, LossRate) {
			keptIdx = append(keptIdx, i)
		}
	}
	lostCount := totalOriginal - len(keptIdx)

	seqs := AddErrorBoundedPerSeq(ori_seqs, keptIdx, Subrate, Delrate, Insrate, ErrorRate, threads)
	seqs = DeterministicShuffleStrings(seqs, addNoiseShuffleSeed)

	GenFastaRaw(seqs, Error_Name)

	fmt.Println("================ Add Noise =================")
	fmt.Printf("  Mode:             per-seq-random\n")
	fmt.Printf("  Original seqs:    %d\n", totalOriginal)
	fmt.Printf("  Lost seqs:        %d (%.2f%%)\n", lostCount, float64(lostCount)/float64(totalOriginal)*100)
	fmt.Printf("  Remaining seqs:   %d\n", len(seqs))
	fmt.Printf("  Threads:          %d\n", threads)
	fmt.Printf("  Error rates:      sub=%.2f%% ins=%.2f%% del=%.2f%% (total=%.2f%%)\n",
		Subrate*100, Insrate*100, Delrate*100, ErrorRate*100)
	fmt.Printf("  Output:           %s\n", Error_Name)
	fmt.Println("============================================")
}

func addNoiseRandom(filepath string, Delrate, Insrate, ErrorRate, LossRate float64, threads int) {
	_ = EnsureOutputLayout(filepath)
	Origin_Name, Error_Name := Genfilename(filepath)

	oriSeqs := ReadFastaRaw(Origin_Name)
	totalOriginal := len(oriSeqs)
	Subrate := ErrorRate - Delrate - Insrate
	if Subrate < 0 {
		Subrate = 0
	}

	keptIdx := make([]int, 0, totalOriginal)
	for i := 0; i < totalOriginal; i++ {
		if SeqKeepAfterLoss(i, LossRate) {
			keptIdx = append(keptIdx, i)
		}
	}
	lostCount := totalOriginal - len(keptIdx)

	seqs := AddErrorRandom(oriSeqs, keptIdx, Subrate, Delrate, Insrate, threads)
	seqs = DeterministicShuffleStrings(seqs, addNoiseShuffleSeed)

	GenFastaRaw(seqs, Error_Name)

	fmt.Println("================ Add Noise =================")
	fmt.Printf("  Mode:             random\n")
	fmt.Printf("  Original seqs:    %d\n", totalOriginal)
	fmt.Printf("  Lost seqs:        %d (%.2f%%)\n", lostCount, float64(lostCount)/float64(totalOriginal)*100)
	fmt.Printf("  Remaining seqs:   %d\n", len(seqs))
	fmt.Printf("  Threads:          %d\n", threads)
	fmt.Printf("  Error rates:      sub=%.2f%% ins=%.2f%% del=%.2f%% (total=%.2f%%)\n",
		Subrate*100, Insrate*100, Delrate*100, ErrorRate*100)
	fmt.Printf("  Output:           %s\n", Error_Name)
	fmt.Println("============================================")
}

func countMissingBlockSlots(meta DecodeMeta, decodedBlocks []Block) int {
	if meta.BlockNum <= 0 {
		return 0
	}
	blocknum := meta.BlockNum
	seen := make([]bool, blocknum)
	for _, b := range decodedBlocks {
		if b.BlockID >= 0 && b.BlockID < blocknum {
			seen[b.BlockID] = true
		}
	}
	missing := 0
	for i := 0; i < blocknum; i++ {
		if !seen[i] {
			missing++
		}
	}
	return missing
}

// missingBlockSlotsFromDisk returns how many indices in [0, blockNum) have no saved block.
func missingBlockSlotsFromDisk(dataDir string) int {
	meta, err := LoadDecodeMeta(DecodeMetaFile(dataDir))
	if err != nil || meta.BlockNum <= 0 {
		return 0
	}
	decodedBlocks, _ := LoadBlocks(ResolveLocalBlocksFile(dataDir))
	return countMissingBlockSlots(meta, decodedBlocks)
}

// AnalysisFailure reloads state into set and returns (missingBlockSlots, filledBlockSlots).
func AnalysisFailure(set *IDtobeDecodeSmallArchive, filepath string, params *Params) (int, int) {

	decodedBlocks, _ := LoadBlocks(ResolveLocalBlocksFile(filepath))

	meta, _ := LoadDecodeMeta(DecodeMetaFile(filepath))
	blocknum := meta.BlockNum
	_, errorName := Genfilename(filepath)
	rowLen := len(ReadFastaRaw(errorName))
	if rowLen <= 0 {
		rowLen = blocknum
	}
	rowDone := loadLocalRowDone(filepath, rowLen)
	set.InitWithBlocks(blocknum, decodedBlocks, rowLen, params, rowDone, meta.PkgRecovered)

	missing := countMissingBlockSlots(meta, decodedBlocks)
	filled := blocknum - missing
	if filled < 0 {
		filled = 0
	}
	return missing, filled
}

// finalDecodeBlockAnalysis counts undecoded block slots (missing BlockID in saved blocks),
// and when DecodeMeta.InputPath is set, compares each decoded block to ground truth from a re-encode of that file.
func finalDecodeBlockAnalysis(dataDir string, params *Params) (blocknum, failBlocks, decodedSlots, mistakeBlocks, correctBlocks int, hasTruth bool) {
	meta, err := LoadDecodeMeta(DecodeMetaFile(dataDir))
	if err != nil || meta.BlockNum <= 0 {
		return 0, 0, 0, 0, 0, false
	}
	blocknum = meta.BlockNum
	decodedByID := map[int]Block{}
	if params.AddrHighBits > 0 {
		compressedBlocks, err := loadCompressedBlocksFromDir(dataDir, params)
		if err != nil {
			fmt.Printf("Analysis: load compressed blocks failed: %v\n", err)
			return blocknum, blocknum, 0, 0, 0, false
		}
		decodedByID = make(map[int]Block, len(compressedBlocks))
		for _, cb := range compressedBlocks {
			if cb.BlockID >= 0 && cb.BlockID < blocknum {
				decodedByID[cb.BlockID] = DecompressBlockPayloadOnly(cb, params)
			}
		}
	} else {
		decodedBlocks, _ := LoadBlocks(ResolveLocalBlocksFile(dataDir))
		decodedByID = make(map[int]Block, len(decodedBlocks))
		for _, b := range decodedBlocks {
			if b.BlockID >= 0 && b.BlockID < blocknum {
				decodedByID[b.BlockID] = b
			}
		}
	}
	for id := 0; id < blocknum; id++ {
		if _, ok := decodedByID[id]; !ok {
			failBlocks++
		}
	}
	decodedSlots = blocknum - failBlocks

	if meta.InputPath == "" {
		return blocknum, failBlocks, decodedSlots, 0, 0, false
	}
	hasTruth = true
	content := Readfile(meta.InputPath)
	if meta.FileLen > 0 && meta.FileLen < len(content) {
		content = content[:meta.FileLen]
	}
	var truth []Block
	if params.AddrHighBits > 0 {
		bits := File2Bits(content, params)
		truth = BitsintoBlocks(bits, params)
	} else {
		bits := File2BitsSmallArchive(content, params)
		truth = BitsintoBlocksSmallArchive(bits, params)
	}
	for id := 0; id < blocknum; id++ {
		db, ok := decodedByID[id]
		if !ok {
			continue
		}
		if id >= len(truth) || !BlockPayloadHashEqual(db, truth[id]) {
			mistakeBlocks++
		}
	}
	correctBlocks = decodedSlots - mistakeBlocks
	return blocknum, failBlocks, decodedSlots, mistakeBlocks, correctBlocks, true
}

func countRowDecodeDoneSmallArchive(set *IDtobeDecodeSmallArchive) int {
	n := 0
	for i := 0; i < len(set.RowDecodeDone); i++ {
		if set.RowDecodeDone[i].Load() {
			n++
		}
	}
	return n
}

// func reportRSRecovery(blockCount, blocknum, rs int, packageRecovered []bool) {
// 	if rs <= 0 {
// 		return
// 	}

// 	pacNum := (blocknum + 255 - 1) / 255
// 	if packageRecovered == nil {
// 		if blockCount >= blocknum {
// 			fmt.Printf("  RS recovery: skipped (all %d blocks already available)\n", blocknum)
// 		} else {
// 			fmt.Printf("  RS recovery: attempted, but recovered 0/%d packages\n", pacNum)
// 		}
// 		return
// 	}

// 	recoveredPkgs := 0
// 	allRecovered := true
// 	for _, ok := range packageRecovered {
// 		if ok {
// 			recoveredPkgs++
// 		} else {
// 			allRecovered = false
// 		}
// 	}

// 	if allRecovered {
// 		fmt.Printf("  RS recovery: %d/%d packages (all recovered)\n", recoveredPkgs, len(packageRecovered))
// 	} else {
// 		fmt.Printf("  RS recovery: %d/%d packages (partial, %d packages left)\n",
// 			recoveredPkgs, len(packageRecovered), len(packageRecovered)-recoveredPkgs)
// 	}
// }

func FirstDecodeSmallArchive(filepath string, threads int, Wmax int, EDmax int, params *Params) (int, int) {

	set := &IDtobeDecodeSmallArchive{}

	_, Error_Name := Genfilename(filepath)

	err_seqs := ReadFastaRaw(Error_Name)
	meta, _ := LoadDecodeMeta(DecodeMetaFile(filepath))
	blocknum := meta.BlockNum
	rowDone := loadLocalRowDone(filepath, len(err_seqs))
	set.Init(blocknum, len(err_seqs), params, meta.PkgRecovered, rowDone)

	maxPenaltyBuckets := 0
	if len(params.DecodePenaltyBucketK) > 0 {
		maxPenaltyBuckets = params.DecodePenaltyBucketK[0]
	}

	seq0 := countRowDecodeDoneSmallArchive(set)
	blocks0 := len(GatherBlocksFromSet(set, blocknum))

	now := time.Now()
	Decode_ParallelSmallArchive(err_seqs, Wmax, threads, EDmax, maxPenaltyBuckets, set, params)
	decodeTime := time.Since(now)

	blocksToSave := GatherBlocksFromSet(set, blocknum)
	seq1 := countRowDecodeDoneSmallArchive(set)
	blocks1 := len(blocksToSave)
	SaveBlocks(blocksToSave, LocalBlocksFile(filepath))

	persistSmallArchiveDecodeProgress(filepath, meta, set)

	fmt.Printf("  Decode: seqs %d -> %d / %d, blocks %d -> %d\n", seq0, seq1, len(err_seqs), blocks0, blocks1)
	fmt.Printf("  Decode total:     %s\n", decodeTime)

	return AnalysisFailure(set, filepath, params)
}

func DealWithErrorSmallArchive(filepath string, threads int, Wmax int, EDmax int, maxPenaltyBuckets int, params *Params, suspicious *SuspiciousSet) (int, int) {
	_, Error_Name := Genfilename(filepath)

	meta, _ := LoadDecodeMeta(DecodeMetaFile(filepath))
	blocknum := meta.BlockNum

	loadedBlocks, _ := LoadBlocks(ResolveLocalBlocksFile(filepath))

	err_seqs := ReadFastaRaw(Error_Name)

	rowDone := loadLocalRowDone(filepath, len(err_seqs))

	set := &IDtobeDecodeSmallArchive{}
	set.InitWithBlocks(blocknum, loadedBlocks, len(err_seqs), params, rowDone, meta.PkgRecovered)
	set.suspicious = suspicious
	if suspicious != nil {
		suspicious.MarkRowsDone(func(row int, done bool) {
			if row >= 0 && row < len(set.RowDecodeDone) {
				set.RowDecodeDone[row].Store(done)
			}
		})
	}

	seq0 := countRowDecodeDoneSmallArchive(set)
	blocks0 := len(GatherBlocksFromSet(set, blocknum))

	now := time.Now()
	Decode_ParallelSmallArchive(err_seqs, Wmax, threads, EDmax, maxPenaltyBuckets, set, params)
	decodeTime := time.Since(now)

	blocksToSave := GatherBlocksFromSet(set, blocknum)
	seq1 := countRowDecodeDoneSmallArchive(set)
	blocks1 := len(blocksToSave)
	SaveBlocks(blocksToSave, LocalBlocksFile(filepath))

	persistSmallArchiveDecodeProgress(filepath, meta, set)

	fmt.Printf("  Decode: seqs %d -> %d / %d, blocks %d -> %d\n", seq0, seq1, len(err_seqs), blocks0, blocks1)
	fmt.Printf("  Decode total:     %s\n", decodeTime)

	fail, decoded := AnalysisFailure(set, filepath, params)
	return fail, decoded
}

func resolveSuspiciousSmallArchive(filepath string, params *Params, suspicious *SuspiciousSet, passes int, forceLast bool) SuspiciousResolveStats {
	meta, _ := LoadDecodeMeta(DecodeMetaFile(filepath))
	blocks, _ := LoadBlocks(ResolveLocalBlocksFile(filepath))
	_, errorName := Genfilename(filepath)
	rowCount := len(ReadFastaRaw(errorName))
	rowDone := loadLocalRowDone(filepath, rowCount)

	set := &IDtobeDecodeSmallArchive{}
	set.InitWithBlocks(meta.BlockNum, blocks, rowCount, params, rowDone, meta.PkgRecovered)
	set.suspicious = suspicious
	suspicious.MarkRowsDone(func(row int, done bool) {
		if row >= 0 && row < len(set.RowDecodeDone) {
			set.RowDecodeDone[row].Store(done)
		}
	})
	stats := suspicious.Resolve(
		passes,
		forceLast,
		func(address int) bool {
			return address < 0 || address >= set.MaxID || set.ExistBlocks[address].IsDecoded.Load()
		},
		func(candidate DecodeCandidate) { set.UpdateDataBlock(candidate.Block()) },
		func(row int, done bool) {
			if row >= 0 && row < len(set.RowDecodeDone) {
				set.RowDecodeDone[row].Store(done)
			}
		},
	)
	_ = SaveBlocks(GatherBlocksFromSet(set, meta.BlockNum), LocalBlocksFile(filepath))
	persistSmallArchiveDecodeProgress(filepath, meta, set)
	return stats
}

func DecodeWithEDmaxSmallArchive(filepath string, threads int, params *Params) {
	totalStart := time.Now()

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
	fmt.Printf("  After RS / round:  %s\n", formatBoolSlice(afterRoundRSSchedule))

	var fail int
	var suspicious *SuspiciousSet
	if params.KeepSuspicious {
		suspicious = NewSuspiciousSet()
	}
	for ri, r := range rounds {
		fmt.Printf("──── %s (Wmax=%d, EDmax=%d, BucketK=%d, Threads=%d) ────\n", r.Name, r.Wmax, r.EDmax, r.BucketK, r.Threads)
		roundStart := time.Now()
		fail, _ = DealWithErrorSmallArchive(filepath, r.Threads, r.Wmax, r.EDmax, r.BucketK, params, suspicious)

		if suspicious != nil {
			passes := 1
			forceLast := false
			if ri == len(rounds)-1 {
				passes = 3
				forceLast = true
			}
			stats := resolveSuspiciousSmallArchive(filepath, params, suspicious, passes, forceLast)
			fail = missingBlockSlotsFromDisk(filepath)
			fmt.Printf("  Suspicious: filled=%d forced=%d reset=%d remaining=%d (passes=%d)\n",
				stats.Filled, stats.Forced, stats.Reset, stats.Remaining, passes)
		}
		if params.Suppseq > 0 && afterRoundRSSchedule[ri] {
			afterRoundRSSmallArchive(filepath, r.Threads, params, rsThSched[ri])
			fail = missingBlockSlotsFromDisk(filepath)
		}

		fmt.Printf("  Round time:       %s\n", time.Since(roundStart))
		if fail == 0 {
			fmt.Println("  All blocks filled, skipping remaining rounds.")
			break
		}
	}

	fmt.Printf("  Total decode:       %s\n", time.Since(totalStart))
}

func Analysis(filepath string, params *Params) {
	if params.AddrHighBits > 0 {
		analysisDefault(filepath, params)
		return
	}
	blocknum, failBlocks, decodedSlots, mistakeBlocks, correctBlocks, hasTruth := finalDecodeBlockAnalysis(filepath, params)
	precision := 0.0
	dataRecovery := 0.0
	if hasTruth && blocknum > 0 {
		dataRecovery = float64(correctBlocks) / float64(blocknum)
		if decodedSlots > 0 {
			precision = float64(correctBlocks) / float64(decodedSlots)
		}
	}
	recall := 0.0
	if blocknum > 0 {
		recall = float64(decodedSlots) / float64(blocknum)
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

func forEachTruthBlockLocal(inputPath string, fileLen int, params *Params, fn func(Block) bool) error {
	in, err := os.Open(inputPath)
	if err != nil {
		return err
	}
	defer in.Close()

	dataPerPkg := params.MaxpackageNum - params.Suppseq
	if dataPerPkg <= 0 {
		dataPerPkg = 1
	}
	pkgDataBits := dataPerPkg * params.PayloadLen
	pkgDataBytes := pkgDataBits / 8
	if pkgDataBytes <= 0 {
		pkgDataBytes = 1 << 20
	}
	chunkBytes := pkgDataBytes * 256
	if chunkBytes <= 0 {
		chunkBytes = 1 << 20
	}

	buf := make([]byte, chunkBytes)
	blockBase := 0
	readTotal := 0
	for {
		n, rerr := in.Read(buf)
		if n > 0 {
			if fileLen > 0 {
				remain := fileLen - readTotal
				if remain <= 0 {
					break
				}
				if n > remain {
					n = remain
				}
			}
			if n > 0 {
				bits := Bytes2Bits(buf[:n])
				if params.Suppseq > 0 {
					bits = addParityBitsByParams(bits, params.PayloadLen, params.Suppseq, params)
				}
				blocks := BitsintoBlocksWithBaseSmallArchive(bits, params, blockBase)
				for _, b := range blocks {
					if !fn(b) {
						return nil
					}
				}
				blockBase += len(blocks)
				readTotal += n
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			return rerr
		}
	}
	return nil
}

// EditDistance calculates the edit distance (Levenshtein distance) between two strings
func EditDistance(s1, s2 string) int {
	if len(s1) == 0 {
		return len(s2)
	}
	if len(s2) == 0 {
		return len(s1)
	}

	// Use a 2D slice for DP
	dp := make([][]int, len(s1)+1)
	for i := 0; i <= len(s1); i++ {
		dp[i] = make([]int, len(s2)+1)
		dp[i][0] = i
	}
	for j := 0; j <= len(s2); j++ {
		dp[0][j] = j
	}

	for i := 1; i <= len(s1); i++ {
		for j := 1; j <= len(s2); j++ {
			cost := 1
			if s1[i-1] == s2[j-1] {
				cost = 0
			}
			dp[i][j] = minInt(dp[i-1][j]+1, dp[i][j-1]+1, dp[i-1][j-1]+cost)
		}
	}

	return dp[len(s1)][len(s2)]
}

func minInt(a, b, c int) int {
	if a < b {
		if a < c {
			return a
		}
		return c
	}
	if b < c {
		return b
	}
	return c
}

func formatBoolSlice(v []bool) string {
	if len(v) == 0 {
		return "[]"
	}
	var b strings.Builder
	b.WriteByte('[')
	for i, x := range v {
		if i > 0 {
			b.WriteString(", ")
		}
		if x {
			b.WriteString("true")
		} else {
			b.WriteString("false")
		}
	}
	b.WriteByte(']')
	return b.String()
}

// afterRoundRSSmallArchive performs per-package RS recovery after a Small Archive decode round completes.
// On success it writes recovered blocks into the set only (no Encode vs FASTA row matching).
func afterRoundRSSmallArchive(filepath string, threads int, params *Params, rsMissingThreshold int) {
	meta, _ := LoadDecodeMeta(DecodeMetaFile(filepath))
	blocknum := meta.BlockNum
	loadedBlocks, _ := LoadBlocks(ResolveLocalBlocksFile(filepath))

	_, Error_Name := Genfilename(filepath)
	rowLen := len(ReadFastaRaw(Error_Name))

	rowDone := loadLocalRowDone(filepath, rowLen)

	set := &IDtobeDecodeSmallArchive{}
	set.InitWithBlocks(blocknum, loadedBlocks, rowLen, params, rowDone, meta.PkgRecovered)

	blocksBefore := len(GatherBlocksFromSet(set, blocknum))

	pkgNum := PkgCountFromBlockNumByParams(blocknum, params)
	maxPkg := params.MaxpackageNum
	if maxPkg <= 0 {
		maxPkg = maxPackageNumByParams(params)
	}
	type pkgResult struct {
		PkgIdx      int
		Recovered   bool
		AllBlocks   []Block
		ZeroMissing bool
	}

	candidates := make([]int, 0, pkgNum)
	missLim := rsMissingThreshold
	if missLim <= 0 {
		missLim = params.Suppseq
	}
	for pkgIdx := 0; pkgIdx < pkgNum; pkgIdx++ {
		if set.pkgRecovered[pkgIdx].Load() {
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
			allRecoveredBlocks, _, ok := TryToRecoverSinglePackageSmallArchive(set, pkgIdx, params)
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
			set.pkgRecovered[res.PkgIdx].Store(true)
			recoveredPkgs++
			for _, rb := range res.AllBlocks {
				set.OverwriteDataBlock(rb)
			}
		} else if res.ZeroMissing {
			set.pkgRecovered[res.PkgIdx].Store(true)
		}
	}

	// Reported even when nothing was recovered: a failed attempt costs the same as a successful one,
	// so staying silent would hide the whole RS phase from the round timings.
	if len(candidates) > 0 {
		fmt.Printf("  [After-round RS] %d packages recovered from %d attempted in %v (%d workers)\n",
			recoveredPkgs, len(candidates), rsElapsed.Round(time.Millisecond), workerMax)
	}
	if recoveredPkgs > 0 {
		blocksAfter := len(GatherBlocksFromSet(set, blocknum))
		fmt.Printf("  [After-round RS] decoded blocks: %d -> %d (+%d)\n",
			blocksBefore, blocksAfter, blocksAfter-blocksBefore)

		blocksToSave := GatherBlocksFromSet(set, blocknum)
		SaveBlocks(blocksToSave, LocalBlocksFile(filepath))

		persistSmallArchiveDecodeProgress(filepath, meta, set)
	}
}

func ReconstructFileSmallArchive(filepath string, params *Params) {
	meta, _ := LoadDecodeMeta(DecodeMetaFile(filepath))
	blocknum := meta.BlockNum
	datablock, _ := LoadBlocks(ResolveLocalBlocksFile(filepath))
	loadedBlocks := len(datablock)

	fmt.Println("============= Reconstruction ==============")
	fmt.Printf("  Total blocks:     %d\n", blocknum)
	fmt.Printf("  Loaded blocks:    %d\n", loadedBlocks)

	outPath := filepath + "/ReconstructedFile"
	outFile, err := os.Create(outPath)
	if err != nil {
		fmt.Printf("  create output failed: %v\n", err)
		return
	}
	bw := bufio.NewWriter(outFile)
	out := &bitStreamWriter{bw: bw}

	decodedByID := make(map[int]Block, len(datablock))
	for _, b := range datablock {
		if b.BlockID >= 0 && b.BlockID < blocknum {
			decodedByID[b.BlockID] = b
		}
	}
	getPayloadBits := func(blockID int) []int {
		if b, ok := decodedByID[blockID]; ok {
			return UnpackPayloadToFlatSmallArchive(b.Payload, params)
		}
		return make([]int, params.PayloadLen)
	}

	if params.Suppseq > 0 {
		pkgNum := PkgCountFromBlockNumByParams(blocknum, params)
		maxPkg := maxPackageNumByParams(params)
		for pkg := 0; pkg < pkgNum; pkg++ {
			dc := PkgDataCount(pkg, blocknum, params)
			for j := 0; j < dc; j++ {
				globalID := pkg*maxPkg + j
				if globalID >= blocknum {
					break
				}
				payloadBits := getPayloadBits(globalID)
				if normalizeRSCode(params.RSCode) == "rs-14" {
					out.WriteBits(payloadBits)
				} else {
					out.WriteBytes(payloadBitsToDataBytesByParams(payloadBits, params.PayloadLen, params))
				}
			}
		}
	} else {
		for id := 0; id < blocknum; id++ {
			out.WriteBits(getPayloadBits(id))
		}
	}
	out.FlushPending()
	_ = bw.Flush()
	_ = outFile.Close()

	rawLen := out.rawLen
	trimmedLen := rawLen
	if meta.FileLen > 0 && meta.FileLen < rawLen {
		trimmedLen = meta.FileLen
		_ = os.Truncate(outPath, int64(trimmedLen))
	}

	fmt.Printf("  Raw output:       %d bytes\n", rawLen)
	fmt.Printf("  Trimmed output:   %d bytes\n", trimmedLen)
	fmt.Printf("  Output file:      %s\n", outPath)
	fmt.Println("============================================")
}
