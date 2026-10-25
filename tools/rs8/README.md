# RS-8 Module

`tools/rs8` is the standalone RS-8 (GF(2^8)) feature module for Caliburn.
It now contains the actual RS implementation migrated from `tools/reedsolo.go`
and the RS public entrypoints formerly in `tools/rscode.go`.

It exposes:

- `RSEncodeSmallArchive(data []byte, nsym int, opts EncodeOptions)`
- `RSDecode(data []byte, nsym int, opts DecodeOptions)`
- `AddParityFlat(content []byte, bytesPerStrand, suppseq int)`
- `RecoverPackageColumns(strands [][]byte, erasures []int, suppseq int)`
- `FlattenStrands(strands [][]byte)`

This module is intentionally packaged under `tools` so callers can import:

`Caliburn/tools/rs8`

and use RS functionality without depending on unrelated toolchain components.

`reedsolo.go` is a port of the Python reedsolo library v1.7.0 by Tomer Filiba and Stephen Larroque (Unlicense or MIT-0). The rest of this module is covered by the repository BSD 3-Clause License. Copyright 2026 The University of Hong Kong, Department of Computer Science.

