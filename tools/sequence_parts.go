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
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

type SequencePart struct {
	File     string `json:"file"`
	Count    int    `json:"count"`
	StartRow int    `json:"startRow"`
}

type SequencePartsManifest struct {
	Version   int            `json:"version"`
	TotalRows int            `json:"totalRows"`
	Parts     []SequencePart `json:"parts"`
}

func OriginPartsManifestFile(dataDir string) string {
	return filepath.Join(dataDir, "OriginParts.json")
}

func AddErrorPartsManifestFile(dataDir string) string {
	return filepath.Join(dataDir, "AddErrorParts.json")
}

func SaveSequencePartsManifest(path string, m SequencePartsManifest) error {
	if m.Version == 0 {
		m.Version = 1
	}
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal sequence parts manifest: %w", err)
	}
	data = append(data, '\n')
	return os.WriteFile(path, data, 0644)
}

func LoadSequencePartsManifest(path string) (SequencePartsManifest, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return SequencePartsManifest{}, err
	}
	var m SequencePartsManifest
	if err := json.Unmarshal(data, &m); err != nil {
		return SequencePartsManifest{}, fmt.Errorf("unmarshal sequence parts manifest: %w", err)
	}
	return m, nil
}
