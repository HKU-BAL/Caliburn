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

import "fmt"

type ParamsPreset struct {
	Name       string
	Length     int
	RawDensity float64
	// RSCode selects the RS implementation.
	RSCode string

	DecodeWmax           []int
	DecodeEDmax          []int
	DecodePenaltyBucketK []int
	// DecodeThreads[i] caps workers for decode round i+1. Zero or a missing entry means no cap.
	DecodeThreads []int

	// DecodeFunction names the wordA_dedupB decoder variant (see tools.DecodeVariants).
	// It is derived from the payload geometry when empty, and rejected by CompileParams when it
	// disagrees with that geometry, so it can never select a decoder that is too narrow.
	DecodeFunction string
	// Suppseq: RS parity strands per package.
	Suppseq int

	// AfterRoundRS[i]: run after-round RS when round i+1 finishes (requires rs>0).
	// Length matches decode rounds; if shorter than numRounds at runtime, missing entries use the same rules as when building presets.
	AfterRoundRS []bool

	// RSthreshold[i]: per decode round, skip RS recovery attempts when package missing count > RSthreshold[i] (TryToRecover* still uses Suppseq).
	RSthreshold []int

	AddrHighBits int
	AddrLowBits  int
	MaxIndel     int // <0 disables indel-count pruning. Unset (0) becomes -1 at compile time.
	// PoW selects the decode schedule. Off runs round 1 only; on runs every configured round.
	PoW bool
	// KeepSuspicious retains multi-address decode results for round-end resolution.
	KeepSuspicious bool
	// Mode is ModeNormal or ModeSmallArchive. Small Archive requires AddrHighBits == 0.
	Mode string
}

const (
	ModeNormal       = "Normal"
	ModeSmallArchive = "Small Archive"
)

