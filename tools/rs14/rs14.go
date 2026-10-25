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

// Reed-Solomon encoder/decoder over GF(2^14) in pure Go.
// Supports simultaneous correction of erasures and errors:
//
//	2*errors + erasures <= nsym.
package rs14

import (
	"fmt"
	"sync"
	"sync/atomic"
)

const (
	DefaultCExp      = 14
	DefaultPrim      = 0x40A9 // primitive polynomial used by DNA-RS
	DefaultGenerator = 2
	DefaultFCR       = 0
	DefaultNSize     = (1 << DefaultCExp) - 1 // 16383
)

type ReedSolomonError struct {
	Msg string
}

func (e *ReedSolomonError) Error() string {
	return e.Msg
}

type EncodeOptions struct {
	Verbose bool
	Format  bool
}

type DecodeOptions struct {
	Erasures []int
	Verbose  bool
	Format   bool
}

// rsField holds the GF(2^cExp) log/antilog tables. It is immutable once built, so one instance is
// shared by every codec and goroutine using the same field parameters (see cachedField).
type rsField struct {
	// gfExp is doubled: gfExp[i] == gfExp[i-fieldCharac] for i >= fieldCharac. That lets mul/div
	// index it with a raw sum of logs and skip the modulo the textbook form needs, which matters
	// because mul is the innermost operation of every syndrome loop.
	// uint16 (rather than int) keeps both tables small enough to stay cache resident.
	gfExp       []uint16
	gfLog       []uint16
	fieldCharac int
}

func gfMultNoLUT(x, y, prim, fieldCharacFull int) int {
	r := 0
	for y > 0 {
		if y&1 != 0 {
			r ^= x
		}
		y >>= 1
		x <<= 1
		if prim > 0 && x&fieldCharacFull != 0 {
			x ^= prim
		}
	}
	return r
}

func newRSField(prim, generator, cExp int) *rsField {
	fieldCharac := (1 << cExp) - 1
	gfExp := make([]uint16, fieldCharac*2)
	gfLog := make([]uint16, fieldCharac+1)

	x := 1
	for i := 0; i < fieldCharac; i++ {
		gfExp[i] = uint16(x)
		gfLog[x] = uint16(i)
		x = gfMultNoLUT(x, generator, prim, fieldCharac+1)
	}
	for i := fieldCharac; i < fieldCharac*2; i++ {
		gfExp[i] = gfExp[i-fieldCharac]
	}

	return &rsField{gfExp: gfExp, gfLog: gfLog, fieldCharac: fieldCharac}
}

type fieldKey struct{ prim, generator, cExp int }

var (
	fieldCacheMu sync.Mutex
	fieldCache   = map[fieldKey]*rsField{}
)

// cachedField returns the shared field for these parameters, building it at most once. The tables
// take ~16k GF multiplications to fill, which is pure overhead when a caller decodes one RS column
// after another.
func cachedField(prim, generator, cExp int) *rsField {
	key := fieldKey{prim: prim, generator: generator, cExp: cExp}
	fieldCacheMu.Lock()
	defer fieldCacheMu.Unlock()
	if f, ok := fieldCache[key]; ok {
		return f
	}
	f := newRSField(prim, generator, cExp)
	fieldCache[key] = f
	return f
}

func (f *rsField) mul(x, y int) int {
	if x == 0 || y == 0 {
		return 0
	}
	return int(f.gfExp[int(f.gfLog[x])+int(f.gfLog[y])])
}

func (f *rsField) div(x, y int) int {
	if y == 0 {
		panic("GF division by zero")
	}
	if x == 0 {
		return 0
	}
	return int(f.gfExp[int(f.gfLog[x])+f.fieldCharac-int(f.gfLog[y])])
}

func (f *rsField) pow(x, power int) int {
	i := (int(f.gfLog[x]) * power) % f.fieldCharac
	if i < 0 {
		i += f.fieldCharac
	}
	return int(f.gfExp[i])
}

func (f *rsField) inverse(x int) int {
	return int(f.gfExp[f.fieldCharac-int(f.gfLog[x])])
}

func (f *rsField) polyScale(p []int, x int) []int {
	r := make([]int, len(p))
	for i := range p {
		r[i] = f.mul(p[i], x)
	}
	return r
}

