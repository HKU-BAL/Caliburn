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

// Reed-Solomon encoder/decoder in pure Go.
// Faithful port of the Python reedsolo library v1.7.0 by Tomer Filiba and Stephen Larroque.
// That library is available under the Unlicense or the MIT No Attribution License (MIT-0).
// See the repository NOTICE file.
// Supports simultaneous correction of erasures and errors: 2*errors + erasures <= nsym.

package rs8

import "fmt"

// ReedSolomonError indicates an unrecoverable RS decoding failure.
type ReedSolomonError struct {
	Msg string
}

func (e *ReedSolomonError) Error() string {
	return e.Msg
}

// ---------------------------------------------------------------------------
// Galois Field GF(2^cExp) arithmetic
// ---------------------------------------------------------------------------

type rsField struct {
	gfExp       []int
	gfLog       []int
	fieldCharac int
}

// gfMultNoLUT multiplies two GF elements without lookup tables (Russian Peasant algorithm).
// Used only during table initialization.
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
	gfExp := make([]int, fieldCharac*2)
	gfLog := make([]int, fieldCharac+1)

	x := 1
	for i := 0; i < fieldCharac; i++ {
		gfExp[i] = x
		gfLog[x] = i
		x = gfMultNoLUT(x, generator, prim, fieldCharac+1)
	}
	for i := fieldCharac; i < fieldCharac*2; i++ {
		gfExp[i] = gfExp[i-fieldCharac]
	}

	return &rsField{gfExp: gfExp, gfLog: gfLog, fieldCharac: fieldCharac}
}

// var defaultRSField = newRSField(0x11d, 2, 8)

func (f *rsField) mul(x, y int) int {
	if x == 0 || y == 0 {
		return 0
	}
	return f.gfExp[(f.gfLog[x]+f.gfLog[y])%f.fieldCharac]
}

func (f *rsField) div(x, y int) int {
	if y == 0 {
		panic("GF division by zero")
	}
	if x == 0 {
		return 0
	}
	return f.gfExp[(f.gfLog[x]+f.fieldCharac-f.gfLog[y])%f.fieldCharac]
}

func (f *rsField) pow(x, power int) int {
	i := (f.gfLog[x] * power) % f.fieldCharac
	if i < 0 {
		i += f.fieldCharac
	}
	return f.gfExp[i]
}

func (f *rsField) inverse(x int) int {
	return f.gfExp[f.fieldCharac-f.gfLog[x]]
}

// ---------------------------------------------------------------------------
// GF polynomial operations (highest-degree coefficient first)
// ---------------------------------------------------------------------------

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
		lp[i] = f.gfLog[p[i]]
	}
	for j := range q {
		if q[j] != 0 {
			lq := f.gfLog[q[j]]
			for i := range p {
				if p[i] != 0 {
					r[i+j] ^= f.gfExp[lp[i]+lq]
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
	y := poly[0]
	for i := 1; i < len(poly); i++ {
		y = f.mul(y, x) ^ poly[i]
	}
	return y
}

// ---------------------------------------------------------------------------
// Reed-Solomon encoding
// ---------------------------------------------------------------------------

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
		lgen[j] = f.gfLog[gen[j]]
	}

	for i := 0; i < len(msgIn); i++ {
		coef := msgOut[i]
		if coef != 0 {
			lcoef := f.gfLog[coef]
			for j := 1; j < len(gen); j++ {
				msgOut[i+j] ^= f.gfExp[lcoef+lgen[j]]
			}
		}
	}

	copy(msgOut[:len(msgIn)], msgIn)
	return msgOut, nil
}

// ---------------------------------------------------------------------------
// Reed-Solomon decoding
// ---------------------------------------------------------------------------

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

func (f *rsField) rsCalcSyndromes(msg []int, nsym, fcr, generator int) []int {
	synd := make([]int, nsym+1)
	for i := 0; i < nsym; i++ {
		synd[i+1] = f.polyEval(msg, f.pow(generator, i+fcr))
	}
	return synd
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

func (f *rsField) rsFindErrataLocator(ePos []int, generator int) []int {
	eLoc := []int{1}
	for _, i := range ePos {
		eLoc = f.polyMul(eLoc, f.polyAdd([]int{1}, []int{f.pow(generator, i), 0}))
	}
	return eLoc
}

func (f *rsField) rsFindErrorEvaluator(synd, errLoc []int, nsym int) []int {
	divisor := make([]int, nsym+2)
	divisor[0] = 1
	_, remainder := f.polyDiv(f.polyMul(synd, errLoc), divisor)
	return remainder
}

func (f *rsField) rsCorrectErrata(msgIn, synd []int, errPos []int, fcr, generator int) ([]int, error) {
	msg := make([]int, len(msgIn))
	copy(msg, msgIn)

	coefPos := make([]int, len(errPos))
	for i, p := range errPos {
		coefPos[i] = len(msg) - 1 - p
	}

	errLoc := f.rsFindErrataLocator(coefPos, generator)

	syndRev := reverseInts(synd)
	errEval := f.rsFindErrorEvaluator(syndRev, errLoc, len(errLoc)-1)
	errEval = reverseInts(errEval)

	X := make([]int, len(coefPos))
	for i := range coefPos {
		l := f.fieldCharac - coefPos[i]
		X[i] = f.pow(generator, -l)
	}

	E := make([]int, len(msg))
	Xlength := len(X)
	for i, Xi := range X {
		XiInv := f.inverse(Xi)

		errLocPrimeTmp := make([]int, 0, Xlength-1)
		for j := 0; j < Xlength; j++ {
			if j != i {
				errLocPrimeTmp = append(errLocPrimeTmp, 1^f.mul(XiInv, X[j]))
			}
		}

		errLocPrime := 1
		for _, coef := range errLocPrimeTmp {
			errLocPrime = f.mul(errLocPrime, coef)
		}

		if errLocPrime == 0 {
			return nil, &ReedSolomonError{Msg: "Decoding failed: Forney algorithm could not properly detect where the errors are located (errata locator prime is 0)."}
		}

		errEvalRev := reverseInts(errEval)
		y := f.polyEval(errEvalRev, XiInv)
		y = f.mul(f.pow(Xi, 1-fcr), y)

		magnitude := f.div(y, errLocPrime)
		E[errPos[i]] = magnitude
	}

	msg = f.polyAdd(msg, E)
	return msg, nil
}

// rsFindErrorLocator uses the Berlekamp-Massey algorithm.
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
		return nil, &ReedSolomonError{Msg: "Too many errors to correct"}
	}

	return errLoc, nil
}

