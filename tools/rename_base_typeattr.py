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
"""A tool to post-process CIL files.

It includes filtering and renaming typeattributes.
It can filter out statements that are already present in platform or system_ext
policies, except for specific exception statements (like type declarations).
It also renames `base_typeattr_NNN` attributes to `{prefix}_typeattr_NNN` to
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


def process_cil_files(input_path, output_path, prefix, filter_paths=None):
    exclusion_set = set()

    if filter_paths:
        for path in filter_paths:
            if path:
                lines = read_file_lines(path)
                for line in lines:
                    stripped = line.strip()
                    if stripped and not stripped.startswith(";"):
                        exclusion_set.add(stripped)

    input_lines = read_file_lines(input_path)
    processed_lines = []

    typeattr_counts = Counter()
    typeattr_pattern = re.compile(r"base_typeattr_(\d+)")

    for line in input_lines:
        stripped = line.strip()

        if not stripped or stripped.startswith(";"):
            continue

        # Check if the statement is a declaration or mapping that we must keep
        # (an exception).
        is_exception = is_exception_statement(stripped)

        # Filter out statements already defined in the base CIL files (e.g.
        # plat/system_ext) to unbundle the policy, except for exception
        # declarations which must be retained.
        if filter_paths and not is_exception and stripped in exclusion_set:
            continue

        # Count occurrences of base_typeattr_XXX to detect if they become
        # unused.
        for match in typeattr_pattern.finditer(stripped):
            typeattr_counts[match.group(1)] += 1

        processed_lines.append(line)

    output_lines = []

    for line in processed_lines:
        matches = list(typeattr_pattern.finditer(line))
        if matches:
            # A typeattribute with 2 or fewer references (only declared and set,
            # but never used in rules) has no active rules remaining because
            # they were filtered out. We skip writing these "dead"
            # typeattributes to prevent bloating the output.
            if all(typeattr_counts[m.group(1)] <= 2 for m in matches):
                continue
        output_lines.append(
            typeattr_pattern.sub(f"{prefix}_typeattr_\\1", line)
        )

    try:
        with open(output_path, "w", encoding="utf-8") as f:
            f.writelines(output_lines)
    except IOError as e:
        sys.exit(f"Error writing output file: {e}")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(
        description=(
            "Post-process SEPolicy CIL files by filtering out common "
            "statements and renaming typeattributes."
        )
    )
    parser.add_argument(
        "--input",
        required=True,
        help="Path to input CIL file to process",
    )
    parser.add_argument(
        "--base",
        action="append",
        help=(
            "Path to base CIL file to filter against (can be specified "
            "multiple times)"
        ),
    )
    parser.add_argument("--output", required=True, help="Output path")
    parser.add_argument(
        "--prefix", required=True, help="Prefix for typeattributes"
    )

    args = parser.parse_args()

    process_cil_files(args.input, args.output, args.prefix, args.base)