func (f *rsField) polyAdd(p, q []int) []int {
	r := make([]int, max(len(p), len(q)))
	copy(r[len(r)-len(p):], p)
	for i := range q {
		r[i+len(r)-len(q)] ^= q[i]
	}
	return r
}

func (f *rsField) polyMul(p, q []int) []int {
	r := make([]int, len(p)+len(q)-1)
	lp := make([]int, len(p))
	for i := range p {
		lp[i] = int(f.gfLog[p[i]])
	}
	for j := range q {
		if q[j] != 0 {
			lq := int(f.gfLog[q[j]])
			for i := range p {
				if p[i] != 0 {
					r[i+j] ^= int(f.gfExp[lp[i]+lq])
				}
			}
		}
	}
	return r
}

func (f *rsField) polyDiv(dividend, divisor []int) ([]int, []int) {
	msgOut := make([]int, len(dividend))
	copy(msgOut, dividend)
	for i := 0; i < len(dividend)-(len(divisor)-1); i++ {
		coef := msgOut[i]
		if coef != 0 {
			for j := 1; j < len(divisor); j++ {
				if divisor[j] != 0 {
					msgOut[i+j] ^= f.mul(divisor[j], coef)
				}
			}
		}
	}
	sep := len(dividend) - (len(divisor) - 1)
	if sep < 0 {
		sep = 0
	}
	return append([]int{}, msgOut[:sep]...), append([]int{}, msgOut[sep:]...)
}

func (f *rsField) polyEval(poly []int, x int) int {
	if x == 0 {
		return poly[len(poly)-1]
	}
	return f.polyEvalLog(poly, int(f.gfLog[x]))
}

// polyEvalLog is polyEval for a caller that already knows log(x), which is the case in every
// syndrome and Forney loop. Hoisting that lookup out of Horner's recurrence leaves two table reads
// and an xor per coefficient; this loop dominates decode time for large nsym.
func (f *rsField) polyEvalLog(poly []int, logx int) int {
	gfLog, gfExp := f.gfLog, f.gfExp
	y := poly[0]
	for _, c := range poly[1:] {
		if y != 0 {
			y = int(gfExp[int(gfLog[y])+logx])
		}
		y ^= c
	}
	return y
}

// polyEvalLog8 evaluates poly at eight points in a single pass.
//
// Horner's recurrence is a dependency chain of two dependent table reads per coefficient, so one
// evaluation on its own spends most of its time waiting rather than computing. The eight points are
// independent, so interleaving them lets those reads overlap, and each coefficient is fetched once
// for all eight. Syndrome calculation evaluates the same codeword at nsym points and is where a
// large package's decode time goes; batching it this way measured 2.6x faster than one point per
// pass, and eight chains a further 10% over four (past that the values spill).
func (f *rsField) polyEvalLog8(poly []int, l0, l1, l2, l3, l4, l5, l6, l7 int) (int, int, int, int, int, int, int, int) {
	gfLog, gfExp := f.gfLog, f.gfExp
	c0 := poly[0]
	y0, y1, y2, y3, y4, y5, y6, y7 := c0, c0, c0, c0, c0, c0, c0, c0
	for _, c := range poly[1:] {
		if y0 != 0 {
			y0 = int(gfExp[int(gfLog[y0])+l0])
		}
		if y1 != 0 {
			y1 = int(gfExp[int(gfLog[y1])+l1])
		}
		if y2 != 0 {
			y2 = int(gfExp[int(gfLog[y2])+l2])
		}
		if y3 != 0 {
			y3 = int(gfExp[int(gfLog[y3])+l3])
		}
		if y4 != 0 {
			y4 = int(gfExp[int(gfLog[y4])+l4])
		}
		if y5 != 0 {
			y5 = int(gfExp[int(gfLog[y5])+l5])
		}
		if y6 != 0 {
			y6 = int(gfExp[int(gfLog[y6])+l6])
		}
		if y7 != 0 {
			y7 = int(gfExp[int(gfLog[y7])+l7])
		}
		y0 ^= c
		y1 ^= c
		y2 ^= c
		y3 ^= c
		y4 ^= c
		y5 ^= c
		y6 ^= c
		y7 ^= c
	}
	return y0, y1, y2, y3, y4, y5, y6, y7
}

