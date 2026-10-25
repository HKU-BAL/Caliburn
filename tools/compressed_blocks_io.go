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
	"encoding/gob"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

type CompressedBlockPart struct {
	File  string `json:"file"`
	Count int    `json:"count"`
}

type CompressedBlockPartsManifest struct {
	Version     int                   `json:"version"`
	Format      string                `json:"format,omitempty"`
	TotalBlocks int                   `json:"totalBlocks"`
	Stride      int                   `json:"stride,omitempty"`
	PartCap     int                   `json:"partCap,omitempty"`
	Parts       []CompressedBlockPart `json:"parts"`
}

func CompressedBlocksPartsManifestFile(dataDir string) string {
	return filepath.Join(dataDir, "BlocksParts.json")
}

func SaveCompressedBlocks(blocks []CompressedBlock, path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	file, err := os.Create(path)
	if err != nil {
		return err
	}
	defer file.Close()
	enc := gob.NewEncoder(file)
	if err := enc.Encode(len(blocks)); err != nil {
		return err
	}
	for _, b := range blocks {
		if err := enc.Encode(b); err != nil {
			return err
		}
	}
	return nil
}

func LoadCompressedBlocks(path string) ([]CompressedBlock, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	dec := gob.NewDecoder(file)
	var count int
	if err := dec.Decode(&count); err != nil {
		return nil, err
	}
	if count < 0 {
		count = 0
	}
	blocks := make([]CompressedBlock, 0, count)
	for i := 0; i < count; i++ {
		var b CompressedBlock
		if err := dec.Decode(&b); err != nil {
			return nil, err
		}
		blocks = append(blocks, b)
	}
	return blocks, nil
}

type CompressedBlockStreamReader struct {
	file      *os.File
	dec       *gob.Decoder
	remaining int
}

func OpenCompressedBlockStream(path string) (*CompressedBlockStreamReader, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	dec := gob.NewDecoder(f)
	var count int
	if err := dec.Decode(&count); err != nil {
		_ = f.Close()
		return nil, err
	}
	if count < 0 {
		count = 0
	}
	return &CompressedBlockStreamReader{
		file:      f,
		dec:       dec,
		remaining: count,
	}, nil
}

func (r *CompressedBlockStreamReader) Next() (CompressedBlock, bool, error) {
	if r == nil || r.remaining <= 0 {
		return CompressedBlock{}, false, nil
	}
	var b CompressedBlock
	if err := r.dec.Decode(&b); err != nil {
		return CompressedBlock{}, false, err
	}
	r.remaining--
	return b, true, nil
}

func (r *CompressedBlockStreamReader) Close() error {
	if r == nil || r.file == nil {
		return nil
	}
	return r.file.Close()
}

func SaveCompressedBlockPartsManifest(path string, m CompressedBlockPartsManifest) error {
	if m.Version == 0 {
		m.Version = 1
	}
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal compressed block parts manifest: %w", err)
	}
	data = append(data, '\n')
	return os.WriteFile(path, data, 0644)
}

func LoadCompressedBlockPartsManifest(path string) (CompressedBlockPartsManifest, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return CompressedBlockPartsManifest{}, err
	}
	var m CompressedBlockPartsManifest
	if err := json.Unmarshal(data, &m); err != nil {
		return CompressedBlockPartsManifest{}, fmt.Errorf("unmarshal compressed block parts manifest: %w", err)
	}
	return m, nil
}
