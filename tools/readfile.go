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
	"compress/gzip"
	"encoding/gob"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

type bytesinstrand struct {
	Content []byte
}

type PackageStrands struct {
	Strand []bytesinstrand
}

func Readfile(filepath string) string {
	data, _ := os.ReadFile(filepath)
	content := string(data)
	return content
}

func WriteStringToFile(content string, filepath string) error {
	file, err := os.OpenFile(filepath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0644)
	if err != nil {
		return fmt.Errorf("open file for write: %w", err)
	}
	defer file.Close()

	_, err = file.WriteString(content)
	if err != nil {
		return fmt.Errorf("write file: %w", err)
	}

	return nil
}

func File2bytes(content string) []byte {
	bytes := []byte(content)
	if len(bytes) == 0 {
		return nil
	}
	return bytes
}

func Bytes2File(bytes []byte) string {
	content := string(bytes)
	return content
}

func Bytes2Bits(bytes []byte) []int {
	bits := make([]int, 8*len(bytes))
	for i := 0; i < len(bytes); i++ {
		val := int(bytes[i])
		for j := 0; j < 8; j++ {
			bits[8*i+j] = val & 1
			val = val >> 1
		}
	}
	return bits
}

func Bits2Bytes(bits []int) []byte {
	bytesLen := (len(bits)-1)/8 + 1
	bytes := make([]byte, bytesLen)
	for i := 0; i < bytesLen; i++ {
		val := 0
		for j := 0; j < 8 && 8*i+j < len(bits); j++ {
			val += (bits[8*i+j] << j)
		}
		bytes[i] = byte(val)
	}

	return bytes
}

// bitStreamWriter reassembles file bytes from a flat payload bit stream. It must stay the exact
// inverse of Bytes2Bits: bit i of the stream is bit (i%8) of its byte, least significant first.
// Packing the other way round (MSB first) still round-trips lengths, so the symptom of getting this
// wrong is silent: every reconstructed byte comes out bit-reversed.
type bitStreamWriter struct {
	bw          *bufio.Writer
	rawLen      int
	pendingByte int
	pendingBits int
}

func (w *bitStreamWriter) WriteBits(bits []int) {
	for _, bit := range bits {
		w.pendingByte |= (bit & 1) << uint(w.pendingBits)
		w.pendingBits++
		if w.pendingBits == 8 {
			w.emit()
		}
	}
}

// WriteBytes emits whole bytes. A partially filled byte is flushed first, so a byte-oriented
// segment never starts mid-byte.
func (w *bitStreamWriter) WriteBytes(bs []byte) {
	w.FlushPending()
	if len(bs) == 0 {
		return
	}
	_, _ = w.bw.Write(bs)
	w.rawLen += len(bs)
}

// FlushPending writes out a partially filled byte, zero-padding the unused high bits.
func (w *bitStreamWriter) FlushPending() {
	if w.pendingBits == 0 {
		return
	}
	w.emit()
}

func (w *bitStreamWriter) emit() {
	_ = w.bw.WriteByte(byte(w.pendingByte))
	w.rawLen++
	w.pendingByte = 0
	w.pendingBits = 0
}

func File2BitsSmallArchive(content string, params *Params) []int {
	bytes := File2bytes(content)
	bits := Bytes2Bits(bytes)
	if params.Suppseq > 0 {
		bits = addParityBitsByParams(bits, params.PayloadLen, params.Suppseq, params)
	}
	return bits
}

func Bits2File(data []int) string {
	bytes := Bits2Bytes(data)
	return Bytes2File(bytes)
}

func ReadFastqgz(filepath string) ([]string, [][]int) {
	file, _ := os.Open(filepath)
	defer file.Close()
	reader, _ := gzip.NewReader(file)
	defer reader.Close()
	scanner := bufio.NewScanner(reader)
	linenum := 0
	sequence := make([]string, 0)
	qual := make([][]int, 0)
	for scanner.Scan() {
		if linenum&3 == 1 {
			sequence = append(sequence, scanner.Text())
		}
		if linenum&3 == 3 {
			temp := scanner.Text()
			qual_temp := make([]int, len(temp))
			for i := 0; i < len(temp); i++ {
				qual_temp[i] = int(temp[i]) - 33
			}
			qual = append(qual, qual_temp)
		}
		if linenum > 10 {
			break
		}
		linenum += 1
	}

	return sequence, qual

}