// rsFindErrors locates error positions via Chien search.
func (f *rsField) rsFindErrors(errLoc []int, nmess, generator int) ([]int, error) {
	errs := len(errLoc) - 1
	var errPos []int
	for i := 0; i < nmess; i++ {
		if f.polyEval(errLoc, f.pow(generator, i)) == 0 {
			errPos = append(errPos, nmess-1-i)
		}
	}
	if len(errPos) != errs {
		return nil, &ReedSolomonError{Msg: "Too many (or few) errors found by Chien Search for the errata locator polynomial!"}
	}
	return errPos, nil
}

// rsCorrectMsg is the main RS decoding function for a single codeword.
// It simultaneously corrects both erasures (known positions) and errors (unknown positions)
// subject to the constraint: 2*errors + erasures <= nsym.
func (f *rsField) rsCorrectMsg(msgIn []int, nsym, fcr, generator int, erasePos []int, onlyErasures bool) (msg, ecc, errataPos []int, err error) {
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
		return nil, nil, nil, &ReedSolomonError{Msg: "Too many erasures to correct"}
	}

	synd := f.rsCalcSyndromes(msgOut, nsym, fcr, generator)
	if maxInSlice(synd) == 0 {
		msgPart := make([]int, len(msgOut)-nsym)
		copy(msgPart, msgOut[:len(msgOut)-nsym])
		eccPart := make([]int, nsym)
		copy(eccPart, msgOut[len(msgOut)-nsym:])
		return msgPart, eccPart, erasePos, nil
	}

	var errPos []int
	if onlyErasures {
		errPos = []int{}
	} else {
		fsynd := f.rsForneySyndromes(synd, erasePos, len(msgOut), generator)
		errLoc, findErr := f.rsFindErrorLocator(fsynd, nsym, nil, len(erasePos))
		if findErr != nil {
			return nil, nil, nil, findErr
		}
		errLocRev := reverseInts(errLoc)
		errPos, err = f.rsFindErrors(errLocRev, len(msgOut), generator)
		if err != nil {
			return nil, nil, nil, err
		}
	}

	allErrPos := make([]int, 0, len(erasePos)+len(errPos))
	allErrPos = append(allErrPos, erasePos...)
	allErrPos = append(allErrPos, errPos...)

	msgOut, err = f.rsCorrectErrata(msgOut, synd, allErrPos, fcr, generator)
	if err != nil {
		return nil, nil, nil, err
	}

	synd = f.rsCalcSyndromes(msgOut, nsym, fcr, generator)
	if maxInSlice(synd) > 0 {
		return nil, nil, nil, &ReedSolomonError{Msg: "Could not correct message"}
	}

	msgPart := make([]int, len(msgOut)-nsym)
	copy(msgPart, msgOut[:len(msgOut)-nsym])
	eccPart := make([]int, nsym)
	copy(eccPart, msgOut[len(msgOut)-nsym:])
	return msgPart, eccPart, allErrPos, nil
}

