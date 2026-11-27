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
	"math"
	"math/rand"
	"sync"
)

// DefaultNoiseMode is the error profile used when no AddNoise mode is supplied.
const DefaultNoiseMode = "overall-random"

const (
	seqLossSeedBase     = uint64(0xC0FFEE1234ABCDE0)
	seqLossSeedMix      = uint64(0x0974006120100E08)
	addNoiseShuffleSeed = uint64(42)
	sequenceSeedLimit   = uint64(1) << 62
)

// A zero seed keeps the original mapping from sequence IDs to noise draws.
func sequenceNoiseSeedMask(seed uint64) uint64 {
	if seed == 0 {
		return 0
	}
	return splitMix64(seed) & (sequenceSeedLimit - 1)
}

type sequenceNoiseFunc func(seq string, seedKey uint64, subrate, delrate, insrate, errrate float64) string

func noiseMutatorForMode(mode string) sequenceNoiseFunc {
	switch mode {
	case "per-seq-random":
		return addErrorForSeqDeterministic
	case "overall-random":
		return func(seq string, seedKey uint64, subrate, delrate, insrate, _ float64) string {
			return addErrorForSeqPerPosRandom(seq, seedKey, subrate, delrate, insrate)
		}
	default:
		return nil
	}
}

func splitMix64(x uint64) uint64 {
	x += 0x9e3779b97f4a7c15
	z := x
	z = (z ^ (z >> 30)) * 0xbf58476d1ce4e5b9
	z = (z ^ (z >> 27)) * 0x94d049bb133111eb
	return z ^ (z >> 31)
}

func fastRange64(v uint64, n int) int {
	if n <= 1 {
		return 0
	}
	return int(v % uint64(n))
}

// SeqKeepAfterLoss returns whether sequence seqID survives independent Bernoulli loss.
func SeqKeepAfterLoss(seqID int, lossRate float64) bool {
	return seqKeepAfterLoss(uint64(seqID), lossRate)
}

func seqKeepAfterLoss(seedKey uint64, lossRate float64) bool {
	if lossRate <= 0 {
		return true
	}
	seedBase := splitMix64(seedKey ^ seqLossSeedBase)
	lossThreshold := uint64(lossRate * float64(^uint64(0)))
	return splitMix64(seedBase^seqLossSeedMix) > lossThreshold
}

func boundedPerSeqErrorCounts(seqLen int, seedKey uint64, subrate, delrate, insrate, errrate float64) (sub, del, ins int) {
	if seqLen <= 0 || errrate <= 0 {
		return 0, 0, 0
	}
	eSub := float64(seqLen) * subrate
	eDel := float64(seqLen) * delrate
	eIns := float64(seqLen) * insrate
	sub = int(math.Floor(eSub))
	del = int(math.Floor(eDel))
	ins = int(math.Floor(eIns))

	eTotal := float64(seqLen) * errrate
	totalOps := int(math.Floor(eTotal))
	totalFrac := eTotal - float64(totalOps)
	if totalFrac > 0 {
		threshold := uint64(totalFrac * float64(^uint64(0)))
		if splitMix64(seedKey^0xABCD1234EF987650) <= threshold {
			totalOps++
		}
	}
	if totalOps < 0 {
		totalOps = 0
	}

	baseSum := sub + del + ins
	left := totalOps - baseSum
	if left == 0 {
		return sub, del, ins
	}

	fracSub := eSub - float64(sub)
	fracDel := eDel - float64(del)
	fracIns := eIns - float64(ins)

	if left > 0 {
		for step := 0; step < left; step++ {
			wSum := fracSub + fracDel + fracIns
			if wSum <= 0 {
				switch step % 3 {
				case 0:
					sub++
				case 1:
					del++
				default:
					ins++
				}
				continue
			}
			r := float64(splitMix64(seedKey^uint64(step+1)*0x9e3779b97f4a7c15)) / float64(^uint64(0))
			t := r * wSum
			if t < fracSub {
				sub++
			} else if t < fracSub+fracDel {
				del++
			} else {
				ins++
			}
		}
		return sub, del, ins
	}

	needDrop := -left
	type fracItem struct {
		kind int
		frac float64
	}
	order := []fracItem{
		{kind: 0, frac: fracSub},
		{kind: 1, frac: fracDel},
		{kind: 2, frac: fracIns},
	}
	for i := 0; i < len(order); i++ {
		for j := i + 1; j < len(order); j++ {
			if order[j].frac < order[i].frac {
				order[i], order[j] = order[j], order[i]
			}
		}
	}
	for _, it := range order {
		for needDrop > 0 {
			switch it.kind {
			case 0:
				if sub == 0 {
					break
				}
				sub--
			case 1:
				if del == 0 {
					break
				}
				del--
			default:
				if ins == 0 {
					break
				}
				ins--
			}
			needDrop--
		}
		if needDrop == 0 {
			break
		}
	}
	return sub, del, ins
}

