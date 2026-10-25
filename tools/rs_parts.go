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
	"bytes"
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"
)

type blockReader interface {
	BlockDecoded(id int) bool
	CompressedBlock(id int) (CompressedBlock, bool)
}

func TryToRecoverSinglePackage(set *IDtobeDecode, pkgIdx int, params *Params) ([]CompressedBlock, []int, bool) {
	return tryRecoverPackage(set, set.MaxID, pkgIdx, params)
}

func tryRecoverPackage(src blockReader, maxID, pkgIdx int, params *Params) ([]CompressedBlock, []int, bool) {
	suppseq := params.Suppseq
	dataPayloadLen := params.PayloadLen - params.AddrHighBits
	strandsNum := PkgStrandsCount(pkgIdx, maxID, params)
	maxPkg := maxPackageNumByParams(params)

	start := pkgIdx * maxPkg
	erasures := make([]int, 0)

	for i := start; i < start+strandsNum; i++ {
		if !src.BlockDecoded(i) {
			erasures = append(erasures, i-start)
		}
	}

	if len(erasures) > suppseq {
		return nil, nil, false
	}

	packageBits := make([]int, strandsNum*dataPayloadLen)
	for i := start; i < start+strandsNum; i++ {
		if b, ok := src.CompressedBlock(i); ok {
			local := i - start
			payload := unpackWordsToPayloadSegs(b.PayloadWords, params)
			flat := UnpackPayloadToFlat(payload, params)
			copy(packageBits[local*dataPayloadLen:(local+1)*dataPayloadLen], flat)
		}
	}

	recoveredBits, ok := recoverPackageBitsByParams(packageBits, dataPayloadLen, erasures, suppseq, params)
	if !ok {
		return nil, nil, false
	}

	recoveredBlocks := make([]CompressedBlock, 0, strandsNum)
	for j := 0; j < strandsNum; j++ {
		blockID := start + j
		if blockID >= maxID {
			continue
		}
		addrHigh := GlobalToAddrHigh(blockID, params)

		startBit := j * dataPayloadLen
		endBit := startBit + dataPayloadLen
		dataBits := recoveredBits[startBit:endBit]

		payload := make([]int, len(params.PayloadLenSet))
		dataOff := 0
		for k := 0; k < len(params.PayloadLenSet); k++ {
			segLen := params.PayloadLenSet[k]
			w := 0
			if k < len(params.AddrHighSegWidth) {
				w = params.AddrHighSegWidth[k]
			}
			if w > 0 {
				part := AddrHighChunk(addrHigh, params, k)
				addrBits := UnpackIntToBits(part, w)
				dataCount := segLen - w
				combined := make([]int, segLen)
				copy(combined, addrBits)
				copy(combined[w:], dataBits[dataOff:dataOff+dataCount])
				payload[k] = PackBitsToInt(combined)
				dataOff += dataCount
			} else {
				payload[k] = PackBitsToInt(dataBits[dataOff : dataOff+segLen])
				dataOff += segLen
			}
		}
		recoveredBlocks = append(recoveredBlocks, CompressedBlock{
			BlockID:      blockID,
			PayloadWords: PackPayloadSegsForCompressed(payload, params),
		})
	}

	return recoveredBlocks, erasures, true
}