func (f *rsField) rsGeneratorPoly(nsym, fcr, generator int) []int {
	g := []int{1}
	for i := 0; i < nsym; i++ {
		g = f.polyMul(g, []int{1, f.pow(generator, i+fcr)})
	}
	return g
}

func (f *rsField) rsEncodeMsg(msgIn []int, nsym, fcr, generator int, gen []int) ([]int, error) {
	if len(msgIn)+nsym > f.fieldCharac {
		return nil, fmt.Errorf("message is too long (%d when max is %d)", len(msgIn)+nsym, f.fieldCharac)
	}
	if gen == nil {
		gen = f.rsGeneratorPoly(nsym, fcr, generator)
	}

	msgOut := make([]int, len(msgIn)+len(gen)-1)
	copy(msgOut, msgIn)

	lgen := make([]int, len(gen))
	for j := range gen {
		lgen[j] = int(f.gfLog[gen[j]])
	}

	for i := 0; i < len(msgIn); i++ {
		coef := msgOut[i]
		if coef != 0 {
			lcoef := int(f.gfLog[coef])
			for j := 1; j < len(gen); j++ {
				msgOut[i+j] ^= int(f.gfExp[lcoef+lgen[j]])
			}
		}
	}

	copy(msgOut[:len(msgIn)], msgIn)
	return msgOut, nil
}

func maxInSlice(s []int) int {
	m := s[0]
	for _, v := range s[1:] {
		if v > m {
			m = v
		}
	}
	return m
}

func reverseInts(s []int) []int {
	n := len(s)
	r := make([]int, n)
	for i := 0; i < n; i++ {
		r[i] = s[n-1-i]
	}
	return r
}

// logRoot returns log(generator^(i+fcr)), the value polyEvalLog needs to evaluate a codeword at
// the i-th root of the generator polynomial.
func (f *rsField) logRoot(i, fcr, logGen int) int {
	r := (logGen * (i + fcr)) % f.fieldCharac
	if r < 0 {
		r += f.fieldCharac
	}
	return r
}

// rsCalcSyndromes evaluates the codeword at the nsym roots of the generator polynomial. It costs
// nsym * len(msg) field multiplications, which makes it the most expensive step of a decode with
// large nsym. The roots are independent, so they are taken eight at a time within a pass (see
// polyEvalLog8) and the passes are spread over all cores; each worker writes its own synd entries.
func (f *rsField) rsCalcSyndromes(msg []int, nsym, fcr, generator int) []int {
	synd := make([]int, nsym+1)
	logGen := int(f.gfLog[generator])
	batches := nsym / 8
	evalBatch := func(q int) {
		i := q * 8
		y0, y1, y2, y3, y4, y5, y6, y7 := f.polyEvalLog8(msg,
			f.logRoot(i, fcr, logGen), f.logRoot(i+1, fcr, logGen),
			f.logRoot(i+2, fcr, logGen), f.logRoot(i+3, fcr, logGen),
			f.logRoot(i+4, fcr, logGen), f.logRoot(i+5, fcr, logGen),
			f.logRoot(i+6, fcr, logGen), f.logRoot(i+7, fcr, logGen))
		synd[i+1], synd[i+2], synd[i+3], synd[i+4] = y0, y1, y2, y3
		synd[i+5], synd[i+6], synd[i+7], synd[i+8] = y4, y5, y6, y7
	}
	if nsym*len(msg) >= parallelWorkThreshold {
		parallelFor(batches, evalBatch)
	} else {
		for q := 0; q < batches; q++ {
			evalBatch(q)
		}
	}
	for i := batches * 8; i < nsym; i++ {
		synd[i+1] = f.polyEvalLog(msg, f.logRoot(i, fcr, logGen))
	}
	return synd
}