var PresetList = []ParamsPreset{
    {
        Name: "L200D50", Length: 200, RawDensity: 0.56,
        RSCode:               "rs-14",
        Suppseq:              1755,
        DecodeWmax:           []int{30, 100, 500, 2000, 10000},
        DecodeEDmax:          []int{20, 20, 30, 40, 40},
        DecodePenaltyBucketK: []int{2, 3, 3, 3, 4},
        DecodeFunction:       "word3dedup3", // 112 data + 28 addr = 140 payload bits
        AfterRoundRS:         []bool{true, true, true, true, true},
        RSthreshold:          []int{1600, 1600, 1600, 1600, 1755},
        AddrHighBits:         28, AddrLowBits: 0,
        MaxIndel:       2,
        PoW:            true,
        KeepSuspicious: true,
        Mode:           ModeNormal,
    },
    {
        Name: "L110D29", Length: 110, RawDensity: 0.38,
        RSCode:               "rs-14",
        Suppseq:              4000,
        DecodeWmax:           []int{100, 500, 2000, 10000, 50000, 200000, 1000000, 5000000},
        DecodeEDmax:          []int{20, 25, 25, 26, 26, 27, 27, 28},
        DecodePenaltyBucketK: []int{3, 3, 4, 5, 5, 5, 5, 5},
        DecodeFunction:       "word2dedup2", // 42 data + 30 addr = 72 payload bits
        AfterRoundRS:         []bool{true, true, true, true, true, true, true, true},
        RSthreshold:          []int{3500, 3500, 3500, 3500, 3500, 3500, 3500, 4000},
        DecodeThreads:        []int{24, 24, 24, 24, 24, 24, 24, 16},
        AddrHighBits:         30, AddrLowBits: 0,
        MaxIndel:       2,
        PoW:            true,
        KeepSuspicious: true,
        Mode:           ModeNormal,
    },
    {
        Name: "L100D17", Length: 100, RawDensity: 0.28,
        RSCode:               "rs-14",
        Suppseq:              6500,
        DecodeWmax:           []int{100},
        DecodeEDmax:          []int{15},
        DecodePenaltyBucketK: []int{3},
        DecodeFunction:       "word1dedup2",
        AfterRoundRS:         []bool{true},
        RSthreshold:          []int{6500},
        AddrHighBits:         26, AddrLowBits: 0,
        MaxIndel:       2,
        PoW:            false,
        KeepSuspicious: false,
        Mode:           ModeNormal,
    },
    {
        // Stress test for files/16KB
        // 2286 data strands; 274 RS strands give 0.5000625 bit/base net density.
        Name: "L100D50SmallArchiveFor16KBLowIndel", Length: 100, RawDensity: 0.56,
        RSCode:               "rs-14",
        Suppseq:              274,
        DecodeWmax:           []int{10000, 30000, 100000, 300000, 1000000, 3000000, 10000000, 30000000},
        DecodeEDmax:          []int{20, 25, 25, 26, 26, 27, 27, 28},
        DecodePenaltyBucketK: []int{3, 4, 4, 5, 5, 5, 5, 5},
        DecodeFunction:       "word1dedup2", // 56 payload bits, no addr bits
        AfterRoundRS:         []bool{true, true, true, true, true, true, true, true},
        RSthreshold:          []int{250, 250, 250, 250, 250, 250, 250, 274},
        DecodeThreads:        []int{24, 24, 24, 24, 24, 24, 8, 3},
        AddrHighBits:         0, AddrLowBits: 12,
        MaxIndel:       1,
        PoW:            true,  
        KeepSuspicious: true,
        Mode:           ModeSmallArchive,
    },
    {
        Name: "1KB", Length: 110, RawDensity: 0.38,
        RSCode:               "rs-14",
        Suppseq:              62,
        DecodeWmax:           []int{100},
        DecodeEDmax:          []int{20},
        DecodePenaltyBucketK: []int{3},
        DecodeFunction:       "word2dedup2", // 42 data + 30 addr = 72 payload bits
        AfterRoundRS:         []bool{true},
        RSthreshold:          []int{62},
        AddrHighBits:         30, AddrLowBits: 0,
        MaxIndel:       2,
        PoW:            false,
        KeepSuspicious: false,
        Mode:           ModeNormal,
    },
    {
        Name: "4KB", Length: 110, RawDensity: 0.38,
        RSCode:               "rs-14",
        Suppseq:              246,
        DecodeWmax:           []int{100},
        DecodeEDmax:          []int{20},
        DecodePenaltyBucketK: []int{3},
        DecodeFunction:       "word2dedup2", // 42 data + 30 addr = 72 payload bits
        AfterRoundRS:         []bool{true},
        RSthreshold:          []int{246},
        AddrHighBits:         30, AddrLowBits: 0,
        MaxIndel:       2,
        PoW:            false,
        KeepSuspicious: false,
        Mode:           ModeNormal,
    },
    {
        Name: "16KB", Length: 110, RawDensity: 0.38,
        RSCode:               "rs-14",
        Suppseq:              985,
        DecodeWmax:           []int{100},
        DecodeEDmax:          []int{20},
        DecodePenaltyBucketK: []int{3},
        DecodeFunction:       "word2dedup2", // 42 data + 30 addr = 72 payload bits
        AfterRoundRS:         []bool{true},
        RSthreshold:          []int{985},
        AddrHighBits:         30, AddrLowBits: 0,
        MaxIndel:       2,
        PoW:            false,
        KeepSuspicious: false,
        Mode:           ModeNormal,
    },
    {
        Name: "64KB", Length: 110, RawDensity: 0.38,
        RSCode:               "rs-14",
        Suppseq:              3938,
        DecodeWmax:           []int{100},
        DecodeEDmax:          []int{20},
        DecodePenaltyBucketK: []int{3},
        DecodeFunction:       "word2dedup2", // 42 data + 30 addr = 72 payload bits
        AfterRoundRS:         []bool{true},
        RSthreshold:          []int{3938},
        AddrHighBits:         30, AddrLowBits: 0,
        MaxIndel:       2,
        PoW:            false,
        KeepSuspicious: false,
        Mode:           ModeNormal,
    },
    {
        Name: "L100D17", Length: 100, RawDensity: 0.28,
        RSCode:               "rs-14",
        Suppseq:              6500,
        DecodeWmax:           []int{100},
        DecodeEDmax:          []int{15},
        DecodePenaltyBucketK: []int{3},
        DecodeFunction:       "word1dedup2",
        AfterRoundRS:         []bool{true},
        RSthreshold:          []int{6500},
        AddrHighBits:         26, AddrLowBits: 0,
        MaxIndel:       2,
        PoW:            false,
        KeepSuspicious: false,
        Mode:           ModeNormal,
    },
}

