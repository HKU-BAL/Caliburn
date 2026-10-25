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
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const (
	OriginDirName   = "Origin"
	AddErrorDirName = "Add_Error"
	BlocksDirName   = "Blocks"
	StateDirName    = "State"
)

func OriginDir(dataDir string) string   { return filepath.Join(dataDir, OriginDirName) }
func AddErrorDir(dataDir string) string { return filepath.Join(dataDir, AddErrorDirName) }
func BlocksDir(dataDir string) string   { return filepath.Join(dataDir, BlocksDirName) }
func StateDir(dataDir string) string    { return filepath.Join(dataDir, StateDirName) }

func EnsureOutputLayout(dataDir string) error {
	for _, dir := range []string{OriginDir(dataDir), AddErrorDir(dataDir), BlocksDir(dataDir), StateDir(dataDir)} {
		if err := os.MkdirAll(dir, 0755); err != nil {
			return err
		}
	}
	return nil
}

func OriginPartRel(idx int) string {
	return filepath.ToSlash(filepath.Join(OriginDirName, fmt.Sprintf("part-%05d", idx)))
}

func AddErrorPartRel(idx int) string {
	return filepath.ToSlash(filepath.Join(AddErrorDirName, fmt.Sprintf("part-%05d", idx)))
}

func BlocksPartRel(idx int) string {
	return filepath.ToSlash(filepath.Join(BlocksDirName, fmt.Sprintf("part-%05d", idx)))
}

func OriginPartPath(dataDir string, idx int) string {
	return filepath.Join(dataDir, OriginPartRel(idx))
}

func AddErrorPartPath(dataDir string, idx int) string {
	return filepath.Join(dataDir, AddErrorPartRel(idx))
}

func BlocksPartPath(dataDir string, idx int) string {
	return filepath.Join(dataDir, BlocksPartRel(idx))
}

func LocalOriginFile(dataDir string) string {
	return filepath.Join(OriginDir(dataDir), "seqs")
}

func LocalAddErrorFile(dataDir string) string {
	return filepath.Join(AddErrorDir(dataDir), "seqs")
}

func LocalRowStateFile(dataDir string) string {
	return filepath.Join(StateDir(dataDir), "rows.state")
}

func LocalBlocksFile(dataDir string) string {
	return filepath.Join(BlocksDir(dataDir), "blocks")
}

func PartRowStateFile(dataDir, partRel string) string {
	return filepath.Join(StateDir(dataDir), filepath.Base(partRel)+".state")
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// ResolveDataFile joins dataDir with a manifest-relative path, then falls back to
// a legacy flat name in dataDir (Origin.part-00000 / blocks.part-00000).
func ResolveDataFile(dataDir, rel string) string {
	if rel == "" {
		return dataDir
	}
	slash := filepath.ToSlash(rel)
	base := filepath.Base(rel)
	dir := filepath.Base(filepath.Dir(rel))
	candidates := []string{
		filepath.Join(dataDir, rel),
		filepath.Join(dataDir, strings.ReplaceAll(slash, "/", ".")),
		filepath.Join(dataDir, base),
	}
	if dir == BlocksDirName && strings.HasPrefix(base, "part-") {
		candidates = append(candidates, filepath.Join(dataDir, "blocks."+base))
	}
	if dir == OriginDirName && strings.HasPrefix(base, "part-") {
		candidates = append(candidates, filepath.Join(dataDir, "Origin."+base))
	}
	if dir == AddErrorDirName && strings.HasPrefix(base, "part-") {
		candidates = append(candidates, filepath.Join(dataDir, "Add_Error."+base))
	}
	for _, p := range candidates {
		if fileExists(p) {
			return p
		}
	}
	return filepath.Join(dataDir, rel)
}

func ResolvePartStateFile(dataDir, partRel string) string {
	base := filepath.Base(partRel)
	slash := filepath.ToSlash(partRel)
	candidates := []string{
		PartRowStateFile(dataDir, partRel),
		filepath.Join(StateDir(dataDir), base+".state"),
		filepath.Join(dataDir, strings.ReplaceAll(slash, "/", ".")+".state"),
		filepath.Join(dataDir, base+".state"),
	}
	for _, p := range candidates {
		if fileExists(p) {
			return p
		}
	}
	return PartRowStateFile(dataDir, partRel)
}

func ResolveLocalBlocksFile(dataDir string) string {
	p := LocalBlocksFile(dataDir)
	if fileExists(p) {
		return p
	}
	legacy := filepath.Join(dataDir, "blocks")
	if fileExists(legacy) {
		return legacy
	}
	return p
}