// syndromesAllZero reports whether the codeword satisfies every parity check. Only the verdict is
// needed, so the serial path stops at the first nonzero syndrome and the parallel path lets workers
// give up as soon as another one has found a mismatch.
func (f *rsField) syndromesAllZero(msg []int, nsym, fcr, generator int) bool {
	logGen := int(f.gfLog[generator])
	batches := nsym / 8
	batchBad := func(q int) bool {
		i := q * 8
		y0, y1, y2, y3, y4, y5, y6, y7 := f.polyEvalLog8(msg,
			f.logRoot(i, fcr, logGen), f.logRoot(i+1, fcr, logGen),
			f.logRoot(i+2, fcr, logGen), f.logRoot(i+3, fcr, logGen),
			f.logRoot(i+4, fcr, logGen), f.logRoot(i+5, fcr, logGen),
			f.logRoot(i+6, fcr, logGen), f.logRoot(i+7, fcr, logGen))
		return y0|y1|y2|y3|y4|y5|y6|y7 != 0
	}
	tailBad := func() bool {
		for i := batches * 8; i < nsym; i++ {
			if f.polyEvalLog(msg, f.logRoot(i, fcr, logGen)) != 0 {
				return true
			}
		}
		return false
	}

	if nsym*len(msg) < parallelWorkThreshold {
		for q := 0; q < batches; q++ {
			if batchBad(q) {
				return false
			}
		}
		return !tailBad()
	}
	var bad atomic.Bool
	parallelFor(batches, func(q int) {
		if bad.Load() {
			return
		}
		if batchBad(q) {
			bad.Store(true)
		}
	})
	if bad.Load() {
		return false
	}
	return !tailBad()
}

func (f *rsField) rsForneySyndromes(synd []int, pos []int, nmess, generator int) []int {
	erasePosReversed := make([]int, len(pos))
	for i, p := range pos {
		erasePosReversed[i] = nmess - 1 - p
	}
	fsynd := make([]int, len(synd)-1)
	copy(fsynd, synd[1:])

	for i := range pos {
		x := f.pow(generator, erasePosReversed[i])
		for j := 0; j < len(fsynd)-1; j++ {
			fsynd[j] = f.mul(fsynd[j], x) ^ fsynd[j+1]
		}
	}
	return fsynd
}

// rsFindErrataLocator builds the errata locator, whose coefficients run from the highest degree
// down. Each position contributes a factor (X_i*x + 1), applied in place: composing it with polyMul
// reallocated and rescanned the whole polynomial once per position, so filling a package with
// thousands of gaps spent most of its time in the allocator.
func (f *rsField) rsFindErrataLocator(ePos []int, generator int) []int {
	eLoc := make([]int, 1, len(ePos)+1)
	eLoc[0] = 1
	for _, p := range ePos {
		X := f.pow(generator, p)
		eLoc = append(eLoc, 0)
		for i := len(eLoc) - 2; i >= 0; i-- {
			a := eLoc[i]
			eLoc[i+1] ^= a
			eLoc[i] = f.mul(a, X)
		}
	}
	return eLoc
}

func (f *rsField) rsFindErrorEvaluator(synd, errLoc []int, nsym int) []int {
	divisor := make([]int, nsym+2)
	divisor[0] = 1
	_, remainder := f.polyDiv(f.polyMul(synd, errLoc), divisor)
	return remainder
}

func (f *rsField) rsFindErrorLocator(synd []int, nsym int, eraseLoc []int, eraseCount int) ([]int, error) {
	var errLoc, oldLoc []int
	if len(eraseLoc) > 0 {
		errLoc = make([]int, len(eraseLoc))
		copy(errLoc, eraseLoc)
		oldLoc = make([]int, len(eraseLoc))
		copy(oldLoc, eraseLoc)
	} else {
		errLoc = []int{1}
		oldLoc = []int{1}
	}

	syndShift := 0
	if len(synd) > nsym {
		syndShift = len(synd) - nsym
	}
	for i := 0; i < nsym-eraseCount; i++ {
		var K int
		if len(eraseLoc) > 0 {
			K = eraseCount + i + syndShift
		} else {
			K = i + syndShift
		}
		delta := synd[K]
		for j := 1; j < len(errLoc); j++ {
			delta ^= f.mul(errLoc[len(errLoc)-1-j], synd[K-j])
		}

		oldLoc = append(oldLoc, 0)
		if delta != 0 {
			if len(oldLoc) > len(errLoc) {
				newLoc := f.polyScale(oldLoc, delta)
				oldLoc = f.polyScale(errLoc, f.inverse(delta))
				errLoc = newLoc
			}
			errLoc = f.polyAdd(errLoc, f.polyScale(oldLoc, delta))
		}
	}

	start := 0
	for start < len(errLoc) && errLoc[start] == 0 {
		start++
	}
	errLoc = errLoc[start:]
	errs := len(errLoc) - 1
	if (errs-eraseCount)*2+eraseCount > nsym {
		return nil, &ReedSolomonError{Msg: "too many errors to correct"}
	}
	return errLoc, nil
}