func GenFastaRaw(sequence []string, outPath string) {
	_ = os.MkdirAll(filepath.Dir(outPath), 0755)
	f, _ := os.Create(outPath)
	w := bufio.NewWriter(f)

	for i := 0; i < len(sequence); i++ {
		w.WriteString(">index_Unknown_" + strconv.Itoa(i) + "\n")
		w.WriteString(sequence[i] + "\n")
	}

	w.Flush()
	f.Close()
}

func ReadFastaRaw(filepath string) []string {
	file, _ := os.Open(filepath)
	defer file.Close()

	scanner := bufio.NewScanner(file)

	res := make([]string, 0)

	for scanner.Scan() {
		line := scanner.Text()
		if strings.HasPrefix(line, ">") {
			continue
		} else {
			if len(line) > 50 {
				res = append(res, line)
			}

		}
	}

	return res
}

func SaveBlockNum(filepath string, num int) error {
	file, _ := os.Create(filepath)
	_, err := file.WriteString(strconv.Itoa(num))
	return err
}

func ReadBlockNum(filepath string) (int, error) {
	data, _ := os.ReadFile(filepath)
	return strconv.Atoi(string(data))
}

func DeleteBlockNum(filepath string) error {
	return os.Remove(filepath)
}

// DecodeMetaFile returns the path to the DecodeMeta JSON manifest under dataDir
// (same directory as Origin, blocks, etc.).
func DecodeMetaFile(dataDir string) string {
	return filepath.Join(dataDir, "DecodeMeta")
}

// DecodeMeta holds decode session metadata (JSON file under data directory).
// Decode geometry is restored only via Preset (LookupPreset).
type DecodeMeta struct {
	Preset       string `json:"preset"`
	BlockNum     int    `json:"blockNum"`
	FileLen      int    `json:"fileLen"`
	Suppseq      int    `json:"suppseq,omitempty"`
	InputPath    string `json:"inputPath,omitempty"` // source file at encode time; used for post-decode block vs truth analysis
	PkgRecovered []bool `json:"pkgRecovered"`
	// RowDecodeDone is ignored on save. Per-row flags live in State/*.state bitmaps.
	RowDecodeDone []bool `json:"rowDecodeDone,omitempty"`
}

// alignRowDecodeMeta returns a copy of stored with length n (padded false / truncated).
func alignRowDecodeMeta(stored []bool, n int) []bool {
	if n <= 0 {
		return nil
	}
	out := make([]bool, n)
	if stored == nil {
		return out
	}
	for i := 0; i < len(stored) && i < n; i++ {
		out[i] = stored[i]
	}
	return out
}

// PkgCountFromBlockNum requires explicit RS source via params.
// Use PkgCountFromBlockNumByParams in all call sites.
func PkgCountFromBlockNum(blockNum int) int {
	panic("PkgCountFromBlockNum requires explicit params; use PkgCountFromBlockNumByParams")
}

// PkgCountFromBlockNumByParams returns package count using params-selected RS layout.
func PkgCountFromBlockNumByParams(blockNum int, params *Params) int {
	return pkgCountFromBlockNumByParams(blockNum, params)
}

// PkgStrandsCount returns the total number of strands (data + RS parity) in
// package pkgIdx.  blockNum is the total number of blocks including RS parity.
func PkgStrandsCount(pkgIdx, blockNum int, params *Params) int {
	return pkgStrandsCountByParams(pkgIdx, blockNum, params)
}

// PkgDataCount returns the number of data strands (excluding RS parity) in
// package pkgIdx.  blockNum is the total number of blocks including RS parity.
func PkgDataCount(pkgIdx, blockNum int, params *Params) int {
	return pkgDataCountByParams(pkgIdx, blockNum, params)
}

const decodeMetaHugeBytes = 8 << 20

// LoadDecodeMeta reads JSON decode metadata from path. A huge legacy rowDecodeDone
// array is skipped so an 11GB Encode-era file cannot be unmarshaled into memory.
func LoadDecodeMeta(path string) (DecodeMeta, error) {
	fi, err := os.Stat(path)
	if err != nil {
		return DecodeMeta{}, fmt.Errorf("read decode meta %q: %w", path, err)
	}
	if fi.Size() > decodeMetaHugeBytes {
		return loadDecodeMetaStreaming(path)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return DecodeMeta{}, fmt.Errorf("read decode meta %q: %w", path, err)
	}
	var m DecodeMeta
	if err := json.Unmarshal(data, &m); err != nil {
		return DecodeMeta{}, fmt.Errorf("decode meta JSON %q: %w", path, err)
	}
	m.RowDecodeDone = nil
	if m.PkgRecovered == nil {
		m.PkgRecovered = []bool{}
	}
	return m, nil
}

