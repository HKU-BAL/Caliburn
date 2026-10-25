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
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
)

const SuspiciousDirName = "Suspicious"

// DecodeCandidate is one complete decode path for one input row.
type DecodeCandidate struct {
	Address      int   `json:"address"`
	Payload      []int `json:"payload"`
	Hash         []int `json:"hash,omitempty"`
	EditDistance int   `json:"editDistance"`
}

func CandidateFromBlock(b Block, editDistance int) DecodeCandidate {
	return DecodeCandidate{
		Address:      b.BlockID,
		Payload:      append([]int(nil), b.Payload...),
		Hash:         append([]int(nil), b.Hash...),
		EditDistance: editDistance,
	}
}

func (c DecodeCandidate) Block() Block {
	return Block{
		BlockID: c.Address,
		Payload: append([]int(nil), c.Payload...),
		Hash:    append([]int(nil), c.Hash...),
	}
}

// DecodeResult represents either one selected result or an unresolved multi-address result.
type DecodeResult struct {
	Address    int
	Success    bool
	Suspicious []DecodeCandidate
}

func candidateKey(c DecodeCandidate) string {
	var b strings.Builder
	b.WriteString(strconv.Itoa(c.Address))
	b.WriteByte('|')
	for _, v := range c.Payload {
		b.WriteString(strconv.Itoa(v))
		b.WriteByte(',')
	}
	b.WriteByte('|')
	for _, v := range c.Hash {
		b.WriteString(strconv.Itoa(v))
		b.WriteByte(',')
	}
	return b.String()
}

func normalizeCandidates(in []DecodeCandidate) []DecodeCandidate {
	byResult := make(map[string]DecodeCandidate, len(in))
	for _, candidate := range in {
		key := candidateKey(candidate)
		old, exists := byResult[key]
		if !exists || candidate.EditDistance < old.EditDistance {
			candidate.Payload = append([]int(nil), candidate.Payload...)
			candidate.Hash = append([]int(nil), candidate.Hash...)
			byResult[key] = candidate
		}
	}
	out := make([]DecodeCandidate, 0, len(byResult))
	for _, candidate := range byResult {
		out = append(out, candidate)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Address != out[j].Address {
			return out[i].Address < out[j].Address
		}
		if out[i].EditDistance != out[j].EditDistance {
			return out[i].EditDistance < out[j].EditDistance
		}
		return candidateKey(out[i]) < candidateKey(out[j])
	})
	return out
}

func candidateAddressCount(candidates []DecodeCandidate) int {
	seen := make(map[int]struct{}, len(candidates))
	for _, candidate := range candidates {
		seen[candidate.Address] = struct{}{}
	}
	return len(seen)
}

func bestCandidate(candidates []DecodeCandidate) (DecodeCandidate, bool) {
	if len(candidates) == 0 {
		return DecodeCandidate{}, false
	}
	best := candidates[0]
	for _, candidate := range candidates[1:] {
		if candidate.EditDistance < best.EditDistance ||
			(candidate.EditDistance == best.EditDistance && candidate.Address < best.Address) {
			best = candidate
		}
	}
	return best, true
}

// SelectDecodeResult preserves the historical single-best behavior unless KeepSuspicious is on
// and the complete paths contain more than one distinct address.
func SelectDecodeResult(candidates []DecodeCandidate, keepSuspicious bool) (DecodeCandidate, []DecodeCandidate, bool) {
	candidates = normalizeCandidates(candidates)
	best, ok := bestCandidate(candidates)
	if !ok {
		return DecodeCandidate{}, nil, false
	}
	if keepSuspicious && candidateAddressCount(candidates) > 1 {
		return DecodeCandidate{}, candidates, true
	}
	return best, nil, true
}

type SuspiciousRecord struct {
	Row        int               `json:"row"`
	Candidates []DecodeCandidate `json:"candidates"`
}

type suspiciousEvent struct {
	Action     string            `json:"action"`
	Row        int               `json:"row"`
	Candidates []DecodeCandidate `json:"candidates,omitempty"`
}

// SuspiciousSet is memory-only when dataDir is empty. Normal mode supplies dataDir and a parts
// manifest, producing one append-only JSONL event file per sequence part.
type SuspiciousSet struct {
	mu      sync.Mutex
	records map[int]SuspiciousRecord
	dataDir string
	parts   []SequencePart
	err     error
}

func NewSuspiciousSet() *SuspiciousSet {
	return &SuspiciousSet{records: make(map[int]SuspiciousRecord)}
}

func LoadPartSuspiciousSet(dataDir string, manifest SequencePartsManifest) (*SuspiciousSet, error) {
	set := &SuspiciousSet{
		records: make(map[int]SuspiciousRecord),
		dataDir: dataDir,
		parts:   append([]SequencePart(nil), manifest.Parts...),
	}
	for partIdx := range set.parts {
		path := set.partPath(partIdx)
		file, err := os.Open(path)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return nil, err
		}
		scanner := bufio.NewScanner(file)
		scanner.Buffer(make([]byte, 64*1024), 16*1024*1024)
		for scanner.Scan() {
			var event suspiciousEvent
			if err := json.Unmarshal(scanner.Bytes(), &event); err != nil {
				_ = file.Close()
				return nil, fmt.Errorf("decode suspicious event %q: %w", path, err)
			}
			switch event.Action {
			case "upsert":
				set.records[event.Row] = SuspiciousRecord{
					Row:        event.Row,
					Candidates: normalizeCandidates(event.Candidates),
				}
			case "delete":
				delete(set.records, event.Row)
			}
		}
		err = scanner.Err()
		_ = file.Close()
		if err != nil {
			return nil, err
		}
	}
	return set, nil
}

