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

package rs14

import "sync/atomic"

// errataPlan holds the part of an errata correction that depends only on which positions are wrong,
// not on the codeword being corrected.
//
// Both pieces are quadratic in the number of positions: the errata locator, and the Forney
// denominator of every position. A package is decoded one column at a time and all its columns have
// gaps in the same strands, so the plan is built once per package instead of once per column.
type errataPlan struct {
	errPos []int // positions in the message, in the order the caller supplied them
	msgLen int
	errLoc []int // errata locator, highest degree first

	xiInvLog []int // log(1/X_i), which is what the Forney evaluation indexes with
	scale    []int // X_i^(1-fcr)
	denom    []int // prod over j != i of (1 - X_j/X_i)
}

// newErrataPlan precomputes the position-dependent half of a correction. A zero denominator means
// the positions cannot be solved (two of them collapsed onto the same field element), which is
// reported here rather than per column.
func (f *rsField) newErrataPlan(errPos []int, msgLen, fcr, generator int) (*errataPlan, error) {
	plan := &errataPlan{
		errPos:   errPos,
		msgLen:   msgLen,
		xiInvLog: make([]int, len(errPos)),
		scale:    make([]int, len(errPos)),
		denom:    make([]int, len(errPos)),
	}

	coefPos := make([]int, len(errPos))
	for i, p := range errPos {
		coefPos[i] = msgLen - 1 - p
	}
	plan.errLoc = f.rsFindErrataLocator(coefPos, generator)

	X := make([]int, len(coefPos))
	for i := range coefPos {
		X[i] = f.pow(generator, -(f.fieldCharac - coefPos[i]))
	}

	var failed atomic.Bool
	build := func(i int) {
		Xi := X[i]
		XiInv := f.inverse(Xi)
		d := 1
		for j := 0; j < len(X); j++ {
			if j != i {
				d = f.mul(d, 1^f.mul(XiInv, X[j]))
			}
		}
		if d == 0 {
			failed.Store(true)
			return
		}
		plan.xiInvLog[i] = int(f.gfLog[XiInv])
		plan.scale[i] = f.pow(Xi, 1-fcr)
		plan.denom[i] = d
	}
	if len(X)*len(X) >= parallelWorkThreshold {
		parallelFor(len(X), build)
	} else {
		for i := range X {
			build(i)
		}
	}
	if failed.Load() {
		return nil, &ReedSolomonError{Msg: "decoding failed: errata locator prime is 0"}
	}
	return plan, nil
}

// covers reports whether the plan was built for exactly this correction. Reusing a plan across
// columns is only sound while the gaps stay in the same places, so the caller's positions are
// checked rather than assumed; the comparison is linear against work that is quadratic.
func (p *errataPlan) covers(errPos []int, msgLen int) bool {
	if p == nil || p.msgLen != msgLen || len(p.errPos) != len(errPos) {
		return false
	}
	for i := range errPos {
		if p.errPos[i] != errPos[i] {
			return false
		}
	}
	return true
}

// rsCorrectErrataWithPlan applies a correction whose positions are already worked out, leaving only
// the syndrome-dependent half: the error evaluator, and one evaluation of it per position.
func (f *rsField) rsCorrectErrataWithPlan(msgIn, synd []int, plan *errataPlan) ([]int, error) {
	// rsFindErrorEvaluator already returns the coefficients in the order polyEvalLog consumes them,
	// so the evaluator is used as returned and no position pays for a copy of it.
	errEval := f.rsFindErrorEvaluator(reverseInts(synd), plan.errLoc, len(plan.errLoc)-1)

	E := make([]int, len(msgIn))
	// Each position costs one evaluation of the error evaluator, so the loop is quadratic in the
	// number of gaps. The positions write disjoint E entries, so they are spread over all cores
	// when there are enough of them to pay for it.
	solve := func(i int) {
		y := f.mul(plan.scale[i], f.polyEvalLog(errEval, plan.xiInvLog[i]))
		E[plan.errPos[i]] = f.div(y, plan.denom[i])
	}
	n := len(plan.errPos)
	if n*len(errEval) >= parallelWorkThreshold {
		parallelFor(n, solve)
	} else {
		for i := 0; i < n; i++ {
			solve(i)
		}
	}

	msg := make([]int, len(msgIn))
	copy(msg, msgIn)
	return f.polyAdd(msg, E), nil
}

// rsCorrectErrata corrects positions that have not been planned ahead, which is the case on the
// path that has just located unknown errors.
func (f *rsField) rsCorrectErrata(msgIn, synd []int, errPos []int, fcr, generator int) ([]int, error) {
	plan, err := f.newErrataPlan(errPos, len(msgIn), fcr, generator)
	if err != nil {
		return nil, err
	}
	return f.rsCorrectErrataWithPlan(msgIn, synd, plan)
}

// correctWithPlan tolerates a nil plan so a failed precomputation is reported as a failed
// correction, which is what the callers already handle.
func (f *rsField) correctWithPlan(msgIn, synd []int, plan *errataPlan) ([]int, error) {
	if plan == nil {
		return nil, &ReedSolomonError{Msg: "decoding failed: errata locator prime is 0"}
	}
	return f.rsCorrectErrataWithPlan(msgIn, synd, plan)
}
