# Caliburn

Caliburn codec for practical DNA storage at gigabyte-scale.

Contact: Ruibang Luo, Jingcheng Zhang  
Email: {rbluo,zhangjc}@cs.hku.hk

## Introduction

Caliburn is a DNA storage codec for practical gigabyte-scale archives. As file size grows, lossless recovery is limited by address assignment: each molecule must be placed at the correct address, and a wrong address both erases the right slot and can corrupt another segment. Caliburn removes this bottleneck by accepting an address only when repeated hash signatures all match, then using a Reed–Solomon outer code to recover lost or heavily damaged sequences. On an Intel Core Ultra 7 270K Plus CPU with 64 GB of memory, at a 10% base error rate, 1× coverage, and 1% sequence loss, it reconstructs a 4 GB archive without loss within 6 hours.

## Contents

- [Introduction](#introduction)
- [File tree](#file-tree)
- [Installation](#installation)
- [Quick start](#quick-start)
- [Presets and flags](#presets-and-flags)
- [Output layout](#output-layout)
- [License](#license)

## File tree

```
Caliburn
├── examples
│   └── main.go          # Command-line entry point
├── files
│   ├── The Ugly Duckling.txt
│   └── generate_random_file.py
├── tools
│   ├── encode.go        # Strand encoding
│   ├── decode.go        # Default-mode decoding
│   ├── functions.go     # Encode, noise, decode, analysis, reconstruction
│   ├── paramslist.go    # Named parameter presets
│   ├── simulation.go    # Error simulation
│   ├── rs14/            # Reed-Solomon over GF(2^14)
│   ├── rs8/             # Reed-Solomon over GF(2^8)
│   └── word*_dedup*/    # Strand decoders selected by payload width
├── .gitignore
├── LICENSE              # BSD 3-Clause License
├── NOTICE               # Third-party attribution
├── README.md
├── go.mod
└── go.sum
```

## Installation

Install Go 1.23 or later from https://go.dev/dl/, then clone this repository:

```bash
git clone https://github.com/HKU-BAL/Caliburn.git
cd Caliburn/examples
go build -o caliburn .
```

Run every command below from `examples`. The program reads `../files` and writes `../output` relative to that directory.

## Quick start

List the presets, encode the sample text, add 1% substitution, insertion, and deletion, then decode and rebuild the file:

```bash
./caliburn -preset list
./caliburn -action Encode -preset L110D29 -threads 4 -filepath "../files/The Ugly Duckling.txt"
./caliburn -action AddNoise -threads 4 -sub 0.01 -ins 0.01 -del 0.01 -loss 0
./caliburn -action Decode -threads 4
./caliburn -action Analysis
./caliburn -action Reconstruction
```

`Encode` requires `-preset`. Later actions read `../output/DecodeMeta` and do not take a preset on the command line.

`go run .` from `examples` is equivalent to the built `./caliburn` binary.

## Presets and flags

| Preset | Length | Raw density | Mode | Decode rounds |
| --- | ---: | ---: | --- | --- |
| `L200D50` | 200 | 0.56 | Normal | 4, proof-of-work |
| `L110D29` | 110 | 0.38 | Normal | 1 |
| `L100D17` | 100 | 0.28 | Normal | 1 |
| `L100D50SmallArchiveForUglyDuckling` | 100 | 0.56 | Small Archive | 4, proof-of-work |
| `L100D50SmallArchiveForUglyDuckling26ptErrorLowIndel` | 100 | 0.56 | Small Archive | 8, proof-of-work |

Normal presets store an address in the payload. Small Archive presets do not. Every shipped preset uses RS-14. `-preset list` prints the live table, including parity-strand count.

| Flag | Meaning |
| --- | --- |
| `-action` | `Encode`, `AddNoise`, `Decode`, `Analysis`, `Reconstruction`, or `AddrEval` |
| `-preset` | Preset name. `list` prints the table. Required for `Encode` |
| `-filepath` | Input file for `Encode` |
| `-threads` | Worker count |
| `-sub`, `-ins`, `-del` | Substitution, insertion, and deletion rates for `AddNoise` |
| `-loss` | Fraction of strands dropped by `AddNoise` |
| `-noise_mode` | `per-seq-random` (default) or `random` |
| `-save_each_round` | `Decode` only: write blocks and metadata after every round |

`AddrEval` is only valid for Normal presets (`AddrHighBits > 0`).

## Output layout

A finished run leaves these paths under `output/`:

```
output/
├── Origin/part-*          # Encoded FASTA strands
├── Add_Error/part-*       # Strands after simulated noise
├── Blocks/part-*          # Decoded blocks
├── State/*.state          # Per-row decode progress
├── DecodeMeta             # Preset, file length, and package metadata
└── ReconstructedFile      # Bytes written by Reconstruction
```

`Analysis` compares decoded blocks with the original input when `DecodeMeta` still records that path. Compare `ReconstructedFile` with the file passed to `-filepath`.

## License

Copyright (c) 2026, The University of Hong Kong, Department of Computer Science.

Caliburn is released under the BSD 3-Clause License. See [LICENSE](LICENSE).
