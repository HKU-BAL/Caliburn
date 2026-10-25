#!/usr/bin/env python3
# Copyright 2026 The University of Hong Kong, Department of Computer Science.
# Licensed under the BSD 3-Clause License. See the LICENSE file.

import argparse
import os
import re
import sys


SIZE_PATTERN = re.compile(r"^\s*(\d+(?:\.\d+)?)\s*([kmgt]?i?b)?\s*$", re.IGNORECASE)
UNITS = {
    "b": 1,
    "kb": 1000,
    "mb": 1000**2,
    "gb": 1000**3,
    "tb": 1000**4,
    "kib": 1024,
    "mib": 1024**2,
    "gib": 1024**3,
    "tib": 1024**4,
}


def parse_size(size_text: str) -> int:
    match = SIZE_PATTERN.match(size_text)
    if not match:
        raise ValueError(f"cannot parse size: {size_text!r}; examples: 2MB, 512KiB, 1048576")

    number = float(match.group(1))
    unit = (match.group(2) or "b").lower()
    if unit not in UNITS:
        raise ValueError(f"unsupported unit: {unit}")

    size_bytes = int(number * UNITS[unit])
    if size_bytes < 0:
        raise ValueError("file size cannot be negative")
    return size_bytes


def generate_random_file(output_path: str, total_size: int, chunk_size: int = 1024 * 1024) -> None:
    parent = os.path.dirname(os.path.abspath(output_path))
    if parent:
        os.makedirs(parent, exist_ok=True)

    remaining = total_size
    with open(output_path, "wb") as f:
        while remaining > 0:
            n = min(chunk_size, remaining)
            f.write(os.urandom(n))
            remaining -= n


def main() -> int:
    parser = argparse.ArgumentParser(description="Generate a random file of the given size")
    parser.add_argument("output", help="output file path, for example ./random.bin")
    parser.add_argument("size", help="file size, for example 2MB, 512KiB, or 1048576")
    parser.add_argument(
        "--chunk-size",
        default="1MiB",
        help="bytes written per chunk; default 1MiB (example: 256KiB)",
    )
    args = parser.parse_args()

    try:
        total_size = parse_size(args.size)
        chunk_size = parse_size(args.chunk_size)
        if chunk_size <= 0:
            raise ValueError("chunk-size must be greater than 0")
        generate_random_file(args.output, total_size, chunk_size)
    except ValueError as e:
        print(f"error: {e}", file=sys.stderr)
        return 1

    print(f"generated: {args.output} ({total_size} bytes)")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
