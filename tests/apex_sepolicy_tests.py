#!/usr/bin/env python3
#
# Copyright 2023 The Android Open Source Project
#
# Licensed under the Apache License, Version 2.0 (the "License");
# you may not use this file except in compliance with the License.
# You may obtain a copy of the License at
#
#     http://www.apache.org/licenses/LICENSE-2.0
#
# Unless required by applicable law or agreed to in writing, software
# distributed under the License is distributed on an "AS IS" BASIS,
# WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
# See the License for the specific language governing permissions and
# limitations under the License.
""" A tool to test APEX file_contexts

Usage:
    $ deapexer list -Z foo.apex > /tmp/fc
    $ apex_sepolicy_tests -f /tmp/fc
"""


import argparse
import fileinput
import os
import pathlib
import pkgutil
import re
import sys
import tempfile
from dataclasses import dataclass
from typing import Callable, List

import policy
import utils

@dataclass
class Is:
    """Exact matcher for a path."""
    path: str


@dataclass
class Glob:
    """Path matcher with pathlib.PurePath.match"""
    pattern: str


@dataclass
class Regex:
    """Path matcher with re.match"""
    pattern: str


@dataclass
class BinaryFile:
    pass


@dataclass
class MatchPred:
    pred: Callable[[str], bool]


Matcher = Is | Glob | Regex | BinaryFile | MatchPred


# predicate functions for Func matcher


@dataclass
class AllowPerm:
    """Rule checking if scontext has 'perm' to the entity"""
    tclass: str
    scontext: set[str]
    perm: str


@dataclass
class ResolveType:
    """Rule checking if type can be resolved"""
    pass


@dataclass
class NotAnyOf:
    """Rule checking if entity is not labelled as any of the given labels"""
    labels: set[str]


@dataclass
class HasAttr:
    """Rule checking if the context has the specified attribute"""
    attr: str


Rule = AllowPerm | ResolveType | NotAnyOf | HasAttr


# Helper for 'read'
def AllowRead(tclass, scontext):
    return AllowPerm(tclass, scontext, 'read')


def match_path(path: str, matcher: Matcher) -> bool:
    """True if path matches with the given matcher"""
    match matcher:
        case Is(target):
            return path == target
        case Glob(pattern):
            return pathlib.PurePath(path).match(pattern)
        case Regex(pattern):
            return re.match(pattern, path)
        case BinaryFile():
            return path.startswith('./bin/') and not path.endswith('/')
        case MatchPred(pred):
            return pred(path)
        case _:
            sys.exit(f'unknown matcher: {matcher}')


# List of (apex_name, binary_path, tcontext) tuples that we expect to be
# missing. That can happen when an APEX adds a new binary that only will be used
# in a later platform version where the context is present. This should always
# be empty at ToT, but may come into use in released versions as they take APEX
# updates.
expected_missing_contexts = set([
])


def check_rule(
    pol: policy.Policy,
    path: str,
    tcontext: str,
    rule: Rule,
    encountered_missing_contexts: set[tuple[str, str, str]],
    apex_name: str | None,
) -> List[str]:
    """Returns error message if scontext can't read the target"""
    loc = path
    if apex_name:
        loc = f'{loc} in {apex_name}'
    errors = []
    match rule:
        case AllowPerm(tclass, scontext, perm):
            # Test every source in scontext(set)
            for s in scontext:
                te_rules = list(pol.QueryTERule(scontext={s},
                                                tcontext={tcontext},
                                                tclass={tclass},
                                                perms={perm}))
                if len(te_rules) > 0:
                    continue  # no errors

                errors.append(f"Error: {loc}: {s} can't {perm}. (tcontext={tcontext})")
        case ResolveType():
            if tcontext not in pol.GetAllTypes(False):
                if (apex_name, path, tcontext) in expected_missing_contexts:
                    encountered_missing_contexts.add((apex_name, path, tcontext))
                else:
                    errors.append(
                        f'Error: {loc}: tcontext({tcontext}) is unknown. '
                        'If that is intentional add it to expected_missing_contexts in the test.'
                    )
        case NotAnyOf(labels):
            if tcontext in labels:
                errors.append(f"Error: {loc}: can't be labelled as '{tcontext}'")
        case HasAttr(attr):
            if tcontext not in pol.QueryTypeAttribute(attr, True):
                errors.append(f"Error: {loc}: tcontext({tcontext}) must be associated with {attr}")
    return errors


target_specific_rules = [
    (Glob('*'), ResolveType()),
]


