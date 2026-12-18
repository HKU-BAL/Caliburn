# Caliburn codec enables practical gigabyte-scale DNA data storage

Contact: Ruibang Luo, Jingcheng Zhang  
Email: {rbluo,zhangjc}@cs.hku.hk

School of Computing and Data Science, The University of Hong Kong

## Abstract

DNA has emerged as a promising archival storage medium for its high information density and durability. Realizing this potential requires scaling DNA storage to gigabyte-scale archives and beyond. However, maintaining reliable error correction and lossless archive reconstruction becomes increasingly challenging as archive size increases. Here we present Caliburn, a DNA storage codec designed for practical gigabyte-scale archives. We identify the decline in address recovery precision with growing archive size as a key bottleneck. To overcome this limitation, Caliburn introduces address-prioritized unequal error protection. At an overall error rate of 10%, this strategy reduces the address misassignment rate to 0.0002% for archives of 64 MB and above, which is more than 9,000-fold lower than the payload mistaken rate. Under these conditions, with 1× coverage and 1% sequence loss, simulations show that Caliburn achieves lossless reconstruction of a 4-GB archive within 6 hours on a personal computer. In our benchmark, Caliburn reliably recovered archives over 60-fold larger than those recovered by existing codecs. By maintaining stable error-correction performance from kilobyte to gigabyte scales, Caliburn shows that prioritizing address reliability over uniform error protection is key to scalable DNA storage.

## Contents