func addErrorForSeqDeterministic(seq string, seedKey uint64, subrate, delrate, insrate, errrate float64) string {
	n := len(seq)
	if n == 0 {
		return seq
	}
	sub, del, ins := boundedPerSeqErrorCounts(n, seedKey, subrate, delrate, insrate, errrate)
	subR, insR, delR := errorRngsForSeq(seedKey)
	return addErrorWithFixNum(seq, sub, del, ins, subR, insR, delR)
}

func bernoulliWithRate(r *rand.Rand, rate float64) bool {
	if rate <= 0 {
		return false
	}
	if rate >= 1 {
		return true
	}
	return r.Float64() < rate
}

// poissonCount samples a Poisson(lambda) random variable with Knuth's method.
// It allows multiple insertions in one gap in overall-random mode.
func poissonCount(r *rand.Rand, lambda float64) int {
	if lambda <= 0 {
		return 0
	}
	l := math.Exp(-lambda)
	k := 0
	p := 1.0
	for p > l {
		k++
		p *= r.Float64()
	}
	return k - 1
}

// addErrorForSeqPerPosRandom samples Poisson insertions at each gap, then
// Bernoulli substitutions and deletions at each base.
func addErrorForSeqPerPosRandom(seq string, seedKey uint64, subrate, delrate, insrate float64) string {
	buf := []rune(seq)
	subR, insR, delR := errorRngsForSeq(seedKey)

	// Insertion: for each gap position (including tail), insert a Poisson(insrate) number
	// of bases, so one gap can contribute consecutive insertions.
	if len(buf) == 0 {
		insCount := poissonCount(insR, insrate)
		for i := 0; i < insCount; i++ {
			buf = append(buf, Int2Nuc(insR.Intn(4)))
		}
	} else {
		insOut := make([]rune, 0, len(buf)+1)
		for i := 0; i < len(buf); i++ {
			insCount := poissonCount(insR, insrate)
			for j := 0; j < insCount; j++ {
				insOut = append(insOut, Int2Nuc(insR.Intn(4)))
			}
			insOut = append(insOut, buf[i])
		}
		tailInsCount := poissonCount(insR, insrate)
		for i := 0; i < tailInsCount; i++ {
			insOut = append(insOut, Int2Nuc(insR.Intn(4)))
		}
		buf = insOut
	}

	// Substitution: for each current base, mutate with probability subrate.
	for i := 0; i < len(buf); i++ {
		if !bernoulliWithRate(subR, subrate) {
			continue
		}
		baseInt := Nuc2Int(buf[i])
		newBase := (subR.Intn(3) + baseInt + 1) & 3
		buf[i] = Int2Nuc(newBase)
	}

	// Deletion: for each current base, delete with probability delrate.
	if len(buf) > 0 && delrate > 0 {
		delOut := make([]rune, 0, len(buf))
		for i := 0; i < len(buf); i++ {
			if bernoulliWithRate(delR, delrate) {
				continue
			}
			delOut = append(delOut, buf[i])
		}
		buf = delOut
	}

	return string(buf)
}

// AddErrorBoundedPerSeq applies per-sequence bounded error counts to ori[indices[j]] using seqID=indices[j].
func AddErrorBoundedPerSeq(ori []string, indices []int, subrate, delrate, insrate, errrate float64, threads int) []string {
	return mutateSequences(ori, indices, threads, func(seq string, seqID int) string {
		return addErrorForSeqDeterministic(seq, uint64(seqID), subrate, delrate, insrate, errrate)
	})
}

