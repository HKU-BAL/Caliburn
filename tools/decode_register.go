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

import "fmt"

// Decoder packages register themselves here from their init(), keyed by the DecodeVariant name in
// Params.DecodeFunction ("word1dedup2", "word2dedup2", ...). Nothing in tools imports them, so a
// binary links only the variants it imports:
//
//	import _ "Caliburn/tools/word1_dedup2"
//	import _ "Caliburn/tools/word1_dedup2_smallarchive"
//
// A variant name maps to at most one default-mode decoder and one Small Archive decoder.

// DecodeSmallArchiveFunc decodes one consensus row against the Small Archive strand set.
type DecodeSmallArchiveFunc func(consensus []rune, Maxhypo int, EDmax int, maxPenaltyBuckets int, set *IDtobeDecodeSmallArchive, params *Params, initIDs []int) DecodeResult

// DecodeFunc decodes one consensus row against the default-mode strand set.
// rootHypos is the variant's own root-hypothesis slice, built by GenRootHyposFunc.
type DecodeFunc func(consensus []rune, Maxhypo int, EDmax int, maxPenaltyBuckets int, set *IDtobeDecode, params *Params, rootHypos any) DecodeResult

// GenRootHyposFunc builds the per-row root hypothesis template for one local-address range.
type GenRootHyposFunc func(localIDs []int, params *Params) any

type registeredDecoder struct {
	decode  DecodeFunc
	genRoot GenRootHyposFunc
}

var smallArchiveDecoders = map[string]DecodeSmallArchiveFunc{}
var registeredDecoders = map[string]registeredDecoder{}

// RegisterSmallArchiveDecoder is called from a wordA_dedupB_smallarchive package's init().
func RegisterSmallArchiveDecoder(variant string, fn DecodeSmallArchiveFunc) {
	if _, ok := LookupDecodeVariant(variant); !ok {
		panic(fmt.Sprintf("RegisterSmallArchiveDecoder: unknown decode variant %q", variant))
	}
	smallArchiveDecoders[variant] = fn
}

// RegisterDecoder is called from a wordA_dedupB package's init().
func RegisterDecoder(variant string, decode DecodeFunc, genRoot GenRootHyposFunc) {
	if _, ok := LookupDecodeVariant(variant); !ok {
		panic(fmt.Sprintf("RegisterDecoder: unknown decode variant %q", variant))
	}
	registeredDecoders[variant] = registeredDecoder{decode: decode, genRoot: genRoot}
}

// DecoderLinked reports whether this binary links a decoder for the given variant name.
func DecoderLinked(variant string, smallArchive bool) bool {
	if smallArchive {
		_, ok := smallArchiveDecoders[variant]
		return ok
	}
	_, ok := registeredDecoders[variant]
	return ok
}

func linkErr(kind string, params *Params) string {
	return fmt.Sprintf("decode: no %s decoder linked for %q; add: import _ %q",
		kind, params.DecodeFunction, decoderImportPath(params.DecodeFunction, kind == "small archive"))
}

// decoderImportPath maps "word2dedup2" to the package path implementing it.
// The default mode uses wordN_dedupM; Small Archive appends _smallarchive.
func decoderImportPath(variant string, smallArchive bool) string {
	v, ok := LookupDecodeVariant(variant)
	if !ok {
		return "Caliburn/tools/<unknown variant " + variant + ">"
	}
	path := fmt.Sprintf("Caliburn/tools/word%d_dedup%d", v.PayloadWords, v.DedupWords)
	if smallArchive {
		path += "_smallarchive"
	}
	return path
}

func GenRootHypos(localIDs []int, params *Params) any {
	d, ok := registeredDecoders[params.DecodeFunction]
	if !ok {
		panic(linkErr("default", params))
	}
	return d.genRoot(localIDs, params)
}