func afterRoundRSByParts(set *IDtobeDecode, threads int, params *Params, rsMissingThreshold int, pkgRecovered []bool) int {
	blocknum := set.MaxID
	blocksBefore := countDecodedBlocks(set, blocknum)
	pkgNum := PkgCountFromBlockNumByParams(blocknum, params)
	maxPkg := maxPackageNumByParams(params)
	partCap := blockPartCap(params)
	stride := payloadStride(params)
	dataDir := ""
	if set.sink != nil {
		dataDir = set.sink.dataDir
	}

	missLim := rsMissingThreshold
	if missLim <= 0 {
		missLim = params.Suppseq
	}

	partPkgs := map[int][]int{}
	attempted := 0
	for pkgIdx := 0; pkgIdx < pkgNum; pkgIdx++ {
		if pkgRecovered[pkgIdx] {
			continue
		}
		missing := set.PackageErasureCount(pkgIdx, maxPkg)
		if missing > missLim {
			continue
		}
		attempted++
		partIdx := partIndexForBlock(pkgIdx*maxPkg, partCap)
		partPkgs[partIdx] = append(partPkgs[partIdx], pkgIdx)
	}

	type partJob struct {
		partIdx int
		pkgs    []int
	}
	jobs := make([]partJob, 0, len(partPkgs))
	for idx, pkgs := range partPkgs {
		jobs = append(jobs, partJob{partIdx: idx, pkgs: pkgs})
	}

	workerMax := threads
	if workerMax <= 0 {
		workerMax = 1
	}
	if workerMax > len(jobs) {
		workerMax = len(jobs)
	}

	var recoveredPkgs atomic.Int64
	var recMu sync.Mutex
	markPkg := func(pkgIdx int) {
		recMu.Lock()
		pkgRecovered[pkgIdx] = true
		recMu.Unlock()
	}
	rsStart := time.Now()
	var next atomic.Int64
	var wg sync.WaitGroup
	wg.Add(workerMax)
	for w := 0; w < workerMax; w++ {
		go func() {
			defer wg.Done()
			for {
				ji := int(next.Add(1) - 1)
				if ji >= len(jobs) {
					return
				}
				job := jobs[ji]
				cache, err := loadPartBlockCache(BlocksPartPath(dataDir, job.partIdx), stride, partCap, job.partIdx)
				if err != nil {
					continue
				}
				for _, pkgIdx := range job.pkgs {
					missing := 0
					start := pkgIdx * maxPkg
					strands := PkgStrandsCount(pkgIdx, blocknum, params)
					for i := start; i < start+strands; i++ {
						if !cache.BlockDecoded(i) {
							missing++
						}
					}
					if missing == 0 {
						markPkg(pkgIdx)
						continue
					}
					allBlocks, _, ok := tryRecoverPackage(cache, blocknum, pkgIdx, params)
					if !ok {
						continue
					}
					markPkg(pkgIdx)
					recoveredPkgs.Add(1)
					for _, rb := range allBlocks {
						cache.put(rb)
						set.OverwriteCompressedDataBlock(rb)
					}
				}
			}
		}()
	}
	wg.Wait()
	rsElapsed := time.Since(rsStart)
	nRec := int(recoveredPkgs.Load())

	if attempted > 0 {
		fmt.Printf("  [After-round RS] %d/%d packages recovered from %d attempted in %v (%d part workers)\n",
			nRec, pkgNum, attempted, rsElapsed.Round(time.Millisecond), workerMax)
	}
	if nRec > 0 {
		blocksAfter := countDecodedBlocks(set, blocknum)
		fmt.Printf("  [After-round RS] decoded blocks: %d -> %d (+%d)\n",
			blocksBefore, blocksAfter, blocksAfter-blocksBefore)
	}
	return nRec
}

func reconstructFileByParts(dataDir string, threads int, blocknum int, params *Params, meta DecodeMeta) error {
	partCap := blockPartCap(params)
	stride := payloadStride(params)
	dataPayloadLen := params.PayloadLen - params.AddrHighBits
	nParts := (blocknum + partCap - 1) / partCap
	if nParts < 1 {
		nParts = 1
	}
	if threads <= 0 {
		threads = 1
	}
	if threads > nParts {
		threads = nParts
	}

	shardDir := filepath.Join(BlocksDir(dataDir), ".recon")
	if err := os.MkdirAll(shardDir, 0755); err != nil {
		return err
	}
	defer os.RemoveAll(shardDir)

	type shardErr struct {
		idx int
		err error
	}
	errCh := make(chan shardErr, nParts)
	var next atomic.Int64
	var wg sync.WaitGroup
	wg.Add(threads)
	for w := 0; w < threads; w++ {
		go func() {
			defer wg.Done()
			for {
				idx := int(next.Add(1) - 1)
				if idx >= nParts {
					return
				}
				err := writeReconShard(dataDir, shardDir, idx, partCap, stride, blocknum, dataPayloadLen, params)
				if err != nil {
					errCh <- shardErr{idx: idx, err: err}
				}
			}
		}()
	}
	wg.Wait()
	close(errCh)
	if se := <-errCh; se.err != nil {
		return se.err
	}

	outPath := filepath.Join(dataDir, "ReconstructedFile")
	out, err := os.Create(outPath)
	if err != nil {
		return err
	}
	bw := bufio.NewWriter(out)
	writer := &bitStreamWriter{bw: bw}
	for idx := 0; idx < nParts; idx++ {
		nBits, packed, err := readReconShard(reconShardPath(shardDir, idx))
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			_ = out.Close()
			return err
		}
		writer.WriteBits(bitsFromPackedLSB(packed, nBits))
	}
	writer.FlushPending()
	if err := bw.Flush(); err != nil {
		_ = out.Close()
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	rawLen := writer.rawLen
	trimmedLen := rawLen
	if meta.FileLen > 0 && meta.FileLen < rawLen {
		trimmedLen = meta.FileLen
		if err := os.Truncate(outPath, int64(trimmedLen)); err != nil {
			return err
		}
	}
	fmt.Printf("  Raw output:       %d bytes\n", rawLen)
	fmt.Printf("  Trimmed output:   %d bytes\n", trimmedLen)
	fmt.Printf("  Output file:      %s\n", outPath)
	fmt.Println("=====================================================")
	return nil
}