- [Abstract](#abstract)
- [File tree](#file-tree)
- [Installation](#installation)
- [Quick start](#quick-start)
- [Presets and options](#presets-and-options)
- [Output layout](#output-layout)
- [License](#license)

## File tree

```
Caliburn
├── examples
│   └── main.go          # Command-line entry point
├── files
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

### Sample build output

`go build` is silent on success by default. The `-v` flag lists the packages Go compiles. This excerpt shows the end of a build with an empty Go build cache.

```console
$ time -p go build -v -o caliburn .
...
Caliburn/tools
Caliburn/tools/word1_dedup2
Caliburn/tools/word1_dedup2_smallarchive
Caliburn/tools/word2_dedup2
Caliburn/tools/word2_dedup2_smallarchive
Caliburn/tools/word3_dedup3
Caliburn/tools/word3_dedup3_smallarchive
Caliburn/examples
real 2.59
user 9.44
sys 1.26
```

The build took **2.59 seconds** (`real`) on an Intel Core i5-12600KF with Go 1.23.10 on Linux (amd64).

## Quick start

Use the Python 3 script to generate a random input file. Enter the desired size in bytes or with a unit suffix such as `KB`, `MB`, or `GB`. You can also pass an existing file to `Encode` with `-filepath`.

```bash
read -r -p "Random file size: " file_size
python3 ../files/generate_random_file.py ../files/random.bin "$file_size"
./caliburn -preset list
./caliburn -action Encode -preset L110D29 -threads 4 -filepath ../files/random.bin
./caliburn -action AddNoise -threads 4
./caliburn -action Decode -threads 4
./caliburn -action Analysis
./caliburn -action Reconstruction
cmp ../files/random.bin ../output/ReconstructedFile
```

`cmp` exits silently when the reconstructed file matches the input.

`Encode` requires `-preset` and `-filepath`. Later actions load the preset from `../output/DecodeMeta`.

`go run .` from `examples` is equivalent to the built `./caliburn` binary.

### Sample output

For a `1MB` random file, the quick start above took about 44 seconds on an Intel Core i5-12600KF (`L110D29`, `-threads 4`). `cmp` confirmed that the reconstructed file matched the input byte for byte.

```text
generated: ../files/random.bin (1000000 bytes)
...
  Total strands:    254477
...
  Error rates:       sub=4.80% ins=0.10% del=0.10% (total=5.00%)
...
  [After-round RS] decoded blocks: 249382 -> 254477 (+5095)
  Round time:       34.467167684s
  All blocks filled, skipping remaining rounds.
...
============== Analysis ==============
  Total blocks:       254477
  Decoded blocks:     254477
  Missing block slots: 0
  Recall:             1.000000 (decoded / total)
  Mistaken blocks:    0
  Correct blocks:     254477
  Precision:          1.000000 (correct / decoded)
  Data recovery:      1.000000 (correct / total)
...
============= Reconstruction ==============
  Total blocks:     254477
  Loaded blocks:    254477
  Part workers:     16
  Raw output:       1000005 bytes
  Trimmed output:   1000000 bytes
  Output file:      ../output/ReconstructedFile
```

## Presets and options

Built-in presets provide default encoding and decoding parameters. To customize a preset, edit [tools/paramslist.go](tools/paramslist.go) and rebuild.

- `Hmax` controls how many candidate hypotheses the decoder tries to retain when pruning.
- `MaxIndel` limits the combined number of insertions and deletions in a candidate decoding path. The default presets assume that the error profile is known to have a low indel rate. To allow more indels, raise `MaxIndel` in the preset or set it to a negative value such as `-1` to disable indel-count pruning.
- `PoW` enables the full decode schedule, with larger `Hmax` values in later rounds. With PoW off, the decoder runs only the first round. Decoding stops early when all blocks are filled.
- `KeepSuspicious` retains results with multiple candidate addresses for resolution at the end of each round.

Later PoW rounds use more memory per decoding worker as `Hmax` increases. If memory is limited, lower `-threads` before attempting those rounds. The worker limit applies to all rounds in a single invocation. In Normal mode, use `-save_each_round` to save progress after each round. To continue with fewer workers, run `./caliburn -action Decode -threads 8 -save_each_round` from the same `examples` directory to reuse the saved progress in `../output`.

Normal mode stores a global address in the payload. Small Archive mode uses local strand IDs. Every built-in preset uses RS-14.

The `1KB`, `4KB`, `16KB`, and `64KB` presets are test-only variants that use the same encoding scheme as `L110D29`. The Small Archive preset is for stress testing.

### Command-line options

- `-action` selects a step. `Encode` converts a file to DNA strands, `AddNoise` simulates read errors and strand loss, `Decode` recovers blocks, `Analysis` reports recovery statistics, and `Reconstruction` writes the recovered file. The default action is `Encode`.
- `-preset` selects the built-in defaults for `Encode`. Run `./caliburn -preset list` to see the available presets and their current values.
- `-filepath` specifies the path to an existing input file for `Encode`.
- `-threads` sets the worker limit for `Encode`, `AddNoise`, and `Decode`. Every decode round uses the same limit. The default is `1`.
- `-sub` sets the substitution rate for `AddNoise`. The default is `0.048` (4.8%).
- `-ins` and `-del` set the insertion and deletion rates for `AddNoise`. Both default to `0.001` (0.1%).
- `-loss` sets the probability that `AddNoise` drops a strand. The default is `0`.
- `-noise_mode` selects the error profile.
  - `overall-random` (default) distributes errors randomly across the archive. Individual sequences can accumulate different numbers of errors.
  - `per-seq-random` targets the same number of errors for equal-length sequences and places them at randomly selected positions. Fractional target counts are rounded up or down for each sequence.
- `-seed` sets the nonnegative seed used by `AddNoise` to simulate errors and strand loss. The default, `0`, reproduces the original per-strand draws. To test another realization with the same input and error rates, run `./caliburn -action AddNoise -seed 1` before decoding.
- `-save_each_round` saves blocks and decode progress after each round in Normal mode.
- `-suppseq` is a deprecated compatibility flag. Set `Suppseq` in the preset to choose the number of Reed–Solomon parity strands per package.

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

Caliburn is released under the BSD 3-Clause License. See [LICENSE](LICENSE) for the copyright notice and license terms.
