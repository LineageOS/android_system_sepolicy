#!/usr/bin/env python3
#
# Copyright (C) 2026 The Android Open Source Project
#
# Licensed under the Apache License, Version 2.0 (the "License");
# you may not use this file except in compliance with the License.
# You may obtain a copy of the License at
#
#      http://www.apache.org/licenses/LICENSE-2.0
#
# Unless required by applicable law or agreed to in writing, software
# distributed under the License is distributed on an "AS IS" BASIS,
# WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
# See the License for the specific language governing permissions and
# limitations under the License.
#
"""A tool to unbundle product SEPolicy from system and system_ext policies.

It filters out statements that are already present in platform or system_ext
policies, except for specific exception statements (like type declarations).
It also renames `base_typeattr_NNN` attributes to `product_typeattr_NNN` to
avoid collisions.
"""

import argparse
from collections import Counter
import os
import re
import sys


def read_file_lines(filepath):
    if not os.path.exists(filepath):
        sys.exit(f"Error: File not found: {filepath}")
    with open(filepath, "r", encoding="utf-8") as f:
        return f.readlines()


def is_exception_statement(line):
    keywords = [
        "(type ",
        "(typeattribute ",
        "(typeattributeset ",
        "(roletype ",
    ]

    for kw in keywords:
        if line.startswith(kw):
            return True

    return False


def process_cil_files(plat_path, system_ext_path, product_path, output_path):
    exclusion_set = set()

    for path in [plat_path, system_ext_path]:
        lines = read_file_lines(path)
        for line in lines:
            stripped = line.strip()
            if stripped and not stripped.startswith(";"):
                exclusion_set.add(stripped)

    product_lines = read_file_lines(product_path)
    processed_lines = []

    typeattr_counts = Counter()
    typeattr_pattern = re.compile(r"base_typeattr_(\d+)")

    for line in product_lines:
        stripped = line.strip()

        if stripped.startswith(";"):
            continue

        is_exception = is_exception_statement(stripped)

        if not stripped or (not is_exception and stripped in exclusion_set):
            continue

        for match in typeattr_pattern.finditer(stripped):
            typeattr_counts[match.group(1)] += 1

        processed_lines.append(line)

    output_lines = []

    for line in processed_lines:
        matches = list(typeattr_pattern.finditer(line))
        if matches:
            if all(typeattr_counts[m.group(1)] <= 2 for m in matches):
                continue
        output_lines.append(typeattr_pattern.sub(r"product_typeattr_\1", line))

    try:
        with open(output_path, "w", encoding="utf-8") as f:
            f.writelines(output_lines)
    except IOError as e:
        sys.exit(f"Error writing output file: {e}")


if __name__ == "__main__":
    # Simple argument parsing
    parser = argparse.ArgumentParser(
        description=(
            "Unbundle product SEPolicy by filtering out common statements and"
            " renaming typeattributes."
        )
    )
    parser.add_argument(
        "--plat", required=True, help="Path to plat_sepolicy.cil"
    )
    parser.add_argument(
        "--system_ext", required=True, help="Path to system_ext_sepolicy.cil"
    )
    parser.add_argument(
        "--product", required=True, help="Path to product_sepolicy.cil"
    )
    parser.add_argument("--output", required=True, help="Output path")

    args = parser.parse_args()

    process_cil_files(args.plat, args.system_ext, args.product, args.output)