func (f *rsField) rsCheck(msg []int, nsym, fcr, generator int) bool {
	return maxInSlice(f.rsCalcSyndromes(msg, nsym, fcr, generator)) == 0
}

// ---------------------------------------------------------------------------
// RSCodec — high-level codec with automatic chunking
// ---------------------------------------------------------------------------

// RSCodec is a Reed-Solomon encoder/decoder supporting automatic chunking
// for messages longer than nsize-nsym bytes.
type RSCodec struct {
	nsym      int
	nsize     int
	fcr       int
	prim      int
	generator int
	cExp      int
	field     *rsField
	gen       map[int][]int
}

// NewRSCodec creates an RSCodec with the given number of ECC symbols
// using default GF(2^8) parameters (prim=0x11d, generator=2, fcr=0, nsize=255).
func NewRSCodec(nsym int) *RSCodec {
	return NewRSCodecFull(nsym, 255, 0, 0x11d, 2, 8)
}

// NewRSCodecFull creates an RSCodec with fully specified parameters.
func NewRSCodecFull(nsym, nsize, fcr, prim, generator, cExp int) *RSCodec {
	if nsym >= nsize {
		panic("ECC symbols must be strictly less than the total message length (nsym < nsize)")
	}

	field := newRSField(prim, generator, cExp)
	gen := make(map[int][]int)
	gen[nsym] = field.rsGeneratorPoly(nsym, fcr, generator)

	return &RSCodec{
		nsym:      nsym,
		nsize:     nsize,
		fcr:       fcr,
		prim:      prim,
		generator: generator,
		cExp:      cExp,
		field:     field,
		gen:       gen,
	}
}

// Encode appends ECC symbols to data, returning the full codeword.
// Handles chunking automatically for messages longer than nsize-nsym.
func (c *RSCodec) Encode(data []byte) ([]byte, error) {
	dataInts := bytesToInts(data)
	var enc []int
	chunkSize := c.nsize - c.nsym
	for i := 0; i < len(dataInts); i += chunkSize {
		end := i + chunkSize
		if end > len(dataInts) {
			end = len(dataInts)
		}
		chunk := dataInts[i:end]
		encoded, err := c.field.rsEncodeMsg(chunk, c.nsym, c.fcr, c.generator, c.gen[c.nsym])
		if err != nil {
			return nil, err
		}
		enc = append(enc, encoded...)
	}
	return intsToBytes(enc), nil
}

// Decode repairs a codeword and returns (message, full_codeword, errata_positions, error).
// erasePos gives known erasure positions; set to nil if there are none.
func (c *RSCodec) Decode(data []byte, erasePos []int, onlyErasures bool) (dec, decFull []byte, errataPos []int, err error) {
	dataInts := bytesToInts(data)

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
			newErasePos := make([]int, 0)
			for _, x := range currentErasePos {
				if x >= c.nsize {
					newErasePos = append(newErasePos, x-c.nsize)
				}
			}
			currentErasePos = newErasePos
		}

		rmes, recc, errata, decErr := c.field.rsCorrectMsg(chunk, c.nsym, c.fcr, c.generator, ePos, onlyErasures)
		if decErr != nil {
			return nil, nil, nil, decErr
		}

		decInts = append(decInts, rmes...)
		decFullInts = append(decFullInts, rmes...)
		decFullInts = append(decFullInts, recc...)
		errataPosAll = append(errataPosAll, errata...)
	}

	return intsToBytes(decInts), intsToBytes(decFullInts), errataPosAll, nil
}

// Check returns true per chunk if the codeword is error-free.
func (c *RSCodec) Check(data []byte) []bool {
	dataInts := bytesToInts(data)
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

// MaxErrata returns the maximum number of (errors, erasures) that can be independently corrected.
func (c *RSCodec) MaxErrata() (maxErrors, maxErasures int) {
	return c.nsym / 2, c.nsym
}

// ---------------------------------------------------------------------------
// Helpers
// ---------------------------------------------------------------------------

func bytesToInts(b []byte) []int {
	r := make([]int, len(b))
	for i, v := range b {
		r[i] = int(v)
	}
	return r
}

func intsToBytes(s []int) []byte {
	r := make([]byte, len(s))
	for i, v := range s {
		r[i] = byte(v)
	}
	return r
}