func (f *rsField) rsFindErrors(errLoc []int, nmess, generator int) ([]int, error) {
	errs := len(errLoc) - 1
	var errPos []int
	for i := 0; i < nmess; i++ {
		if f.polyEval(errLoc, f.pow(generator, i)) == 0 {
			errPos = append(errPos, nmess-1-i)
		}
	}
	if len(errPos) != errs {
		return nil, &ReedSolomonError{Msg: "chien search found invalid number of errors"}
	}
	return errPos, nil
}

// rsCorrectMsg corrects one codeword. plan may be nil; when it is not, and it was built for exactly
// these erasures, the erasure-only fast path reuses its precomputed positions instead of redoing
// work that is quadratic in the gap count.
func (f *rsField) rsCorrectMsg(msgIn []int, nsym, fcr, generator int, erasePos []int, onlyErasures bool, plan *errataPlan) (msg, ecc, errataPos []int, err error) {
	if len(msgIn) > f.fieldCharac {
		return nil, nil, nil, fmt.Errorf("message is too long (%d when max is %d)", len(msgIn), f.fieldCharac)
	}

	msgOut := make([]int, len(msgIn))
	copy(msgOut, msgIn)
	if erasePos == nil {
		erasePos = []int{}
	} else {
		for _, ep := range erasePos {
			msgOut[ep] = 0
		}
	}
	if len(erasePos) > nsym {
		return nil, nil, nil, &ReedSolomonError{Msg: "too many erasures to correct"}
	}

	split := func(corrected []int) (msgPart, eccPart []int) {
		msgPart = make([]int, len(corrected)-nsym)
		copy(msgPart, corrected[:len(corrected)-nsym])
		eccPart = make([]int, nsym)
		copy(eccPart, corrected[len(corrected)-nsym:])
		return msgPart, eccPart
	}

	// Erasures alone explain the damage in the common case: the caller knows exactly which strands
	// are missing, and the symbols it did supply came from hash-verified strands. Correcting just
	// those positions skips Berlekamp-Massey and the Chien search, whose cost grows with
	// nsym - erasures and therefore peaks when almost nothing is missing. The parity re-check makes
	// a wrong guess a retry below rather than corrupt output.
	if len(erasePos) > 0 {
		// rsCorrectErrata reduces the error evaluator mod x^(len(erasePos)+1), so syndromes past
		// that point cannot reach the result. Computing all nsym of them, as this used to, threw
		// away nsym-len(erasePos)-1 full codeword evaluations.
		need := len(erasePos) + 1
		if need > nsym {
			need = nsym
		}
		syndCorr := f.rsCalcSyndromes(msgOut, need, fcr, generator)
		if !plan.covers(erasePos, len(msgOut)) {
			plan, _ = f.newErrataPlan(erasePos, len(msgOut), fcr, generator)
		}
		if candidate, cerr := f.correctWithPlan(msgOut, syndCorr, plan); cerr == nil {
			if f.syndromesAllZero(candidate, nsym, fcr, generator) {
				msgPart, eccPart := split(candidate)
				return msgPart, eccPart, erasePos, nil
			}
		}
	} else if f.syndromesAllZero(msgOut, nsym, fcr, generator) {
		msgPart, eccPart := split(msgOut)
		return msgPart, eccPart, erasePos, nil
	}
	if onlyErasures {
		return nil, nil, nil, &ReedSolomonError{Msg: "could not correct message with erasures alone"}
	}

	// Some supplied symbol is wrong too, so locate the unknown error positions as well. This needs
	// the complete syndrome vector.
	synd := f.rsCalcSyndromes(msgOut, nsym, fcr, generator)
	fsynd := f.rsForneySyndromes(synd, erasePos, len(msgOut), generator)
	errLoc, findErr := f.rsFindErrorLocator(fsynd, nsym, nil, len(erasePos))
	if findErr != nil {
		return nil, nil, nil, findErr
	}
	errLocRev := reverseInts(errLoc)
	errPos, err := f.rsFindErrors(errLocRev, len(msgOut), generator)
	if err != nil {
		return nil, nil, nil, err
	}

	allErrPos := make([]int, 0, len(erasePos)+len(errPos))
	allErrPos = append(allErrPos, erasePos...)
	allErrPos = append(allErrPos, errPos...)
	corrected, err := f.rsCorrectErrata(msgOut, synd, allErrPos, fcr, generator)
	if err != nil {
		return nil, nil, nil, err
	}

	// Re-check every parity equation: this is what makes a mis-correction a reported failure rather
	// than silently wrong data. Only the verdict matters, so bail at the first nonzero syndrome.
	if !f.syndromesAllZero(corrected, nsym, fcr, generator) {
		return nil, nil, nil, &ReedSolomonError{Msg: "could not correct message"}
	}

	msgPart, eccPart := split(corrected)
	return msgPart, eccPart, allErrPos, nil
}