generic_rules = [
    # binaries should be executable
    (BinaryFile(), NotAnyOf({'vendor_file'})),
    # permissions
    (Is('./etc/permissions/'), AllowRead('dir', {'system_server'})),
    (Glob('./etc/permissions/*.xml'), AllowRead('file', {'system_server'})),
    # init scripts with optional SDK version (e.g. foo.rc, foo.32rc)
    (Regex(r'\./etc/.*\.\d*rc'), AllowRead('file', {'init'})),
    # vintf fragments
    (Is('./etc/vintf/'), AllowRead('dir', {'servicemanager', 'apexd'})),
    (Glob('./etc/vintf/*.xml'), AllowRead('file', {'servicemanager', 'apexd'})),
    # ./ and apex_manifest.pb
    (Is('./apex_manifest.pb'), AllowRead('file', {'linkerconfig', 'apexd'})),
    (Is('./'), AllowPerm('dir', {'linkerconfig', 'apexd'}, 'search')),
    # linker.config.pb
    (Is('./etc/linker.config.pb'), AllowRead('file', {'linkerconfig'})),
]


all_rules = target_specific_rules + generic_rules


def base_attr_for(partition):
    if partition in ['system', 'system_ext', 'product']:
        return 'system_file_type'
    elif partition in ['vendor', 'odm']:
        return 'vendor_file_type'
    else:
        sys.exit(f"Error: invalid partition: {partition}\n")


def system_vendor_rule(partition):
    exceptions = [
        "./etc/linker.config.pb"
    ]
    def pred(path):
        return path not in exceptions

    return MatchPred(pred), HasAttr(base_attr_for(partition))


def check_line(
    pol: policy.Policy,
    line: str,
    rules: List[tuple[Matcher, Rule]],
    ignore_unknown_context: bool,
    encountered_missing_contexts: set[tuple[str, str, str]],
    apex_name: str | None,
) -> List[str]:
    """Parses a file_contexts line and runs checks"""
    # skip empty/comment line
    line = line.strip()
    if line == '' or line[0] == '#':
        return []

    # parse
    split = line.split()
    if len(split) != 2:
        return [f"Error: invalid file_contexts: {line}"]
    path, context = split[0], split[1]
    if len(context.split(':')) != 4:
        return [f"Error: invalid file_contexts: {line}"]
    tcontext = context.split(':')[2]

    if ignore_unknown_context and tcontext not in pol.GetAllTypes(False):
        return []

    # check rules
    errors = []
    for matcher, rule in rules:
        if match_path(path, matcher):
            errors.extend(
                check_rule(
                    pol,
                    path,
                    tcontext,
                    rule,
                    encountered_missing_contexts,
                    apex_name,
                )
            )
    return errors


def do_main(work_dir):
    """Do testing"""
    parser = argparse.ArgumentParser()
    parser.add_argument('--all', action='store_true', help='tests ALL aspects')
    parser.add_argument('-f', '--file_contexts', required=True, help='output of "deapexer list -Z"')
    parser.add_argument('-p', '--partition', help='partition to check Treble violations')
    parser.add_argument('--apex_name', help='Name of the APEX being checked (without extension)')
    args = parser.parse_args()

    lib_path = policy.ReadLibsepolwrap(work_dir)
    policy_path = utils.extract_data(work_dir, 'precompiled_sepolicy')
    pol = policy.Policy(policy_path, None, lib_path)

    # ignore unknown contexts unless --all is specified
    ignore_unknown_context = True
    if args.all:
        ignore_unknown_context = False

    rules = all_rules
    if args.partition:
        rules.append(system_vendor_rule(args.partition))

    errors = []
    encountered_missing_contexts = set()
    apex_name = args.apex_name

    with fileinput.input(files=(args.file_contexts), mode='r', encoding='utf-8') as file_contexts:
        for line in file_contexts:
            errors.extend(
                check_line(
                    pol,
                    line,
                    rules,
                    ignore_unknown_context,
                    encountered_missing_contexts,
                    apex_name,
                )
            )

    if not ignore_unknown_context and apex_name:
        current_apex_allowlist = [
            entry
            for entry in expected_missing_contexts
            if entry[0] == apex_name
        ]
        unencountered_missing_contexts = (
            set(current_apex_allowlist) - encountered_missing_contexts
        )
        for entry in unencountered_missing_contexts:
            errors.append(
                f'Error: expected_missing_contexts contains unused entry for apex: {entry}'
            )

    if len(errors) > 0:
        sys.exit('\n'.join(errors))


if __name__ == '__main__':
    # On a certain environment (e.g. NFS), cleanup may fail. Ignore it.
    with tempfile.TemporaryDirectory(ignore_cleanup_errors=True) as temp_dir:
        do_main(temp_dir)