func loadDecodeMetaStreaming(path string) (DecodeMeta, error) {
	f, err := os.Open(path)
	if err != nil {
		return DecodeMeta{}, fmt.Errorf("read decode meta %q: %w", path, err)
	}
	defer f.Close()
	dec := json.NewDecoder(f)
	t, err := dec.Token()
	if err != nil {
		return DecodeMeta{}, err
	}
	if delim, ok := t.(json.Delim); !ok || delim != '{' {
		return DecodeMeta{}, fmt.Errorf("decode meta %q: expected object", path)
	}
	var m DecodeMeta
	for dec.More() {
		keyTok, err := dec.Token()
		if err != nil {
			return DecodeMeta{}, err
		}
		key, _ := keyTok.(string)
		switch key {
		case "preset":
			_ = dec.Decode(&m.Preset)
		case "blockNum":
			_ = dec.Decode(&m.BlockNum)
		case "fileLen":
			_ = dec.Decode(&m.FileLen)
		case "suppseq":
			_ = dec.Decode(&m.Suppseq)
		case "inputPath":
			_ = dec.Decode(&m.InputPath)
		case "pkgRecovered":
			_ = dec.Decode(&m.PkgRecovered)
		case "rowDecodeDone":
			if err := skipJSONValue(dec); err != nil {
				return DecodeMeta{}, err
			}
		default:
			if err := skipJSONValue(dec); err != nil {
				return DecodeMeta{}, err
			}
		}
	}
	if m.PkgRecovered == nil {
		m.PkgRecovered = []bool{}
	}
	return m, nil
}

func skipJSONValue(dec *json.Decoder) error {
	t, err := dec.Token()
	if err != nil {
		return err
	}
	delim, ok := t.(json.Delim)
	if !ok {
		return nil
	}
	if delim == '[' || delim == '{' {
		for dec.More() {
			if delim == '{' {
				if _, err := dec.Token(); err != nil {
					return err
				}
			}
			if err := skipJSONValue(dec); err != nil {
				return err
			}
		}
		_, err = dec.Token()
		return err
	}
	return nil
}

// SaveDecodeMeta writes decode metadata as JSON (indented). PkgRecovered is padded/truncated to package count.
// If m.Suppseq is zero, an existing file at path with suppseq set is preserved so incremental updates do not clear it.
func SaveDecodeMeta(path string, m DecodeMeta) error {
	flags := m.PkgRecovered
	pkgCount := len(flags)
	if pkgCount == 0 && m.BlockNum > 0 {
		if p, err := ParamsFromDecodeMeta(m); err == nil {
			pkgCount = PkgCountFromBlockNumByParams(m.BlockNum, &p)
		}
	}
	if len(flags) < pkgCount {
		padded := make([]bool, pkgCount)
		copy(padded, flags)
		flags = padded
	} else if len(flags) > pkgCount {
		flags = flags[:pkgCount]
	}
	suppseq := m.Suppseq
	if suppseq <= 0 {
		if existing, err := LoadDecodeMeta(path); err == nil && existing.Suppseq > 0 {
			suppseq = existing.Suppseq
		}
	}
	out := DecodeMeta{
		Preset:       m.Preset,
		BlockNum:     m.BlockNum,
		FileLen:      m.FileLen,
		Suppseq:      suppseq,
		InputPath:    m.InputPath,
		PkgRecovered: flags,
	}
	data, err := json.MarshalIndent(out, "", "  ")
	if err != nil {
		return fmt.Errorf("encode decode meta: %w", err)
	}
	data = append(data, '\n')
	return os.WriteFile(path, data, 0644)
}

func SaveBlocks(blocks []Block, path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	file, err := os.Create(path)
	if err != nil {
		return err
	}
	defer file.Close()
	return gob.NewEncoder(file).Encode(blocks)
}

func LoadBlocks(filepath string) ([]Block, error) {
	file, err := os.Open(filepath)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	var blocks []Block
	err = gob.NewDecoder(file).Decode(&blocks)
	return blocks, err
}