// AddErrorRandom applies overall-random noise to ori[indices[j]] using seqID=indices[j].
func AddErrorRandom(ori []string, indices []int, subrate, delrate, insrate float64, threads int) []string {
	return mutateSequences(ori, indices, threads, func(seq string, seqID int) string {
		return addErrorForSeqPerPosRandom(seq, uint64(seqID), subrate, delrate, insrate)
	})
}

func mutateSequences(ori []string, indices []int, threads int, mutate func(seq string, seqID int) string) []string {
	n := len(indices)
	if n == 0 {
		return nil
	}
	if threads < 1 {
		threads = 1
	}

	res := make([]string, n)
	processOne := func(j int) {
		seqID := indices[j]
		res[j] = mutate(ori[seqID], seqID)
	}

	if threads <= 1 {
		for j := 0; j < n; j++ {
			processOne(j)
		}
		return res
	}

	if threads > n {
		threads = n
	}
	var wg sync.WaitGroup
	sem := make(chan struct{}, threads)
	for j := 0; j < n; j++ {
		wg.Add(1)
		j := j
		sem <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			processOne(j)
		}()
	}
	wg.Wait()
	return res
}

// DeterministicShuffleStrings shuffles s with a splitMix64 Fisher-Yates permutation.
func DeterministicShuffleStrings(s []string, seed uint64) []string {
	n := len(s)
	if n <= 1 {
		return s
	}
	out := make([]string, n)
	copy(out, s)
	for i := n - 1; i > 0; i-- {
		j := fastRange64(splitMix64(seed^uint64(i)*0xDEADBEEFCAFEBABE), i+1)
		out[i], out[j] = out[j], out[i]
	}
	return out
}

// insEvent records one insertion in sequential order: pos is the index in the string
// before that insertion (length grows by 1 each time).
type insEvent struct {
	pos  int
	base rune
}

const (
	streamTagDel uint64 = 0
	streamTagSub uint64 = 1
	streamTagIns uint64 = 2
)

func makeSeedForSequence(streamTag, seedKey uint64) int64 {
	if seedKey >= sequenceSeedLimit {
		panic("sequence seed key out of [0, 2^62)")
	}
	return int64((streamTag << 62) | seedKey)
}

// errorRngsForSeq returns separate PRNGs keyed by the global row ID and noise seed.
func errorRngsForSeq(seedKey uint64) (subR, insR, delR *rand.Rand) {
	subSeed := makeSeedForSequence(streamTagSub, seedKey)
	insSeed := makeSeedForSequence(streamTagIns, seedKey)
	delSeed := makeSeedForSequence(streamTagDel, seedKey)
	subR = rand.New(rand.NewSource(int64(subSeed)))
	insR = rand.New(rand.NewSource(int64(insSeed)))
	delR = rand.New(rand.NewSource(int64(delSeed)))
	return subR, insR, delR
}

// addErrorWithFixNum applies ins insertions, then sub substitutions, then del deletions.
// Insertions use an event table (pre-sample positions with growing virtual length, then apply)
// to avoid per-step string allocation.
func addErrorWithFixNum(s string, sub, del, ins int, subR, insR, delR *rand.Rand) string {
	buf := []rune(s)
	if ins > 0 {
		needCap := len(buf) + ins
		if cap(buf) < needCap {
			b2 := make([]rune, len(buf), needCap)
			copy(b2, buf)
			buf = b2
		}
		events := make([]insEvent, ins)
		vl := len(buf)
		for i := 0; i < ins; i++ {
			events[i].pos = insR.Intn(vl + 1)
			events[i].base = Int2Nuc(insR.Intn(4))
			vl++
		}
		for _, ev := range events {
			buf = append(buf[:ev.pos], append([]rune{ev.base}, buf[ev.pos:]...)...)
		}
	}
	for i := 0; i < sub; i++ {
		if len(buf) == 0 {
			break
		}
		pos := subR.Intn(len(buf))
		baseInt := Nuc2Int(buf[pos])
		newBase := (subR.Intn(3) + baseInt + 1) & 3
		buf[pos] = Int2Nuc(newBase)
	}
	for i := 0; i < del; i++ {
		if len(buf) == 0 {
			break
		}
		pos := delR.Intn(len(buf))
		buf = append(buf[:pos], buf[pos+1:]...)
	}
	return string(buf)
}
