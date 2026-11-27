# Caliburn

Caliburn codec for practical DNA storage at gigabyte-scale.

Contact: Ruibang Luo, Jingcheng Zhang  
Email: {rbluo,zhangjc}@cs.hku.hk

## Introduction

Caliburn is a DNA storage codec for practical gigabyte-scale archives. As file size grows, lossless recovery is limited by address assignment: each molecule must be placed at the correct address, and a wrong address both erases the right slot and can corrupt another segment. Caliburn removes this bottleneck by accepting an address only when repeated hash signatures all match, then using a Reed–Solomon outer code to recover lost or heavily damaged sequences.

We ran our tests on an Intel Core Ultra 7 270K Plus with 24 cores, 24 hardware threads, and 64 GB of memory. On this system, Caliburn reconstructs a 4 GB archive without loss within 6 hours at a 10% base error rate, 1× coverage, and 1% sequence loss.

## Contents

- [Introduction](#introduction)
- [File tree](#file-tree)
- [Installation](#installation)
- [Quick start](#quick-start)
- [256 KB recovery test](#256-kb-recovery-test)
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

Install Go 1.23.3 or later from https://go.dev/dl/, then clone and build the repository.

```bash
git clone https://github.com/HKU-BAL/Caliburn.git
cd Caliburn/examples
go build -o caliburn .
```

Run the commands below from `examples`. The program writes to `../output` relative to that directory. Use a fresh output directory for each independent run. If `../output` already exists, move it aside before starting a new run.

## Quick start

List the presets, encode the sample text, add 1% substitution, insertion, and deletion, then decode and verify the rebuilt file.

```bash
./caliburn -preset list
./caliburn -action Encode -preset L110D29 -threads 4 -filepath "../files/The Ugly Duckling.txt"
./caliburn -action AddNoise -threads 4 -sub 0.01 -ins 0.01 -del 0.01 -loss 0
./caliburn -action Decode -threads 4
./caliburn -action Analysis
./caliburn -action Reconstruction
cmp "../files/The Ugly Duckling.txt" ../output/ReconstructedFile
```

`Encode` requires `-preset`. Later actions read `../output/DecodeMeta` and do not take a preset on the command line.

`go run .` from `examples` is equivalent to the built `./caliburn` binary.

## 256 KB recovery test

Use Python 3 to generate a 256 KB random file (256,000 bytes). This run uses the default `L110D29` decoder with 8% substitution, 0.1% insertion, 0.1% deletion, and 2% strand loss.

```bash
python3 ../files/generate_random_file.py ../files/random-256KB.bin 256KB
./caliburn -action Encode -preset L110D29 -threads 24 -filepath ../files/random-256KB.bin
./caliburn -action AddNoise -threads 24 -sub 0.08 -ins 0.001 -del 0.001 -loss 0.02
./caliburn -action Decode -threads 24
./caliburn -action Analysis
./caliburn -action Reconstruction
cmp ../files/random-256KB.bin ../output/ReconstructedFile
```

In one run with 24 workers, the default decoder recovered the file in a single round at `Hmax=100` in 2.16 seconds. The reconstructed file matched the input byte for byte.

For the 15% substitution test, set `PoW` and `KeepSuspicious` to `true` in the `L110D29` entry of [tools/paramslist.go](tools/paramslist.go), rebuild, and run the example with `-sub 0.15`. In one run with 24 workers, decoding finished after round 2 in 5.34 seconds. Reed–Solomon recovery filled the remaining 6,801 blocks across four packages, and the reconstructed file matched the input byte for byte.

## Presets and flags

| Preset | Length (nt) | Raw density (bits/nt) | Mode | PoW | KeepSuspicious | Max decode rounds | RS strands per package |
| --- | ---: | ---: | --- | --- | --- | ---: | ---: |
| `L200D50` | 200 | 0.56 | Normal | On | On | 5 | 1,755 |
| `L110D29` | 110 | 0.38 | Normal | Off | Off | 1 | 4,000 |
| `L100D50SmallArchiveFor16KBLowIndel` | 100 | 0.56 | Small Archive | On | On | 8 | 274 |
| `1KB` | 110 | 0.38 | Normal | Off | Off | 1 | 62 |
| `4KB` | 110 | 0.38 | Normal | Off | Off | 1 | 246 |
| `16KB` | 110 | 0.38 | Normal | Off | Off | 1 | 985 |
| `64KB` | 110 | 0.38 | Normal | Off | Off | 1 | 3,938 |

`Hmax` is the per-round threshold for retaining candidate hypotheses during decoder pruning. Proof-of-work (PoW) enables the full preset schedule, with increasing `Hmax` in later rounds. A preset with PoW off runs only the first round. `KeepSuspicious` retains results with multiple candidate addresses for resolution at the end of the round. Decoding stops early when all blocks are filled.

Later PoW rounds use more memory per decoding worker as `Hmax` increases. If memory is limited, lower `-threads` before attempting those rounds. The worker limit applies to all rounds in a single invocation. In Normal mode, use `-save_each_round` to save progress after each round. To continue with fewer workers, run `./caliburn -action Decode -threads 8 -save_each_round` from the same `examples` directory to reuse the saved progress in `../output`.

Normal mode stores a global address in the payload. Small Archive mode uses local strand IDs. Every built-in preset uses RS-14.

The `1KB`, `4KB`, `16KB`, and `64KB` presets are test-only variants that use the same encoding scheme as `L110D29`. The Small Archive preset is for stress testing.

| Flag | Meaning |
| --- | --- |
| `-action` | `Encode`, `AddNoise`, `Decode`, `Analysis`, or `Reconstruction` |
| `-preset` | Preset name. `list` prints the table. Required for `Encode` |
| `-filepath` | Input file for `Encode` |
| `-threads` | Worker limit for `Encode`, `AddNoise`, and `Decode`. Every decode round uses the same limit. Default `1` |
| `-sub`, `-ins`, `-del` | Substitution, insertion, and deletion rates for `AddNoise`, each defaulting to `0.01` (1%) |
| `-loss` | Fraction of strands dropped by `AddNoise`, default `0` |
| `-noise_mode` | `per-seq-random` (default) or `random` |
| `-save_each_round` | Write blocks and metadata after every round in Normal-mode decoding |

## Output layout

A finished Normal-mode run leaves these paths under `output/`.

```
output/
├── Origin/part-*          # Encoded FASTA strands
├── Add_Error/part-*       # Strands after simulated noise
├── Blocks/part-*          # Decoded blocks
├── State/*.state          # Per-row decode progress
├── DecodeMeta             # Preset, file length, and package metadata
└── ReconstructedFile      # Bytes written by Reconstruction
```

`Analysis` compares decoded blocks with the original input when the path in `DecodeMeta` is available.

## License

Copyright (c) 2026, The University of Hong Kong, Department of Computer Science.

Caliburn is released under the BSD 3-Clause License. See [LICENSE](LICENSE).