func reconShardPath(dir string, idx int) string {
	return filepath.Join(dir, fmt.Sprintf("part-%05d", idx))
}

func writeReconShard(dataDir, shardDir string, partIdx, partCap, stride, blocknum, dataPayloadLen int, params *Params) error {
	cache, err := loadPartBlockCache(BlocksPartPath(dataDir, partIdx), stride, partCap, partIdx)
	if err != nil {
		return err
	}
	var buf bytes.Buffer
	bw := bufio.NewWriter(&buf)
	out := &bitStreamWriter{bw: bw}
	nBits := 0
	writeBits := func(bits []int) {
		out.WriteBits(bits)
		nBits += len(bits)
	}

	writeID := func(id int) {
		if b, ok := cache.CompressedBlock(id); ok {
			payload := unpackWordsToPayloadSegs(b.PayloadWords, params)
			bits := UnpackPayloadToFlat(payload, params)
			if normalizeRSCode(params.RSCode) == "rs-14" {
				writeBits(bits)
			} else {
				out.WriteBytes(payloadBitsToDataBytesByParams(bits, dataPayloadLen, params))
				nBits += dataPayloadLen
			}
			return
		}
		if normalizeRSCode(params.RSCode) == "rs-14" {
			writeBits(make([]int, dataPayloadLen))
		} else {
			out.WriteBytes(payloadBitsToDataBytesByParams(make([]int, dataPayloadLen), dataPayloadLen, params))
			nBits += dataPayloadLen
		}
	}

	if params.Suppseq > 0 {
		maxPkg := maxPackageNumByParams(params)
		pkgNum := PkgCountFromBlockNumByParams(blocknum, params)
		for pkg := 0; pkg < pkgNum; pkg++ {
			if partIndexForBlock(pkg*maxPkg, partCap) != partIdx {
				continue
			}
			dc := PkgDataCount(pkg, blocknum, params)
			for j := 0; j < dc; j++ {
				id := pkg*maxPkg + j
				if id >= blocknum {
					break
				}
				writeID(id)
			}
		}
	} else {
		start := partIdx * partCap
		end := min(start+partCap, blocknum)
		for id := start; id < end; id++ {
			writeID(id)
		}
	}
	out.FlushPending()
	if err := bw.Flush(); err != nil {
		return err
	}
	return writeReconShardFile(reconShardPath(shardDir, partIdx), nBits, buf.Bytes())
}

func writeReconShardFile(path string, nBits int, packed []byte) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	var hdr [8]byte
	binary.LittleEndian.PutUint64(hdr[:], uint64(nBits))
	if _, err := f.Write(hdr[:]); err != nil {
		_ = f.Close()
		return err
	}
	if _, err := f.Write(packed); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}

func readReconShard(path string) (int, []byte, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return 0, nil, err
	}
	if len(data) < 8 {
		return 0, nil, fmt.Errorf("recon shard %s: short header", path)
	}
	nBits := int(binary.LittleEndian.Uint64(data[:8]))
	return nBits, data[8:], nil
}

func bitsFromPackedLSB(data []byte, nBits int) []int {
	out := make([]int, nBits)
	for i := 0; i < nBits; i++ {
		if i/8 >= len(data) {
			break
		}
		out[i] = int((data[i/8] >> uint(i&7)) & 1)
	}
	return out
}