func (f *rsField) rsCheck(msg []int, nsym, fcr, generator int) bool {
	return maxInSlice(f.rsCalcSyndromes(msg, nsym, fcr, generator)) == 0
}

type RSCodec struct {
	nsym      int
	nsize     int
	fcr       int
	prim      int
	generator int
	cExp      int
	field     *rsField
}

type genKey struct {
	field     fieldKey
	nsym, fcr int
}

var (
	genCacheMu sync.Mutex
	genCache   = map[genKey][]int{}
)

// generatorPoly returns the shared, read-only generator polynomial for this codec. Building it
// costs O(nsym^2) field operations, so it is computed once per (field, nsym, fcr) and never at all
// for a decode-only codec: rsCorrectMsg works from syndromes and does not need it.
func (c *RSCodec) generatorPoly() []int {
	key := genKey{
		field: fieldKey{prim: c.prim, generator: c.generator, cExp: c.cExp},
		nsym:  c.nsym,
		fcr:   c.fcr,
	}
	genCacheMu.Lock()
	defer genCacheMu.Unlock()
	if g, ok := genCache[key]; ok {
		return g
	}
	g := c.field.rsGeneratorPoly(c.nsym, c.fcr, c.generator)
	genCache[key] = g
	return g
}

func NewRSCodec(nsym int) *RSCodec {
	return NewRSCodecFull(nsym, DefaultNSize, DefaultFCR, DefaultPrim, DefaultGenerator, DefaultCExp)
}

func NewRSCodecFull(nsym, nsize, fcr, prim, generator, cExp int) *RSCodec {
	if nsym >= nsize {
		panic("ecc symbols must satisfy nsym < nsize")
	}
	if cExp <= 0 {
		panic("cExp must be positive")
	}
	if nsize > (1<<cExp)-1 {
		panic("nsize exceeds max code length for cExp")
	}

	return &RSCodec{
		nsym:      nsym,
		nsize:     nsize,
		fcr:       fcr,
		prim:      prim,
		generator: generator,
		cExp:      cExp,
		field:     cachedField(prim, generator, cExp),
	}
}

func (c *RSCodec) Encode(data []uint16) ([]uint16, error) {
	dataInts, err := symbolsToInts(data, c.cExp)
	if err != nil {
		return nil, err
	}
	var enc []int
	chunkSize := c.nsize - c.nsym
	gen := c.generatorPoly()
	for i := 0; i < len(dataInts); i += chunkSize {
		end := i + chunkSize
		if end > len(dataInts) {
			end = len(dataInts)
		}
		chunk := dataInts[i:end]
		encoded, encErr := c.field.rsEncodeMsg(chunk, c.nsym, c.fcr, c.generator, gen)
		if encErr != nil {
			return nil, encErr
		}
		enc = append(enc, encoded...)
	}
	return intsToSymbols(enc), nil
}