func (s *SuspiciousSet) partIndex(row int) int {
	for i, part := range s.parts {
		if row >= part.StartRow && row < part.StartRow+part.Count {
			return i
		}
	}
	return 0
}

func (s *SuspiciousSet) partPath(partIdx int) string {
	return filepath.Join(s.dataDir, SuspiciousDirName, fmt.Sprintf("part-%05d.jsonl", partIdx))
}

func (s *SuspiciousSet) appendEventLocked(event suspiciousEvent) error {
	if s.dataDir == "" {
		return nil
	}
	partIdx := s.partIndex(event.Row)
	path := s.partPath(partIdx)
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0644)
	if err != nil {
		return err
	}
	data, err := json.Marshal(event)
	if err == nil {
		_, err = file.Write(append(data, '\n'))
	}
	closeErr := file.Close()
	if err != nil {
		return err
	}
	return closeErr
}

func (s *SuspiciousSet) Record(row int, candidates []DecodeCandidate) {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if old, exists := s.records[row]; exists {
		candidates = append(old.Candidates, candidates...)
	}
	candidates = normalizeCandidates(candidates)
	s.records[row] = SuspiciousRecord{Row: row, Candidates: candidates}
	if err := s.appendEventLocked(suspiciousEvent{Action: "upsert", Row: row, Candidates: candidates}); err != nil && s.err == nil {
		s.err = err
	}
}

func (s *SuspiciousSet) Err() error {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.err
}

func (s *SuspiciousSet) Contains(row int) bool {
	if s == nil {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	_, ok := s.records[row]
	return ok
}

func (s *SuspiciousSet) Rows() map[int]struct{} {
	out := make(map[int]struct{})
	if s == nil {
		return out
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for row := range s.records {
		out[row] = struct{}{}
	}
	return out
}

func (s *SuspiciousSet) MarkRowsDone(setRowDone func(int, bool)) {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for row := range s.records {
		setRowDone(row, true)
	}
}

type SuspiciousResolveStats struct {
	Filled    int
	Forced    int
	Reset     int
	Remaining int
}

// Resolve removes candidates whose address is already occupied. Ordinary passes fill only records
// with exactly one remaining address. When forceLast is true, the last pass also assigns
// multi-address records in row order (first come, first served).
func (s *SuspiciousSet) Resolve(
	passes int,
	forceLast bool,
	addressFilled func(int) bool,
	fill func(DecodeCandidate),
	setRowDone func(int, bool),
) SuspiciousResolveStats {
	var stats SuspiciousResolveStats
	if s == nil || passes <= 0 {
		return stats
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	for pass := 0; pass < passes; pass++ {
		forceThisPass := forceLast && pass == passes-1
		rows := make([]int, 0, len(s.records))
		for row := range s.records {
			rows = append(rows, row)
		}
		sort.Ints(rows)
		for _, row := range rows {
			record, exists := s.records[row]
			if !exists {
				continue
			}
			available := record.Candidates[:0]
			for _, candidate := range record.Candidates {
				if !addressFilled(candidate.Address) {
					available = append(available, candidate)
				}
			}
			available = normalizeCandidates(available)
			switch candidateAddressCount(available) {
			case 0:
				delete(s.records, row)
				setRowDone(row, false)
				stats.Reset++
				if err := s.appendEventLocked(suspiciousEvent{Action: "delete", Row: row}); err != nil && s.err == nil {
					s.err = err
				}
			case 1:
				selected, _ := bestCandidate(available)
				fill(selected)
				delete(s.records, row)
				setRowDone(row, true)
				stats.Filled++
				if err := s.appendEventLocked(suspiciousEvent{Action: "delete", Row: row}); err != nil && s.err == nil {
					s.err = err
				}
			default:
				if forceThisPass {
					selected := s.selectForcedCandidateLocked(row, available, addressFilled)
					fill(selected)
					delete(s.records, row)
					setRowDone(row, true)
					stats.Filled++
					stats.Forced++
					if err := s.appendEventLocked(suspiciousEvent{Action: "delete", Row: row}); err != nil && s.err == nil {
						s.err = err
					}
					continue
				}
				if len(available) != len(record.Candidates) {
					record.Candidates = available
					s.records[row] = record
					if err := s.appendEventLocked(suspiciousEvent{
						Action: "upsert", Row: row, Candidates: available,
					}); err != nil && s.err == nil {
						s.err = err
					}
				}
			}
		}
	}
	stats.Remaining = len(s.records)
	return stats
}

func (s *SuspiciousSet) selectForcedCandidateLocked(
	row int,
	candidates []DecodeCandidate,
	addressFilled func(int) bool,
) DecodeCandidate {
	frequency := make(map[int]int)
	for otherRow, record := range s.records {
		if otherRow == row {
			continue
		}
		seen := make(map[int]struct{})
		for _, candidate := range record.Candidates {
			if addressFilled(candidate.Address) {
				continue
			}
			seen[candidate.Address] = struct{}{}
		}
		for address := range seen {
			frequency[address]++
		}
	}

	selected := candidates[0]
	for _, candidate := range candidates[1:] {
		if candidate.EditDistance < selected.EditDistance ||
			(candidate.EditDistance == selected.EditDistance &&
				(frequency[candidate.Address] < frequency[selected.Address] ||
					(frequency[candidate.Address] == frequency[selected.Address] &&
						candidate.Address < selected.Address))) {
			selected = candidate
		}
	}
	return selected
}
