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

package main

import (
	"Caliburn/tools"
	// Link every decoder variant so any preset in tools.PresetList can be decoded.
	// CompileParams picks the variant from the payload geometry; see tools.DecodeVariants.
	_ "Caliburn/tools/word1_dedup2"
	_ "Caliburn/tools/word1_dedup2_smallarchive"
	_ "Caliburn/tools/word2_dedup2"
	_ "Caliburn/tools/word2_dedup2_smallarchive"
	_ "Caliburn/tools/word3_dedup3"
	_ "Caliburn/tools/word3_dedup3_smallarchive"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"
)

const defaultDataPath = "../output"

func main() {

	preset_ := flag.String("preset", "", "Parameter preset name (e.g. L100D80). Use -preset list to show all.")
	Subrate_ := flag.Float64("sub", 0.048, "Substitution Error Rate")
	Insrate_ := flag.Float64("ins", 0.001, "Insertion Error Rate")
	Delrate_ := flag.Float64("del", 0.001, "Deletion Error Rate")
	Action_ := flag.String("action", "Encode", "Encode, AddNoise, Decode, Analysis or Reconstruction")
	FilePath_ := flag.String("filepath", "", "Input file path (required for Encode)")
	threads_ := flag.Int("threads", 1, "Parallel workers (default-mode Encode/AddNoise: one part each; Decode: per consensus)")
	Loss_ := flag.Float64("loss", 0, "Proportion of loss sequences")
	noiseMode_ := flag.String("noise_mode", tools.DefaultNoiseMode, "AddNoise error profile. overall-random distributes errors across the archive. per-seq-random applies the target error rate to each sequence.")
	noiseSeed := flag.Uint64("seed", 0, "Seed for AddNoise errors and strand loss")
	suppseq_ := flag.Int("suppseq", 0, "Deprecated: Suppseq must come from preset (non-zero is rejected)")
	saveEachRound_ := flag.Bool("save_each_round", false, "Decode only: persist blocks/meta after each round (default false)")

	flag.Parse()

	if *preset_ == "list" {
		tools.ListPresets()
		return
	}

	action := *Action_
	var params tools.Params
	var seqlen int
	var density float64
	var dataStrands, totalStrands int
	var presetName string
	var filePath, dataPath string

	switch action {
	case "Encode":
		filePath = *FilePath_
		dataPath = defaultDataPath

		if *preset_ == "" {
			fmt.Println("Encode requires -preset. Use -preset list to see available presets.")
			return
		}
		p, ok := tools.LookupPreset(*preset_)
		if !ok {
			fmt.Printf("Unknown preset %q. Use -preset list to see available presets.\n", *preset_)
			return
		}
		if filePath == "" {
			fmt.Println("Encode requires -filepath. Pass the path to an existing input file.")
			return
		}
		presetName = p.Name
		seqlen = p.Length
		density = p.RawDensity

		var err error
		params, err = p.CompileParams(tools.Caliburn_Default_Params)
		if err != nil {
			fmt.Printf("CompileParams: %v\n", err)
			return
		}
		if *suppseq_ > 0 {
			fmt.Println("Encode no longer accepts -suppseq override; set Suppseq in preset.")
			return
		}
		fi, err := os.Stat(filePath)
		if err != nil {
			fmt.Printf("stat input file: %v\n", err)
			return
		}
		if fi.IsDir() {
			fmt.Printf("Input path %q is a directory. Pass a file with -filepath.\n", filePath)
			return
		}
		dataStrands, totalStrands = tools.StrandCountsForEncode(int(fi.Size()), &params)

	case "AddNoise":
		dataPath = defaultDataPath
		if meta, err := tools.LoadDecodeMeta(tools.DecodeMetaFile(defaultDataPath)); err == nil {
			if p, err2 := tools.ParamsFromDecodeMeta(meta); err2 == nil {
				params = p
				presetName = meta.Preset
			}
		}

	case "Decode", "Analysis", "Reconstruction":
		meta, err := tools.LoadDecodeMeta(tools.DecodeMetaFile(defaultDataPath))
		if err != nil {
			fmt.Printf("Load DecodeMeta: %v\n", err)
			return
		}
		p, err := tools.ParamsFromDecodeMeta(meta)
		if err != nil {
			fmt.Printf("Params from DecodeMeta: %v\n", err)
			return
		}
		params = p
		presetName = meta.Preset
		presetCfg, ok := tools.LookupPreset(meta.Preset)
		if ok {
			seqlen = presetCfg.Length
			density = presetCfg.RawDensity
		}
		totalStrands = meta.BlockNum
		dataStrands = tools.DataStrandsFromTotal(meta.BlockNum, &params)
		dataPath = defaultDataPath

	default:
		fmt.Println("Invalid action!")
		return
	}

	sub := *Subrate_
	ins := *Insrate_
	del := *Delrate_
	err := sub + ins + del
	threads := *threads_
	loss := *Loss_
	noiseMode := strings.TrimSpace(strings.ToLower(*noiseMode_))
	if noiseMode == "" {
		noiseMode = tools.DefaultNoiseMode
	}
	if action == "AddNoise" && noiseMode != "per-seq-random" && noiseMode != "overall-random" {
		fmt.Printf("Unsupported AddNoise mode %q. Supported modes: per-seq-random, overall-random\n", *noiseMode_)
		return
	}

	fmt.Println("================ Configuration ================")
	fmt.Printf("  Action:          %s\n", action)
	if presetName != "" {
		fmt.Printf("  Preset:          %s\n", presetName)
	}
	if action == "Encode" {
		fmt.Printf("  File path:       %s\n", filePath)
	}
	fmt.Printf("  Data path:       %s\n", dataPath)
	if action != "AddNoise" {
		dataPayload := params.PayloadLen - params.AddrHighBits
		hashLen := params.HashLen
		maxPkg := tools.MaxPackageNumByParams(&params)
		grossDensity := float64(dataPayload) / float64(seqlen)
		netDensity := tools.NetDensity(density, dataStrands, totalStrands)
		fmt.Printf("  DNA Length:       %d nt\n", seqlen)
		fmt.Printf("  Density:         %.2f bits/nt (compiled)\n", grossDensity)
		fmt.Printf("  Net Density:     %.2f bits/nt (raw %.2f × %d/%d)\n", netDensity, density, dataStrands, totalStrands)
		fmt.Printf("  DataPayload:     %d bits (%d code units, CodeLen=%d)\n", dataPayload, dataPayload/params.CodeLen, params.CodeLen)
		if params.AddrHighBits > 0 {
			fmt.Printf("  AddrHighBits:    %d bits\n", params.AddrHighBits)
		}
		fmt.Printf("  HashLen:         %d bits\n", hashLen)
		fmt.Printf("  RS Strands:      %d per %d-package\n", params.Suppseq, maxPkg)
		fmt.Printf("  RS Code:         %s\n", params.RSCode)
	}
	if action == "AddNoise" {
		fmt.Printf("  Noise Mode:      %s\n", noiseMode)
		fmt.Printf("  Noise Seed:      %d\n", *noiseSeed)
		fmt.Printf("  Substitution:    %.2f%%\n", sub*100)
		fmt.Printf("  Insertion:       %.2f%%\n", ins*100)
		fmt.Printf("  Deletion:        %.2f%%\n", del*100)
		fmt.Printf("  Total Error:     %.2f%%\n", err*100)
		fmt.Printf("  Loss Rate:       %.2f%%\n", loss*100)
		fmt.Printf("  Threads:         %d\n", threads)
	}
	if action == "Decode" {
		fmt.Printf("  Threads:         %d\n", threads)
		fmt.Printf("  SaveEachRound:   %v\n", *saveEachRound_)
		decodeHmax := params.DecodeHmax
		decodeEDmax := params.DecodeEDmax
		decodeBucketK := params.DecodePenaltyBucketK
		numRounds := len(decodeHmax)
		afterRS := params.AfterRoundRSSchedule
		hmaxStr := ""
		for i, v := range decodeHmax {
			if i > 0 {
				hmaxStr += ", "
			}
			hmaxStr += fmt.Sprintf("%d", v)
		}
		edmaxStr := ""
		for i, v := range decodeEDmax {
			if i > 0 {
				edmaxStr += ", "
			}
			edmaxStr += fmt.Sprintf("%d", v)
		}
		fmt.Printf("  PoW:             %v\n", params.PoW)
		fmt.Printf("  KeepSuspicious:  %v\n", params.KeepSuspicious)
		fmt.Printf("  Decode Rounds:   %d rounds\n", numRounds)
		fmt.Printf("    Hmax:  [%s]\n", hmaxStr)
		fmt.Printf("    EDmax: [%s]\n", edmaxStr)
		fmt.Printf("    BucketK: %v\n", decodeBucketK)
		fmt.Printf("    After RS: %v\n", afterRS)
	}
	fmt.Println("================================================")

	now := time.Now()

	defaultMode := params.AddrHighBits > 0

	if action == "Encode" {
		if defaultMode {
			tools.EncodeFile(filePath, dataPath, &params, seqlen, density, -1, *preset_, threads)
		} else {
			tools.EncodeFileSmallArchive(filePath, dataPath, &params, seqlen, density, -1, *preset_, threads)
		}
	} else if action == "AddNoise" {
		if params.AddrHighBits > 0 {
			tools.AddNoiseWithSeed(dataPath, del, ins, err, loss, threads, noiseMode, *noiseSeed)
		} else {
			tools.AddNoiseSmallArchiveWithSeed(dataPath, del, ins, err, loss, threads, noiseMode, *noiseSeed)
		}
	} else if action == "Decode" {
		if defaultMode {
			tools.DecodeWithEDmax(dataPath, threads, &params, *saveEachRound_)
		} else {
			tools.DecodeWithEDmaxSmallArchive(dataPath, threads, &params)
		}
	} else if action == "Analysis" {
		tools.Analysis(dataPath, &params)
	} else if action == "Reconstruction" {
		if defaultMode {
			tools.ReconstructFile(dataPath, &params)
		} else {
			tools.ReconstructFileSmallArchive(dataPath, &params)
		}
	}

	fmt.Printf("\nTotal time: %s\n", time.Since(now))
}