func (c *RSCodec) Decode(data []uint16, erasePos []int, onlyErasures bool) (dec, decFull []uint16, errataPos []int, err error) {
	return c.decode(data, erasePos, onlyErasures, nil)
}

// newErasurePlan precomputes the position half of an erasure-only correction so that several
// codewords with gaps in the same places can share it. It returns nil if the geometry rules the
// shortcut out, which decode then handles per codeword.
func (c *RSCodec) newErasurePlan(msgLen int, erasePos []int) *errataPlan {
	if len(erasePos) == 0 || msgLen > c.nsize {
		return nil
	}
	plan, err := c.field.newErrataPlan(erasePos, msgLen, c.fcr, c.generator)
	if err != nil {
		return nil
	}
	return plan
}

func (c *RSCodec) decode(data []uint16, erasePos []int, onlyErasures bool, plan *errataPlan) (dec, decFull []uint16, errataPos []int, err error) {
	dataInts, err := symbolsToInts(data, c.cExp)
	if err != nil {
		return nil, nil, nil, err
	}

	var decInts, decFullInts []int
	var errataPosAll []int
	currentErasePos := make([]int, len(erasePos))
	copy(currentErasePos, erasePos)

	for i := 0; i < len(dataInts); i += c.nsize {
		end := i + c.nsize
		if end > len(dataInts) {
			end = len(dataInts)
		}
		chunk := dataInts[i:end]

		var ePos []int
		if len(currentErasePos) > 0 {
			for _, x := range currentErasePos {
				if x < c.nsize {
					ePos = append(ePos, x)
				}
			}
			nextErasePos := make([]int, 0, len(currentErasePos))
			for _, x := range currentErasePos {
				if x >= c.nsize {
					nextErasePos = append(nextErasePos, x-c.nsize)
				}
			}
			currentErasePos = nextErasePos
		}

		rmes, recc, errata, decErr := c.field.rsCorrectMsg(chunk, c.nsym, c.fcr, c.generator, ePos, onlyErasures, plan)
		if decErr != nil {
			return nil, nil, nil, decErr
		}
		decInts = append(decInts, rmes...)
		decFullInts = append(decFullInts, rmes...)
		decFullInts = append(decFullInts, recc...)
		errataPosAll = append(errataPosAll, errata...)
	}

	return intsToSymbols(decInts), intsToSymbols(decFullInts), errataPosAll, nil
}

func (c *RSCodec) Check(data []uint16) []bool {
	dataInts := make([]int, len(data))
	for i, v := range data {
		dataInts[i] = int(v)
	}
	var checks []bool
	for i := 0; i < len(dataInts); i += c.nsize {
		end := i + c.nsize
		if end > len(dataInts) {
			end = len(dataInts)
		}
		chunk := dataInts[i:end]
		checks = append(checks, c.field.rsCheck(chunk, c.nsym, c.fcr, c.generator))
	}
	return checks
}

func (c *RSCodec) MaxErrata() (maxErrors, maxErasures int) {
	return c.nsym / 2, c.nsym
}

func RSEncode(data []uint16, nsym int, opts EncodeOptions) ([]uint16, error) {
	codec := NewRSCodec(nsym)
	encoded, err := codec.Encode(data)
	if err != nil {
		return nil, fmt.Errorf("rs encode: %w", err)
	}
	return encoded, nil
}

func RSDecode(data []uint16, nsym int, opts DecodeOptions) ([]uint16, []int, bool) {
	codec := NewRSCodec(nsym)
	_, decFull, errPos, err := codec.Decode(data, opts.Erasures, false)
	if err != nil {
		return nil, nil, false
	}
	return decFull, errPos, true
}

func symbolsToInts(data []uint16, cExp int) ([]int, error) {
	maxSymbol := (1 << cExp) - 1
	out := make([]int, len(data))
	for i, v := range data {
		if int(v) > maxSymbol {
			return nil, fmt.Errorf("symbol %d out of range for GF(2^%d): %d", i, cExp, v)
		}
		out[i] = int(v)
	}
	return out, nil
}

func intsToSymbols(data []int) []uint16 {
	out := make([]uint16, len(data))
	for i, v := range data {
		out[i] = uint16(v)
	}
	return out
}
