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

import (
	"runtime"
	"sync"
	"sync/atomic"
)

// parallelWorkThreshold is the number of field operations a loop must be worth before it is split
// across goroutines. Below it the spawn/join cost dominates.
//
// A field operation is a few nanoseconds and spawning the helpers costs single-digit microseconds,
// so this sits well above break-even: it is low enough that a loop worth a fraction of a
// millisecond still gets all cores, because the cost of guessing wrong here is a loop that silently
// runs serially at a tenth of the speed.
const parallelWorkThreshold = 1 << 18

// parallelFor runs fn(0..n-1) over the calling goroutine plus up to GOMAXPROCS-1 helpers.
//
// RS decoding is parallelised at this level only - inside one column's syndrome and Forney loops,
// where the iteration count is nsym or the erasure count. The enclosing column and package loops
// stay serial on purpose: those have just a handful of iterations.
//
// After-round RS may recover several packages concurrently, so this can be entered from many
// goroutines at the same time. It deliberately does not ration workers between them: capping a
// shared budget gave the first caller every helper and left the rest fully serial, which measured
// 1.7x slower than letting each loop ask for all cores and having the scheduler share them.
func parallelFor(n int, fn func(i int)) {
	if n <= 0 {
		return
	}
	helpers := runtime.GOMAXPROCS(0)
	if helpers > n {
		helpers = n
	}
	helpers--
	if helpers <= 0 {
		for i := 0; i < n; i++ {
			fn(i)
		}
		return
	}

	var next atomic.Int64
	work := func() {
		for {
			i := int(next.Add(1)) - 1
			if i >= n {
				return
			}
			fn(i)
		}
	}
	var wg sync.WaitGroup
	wg.Add(helpers)
	for w := 0; w < helpers; w++ {
		go func() {
			defer wg.Done()
			work()
		}()
	}
	work()
	wg.Wait()
}