func LookupPreset(name string) (ParamsPreset, bool) {
	for _, p := range PresetList {
		if p.Name == name {
			return p, true
		}
	}
	return ParamsPreset{}, false
}

func mustLookupPreset(name string) ParamsPreset {
	p, ok := LookupPreset(name)
	if !ok {
		panic(fmt.Sprintf("unknown preset %q", name))
	}
	return p
}

func GetDecodeWmax(presetName string) []int {
	return mustLookupPreset(presetName).DecodeWmax
}

func GetDecodeEDmax(presetName string) []int {
	return mustLookupPreset(presetName).DecodeEDmax
}

func GetDecodePenaltyBucketK(presetName string) []int {
	return mustLookupPreset(presetName).DecodePenaltyBucketK
}

// GetAfterRoundRS returns whether to run after-round RS after each decode round (length = numRounds).
// Uses Preset.AfterRoundRS when present; missing entries default to false for round 1
// and true for subsequent rounds.
func GetAfterRoundRS(presetName string, numRounds int) []bool {
	p := mustLookupPreset(presetName)
	return expandAfterRoundRSFromPreset(p.AfterRoundRS, numRounds)
}

func expandAfterRoundRSFromPreset(fromPreset []bool, numRounds int) []bool {
	out := make([]bool, numRounds)
	for i := 0; i < numRounds; i++ {
		if i < len(fromPreset) {
			out[i] = fromPreset[i]
			continue
		}
		out[i] = i >= 1
	}
	return out
}

// ExpandRSThresholdSchedule returns per-round missing-count limits (length numRounds).
// For round i, skip RS recovery when missing > out[i]. Zero means callers use params.Suppseq for that comparison.
// Indices beyond len(th) repeat the last value; empty th yields all zeros.
func ExpandRSThresholdSchedule(th []int, numRounds int) []int {
	out := make([]int, numRounds)
	if len(th) == 0 {
		return out
	}
	last := th[0]
	for i := 0; i < numRounds; i++ {
		if i < len(th) {
			last = th[i]
			out[i] = th[i]
			continue
		}
		out[i] = last
	}
	return out
}

// RSthresholdSchedule returns ExpandRSThresholdSchedule for the named preset's RSthreshold slice.
func RSthresholdSchedule(presetName string, numRounds int) []int {
	return ExpandRSThresholdSchedule(mustLookupPreset(presetName).RSthreshold, numRounds)
}

func GetDecodeFunction(presetName string) string {
	return mustLookupPreset(presetName).DecodeFunction
}

func GetAddrHighBits(presetName string) int {
	return mustLookupPreset(presetName).AddrHighBits
}

func GetAddrLowBits(presetName string) int {
	return mustLookupPreset(presetName).AddrLowBits
}

func ListPresets() {
	fmt.Println("Available presets:")
	for _, p := range PresetList {
		rsCode := p.RSCode
		if rsCode == "" {
			rsCode = "<unset>"
		}
		suppseq := p.Suppseq
		rounds := len(p.DecodeWmax)
		if !p.PoW && rounds > 1 {
			rounds = 1
		}
		fmt.Printf("  %-40s  Length=%d  RawDensity=%.2f  Mode=%-13s  PoW=%-5v  KeepSuspicious=%-5v  Rounds=%d  RS=%s  Suppseq=%d\n",
			p.Name, p.Length, p.RawDensity, p.Mode, p.PoW, p.KeepSuspicious, rounds, rsCode, suppseq)
	}
}
