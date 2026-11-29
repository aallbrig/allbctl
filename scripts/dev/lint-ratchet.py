#!/usr/bin/env python3
"""Regenerate the "Legacy debt ratchet" block in .golangci.yml.

Runs golangci-lint with the ratchet block emptied, then writes one exclusion
rule per linter listing only the files that still have findings. Because the
block is rebuilt from current findings, running this after fixing a file
shrinks the list; `--check` fails if the committed list is larger than
needed (stale entries) or if it would have to grow (new debt).

Usage:
    scripts/dev/lint-ratchet.py           # rewrite the block
    scripts/dev/lint-ratchet.py --check   # verify the block is minimal
"""
from __future__ import annotations

import json
import re
import subprocess
import sys
from collections import defaultdict
from pathlib import Path

CONFIG = Path(".golangci.yml")
BEGIN = "      # LEGACY-RATCHET-BEGIN\n"
END = "      # LEGACY-RATCHET-END\n"


def split_config(text: str) -> tuple[str, str, str]:
    head, rest = text.split(BEGIN, 1)
    block, tail = rest.split(END, 1)
    return head, block, tail


def lint(head: str, block: str, tail: str) -> dict[str, set[str]]:
    """Lint with the given ratchet block and return {linter: {file, ...}}."""
    bare = Path(".golangci.ratchet-tmp.yml")
    bare.write_text(head + BEGIN + block + END + tail)
    try:
        proc = subprocess.run(
            ["golangci-lint", "run", "-c", str(bare), "--output.json.path=stdout",
             "--output.text.path=stderr", "--show-stats=false", "./..."],
            capture_output=True, text=True, check=False,
        )
    finally:
        bare.unlink(missing_ok=True)

    start = proc.stdout.find("{")
    if start < 0:
        sys.exit(f"golangci-lint produced no JSON report:\n{proc.stderr}")
    report = json.loads(proc.stdout[start:])

    findings: dict[str, set[str]] = defaultdict(set)
    for issue in report.get("Issues") or []:
        findings[issue["FromLinter"]].add(issue["Pos"]["Filename"].replace("\\", "/"))
    return findings


def current_findings(head: str, tail: str) -> dict[str, set[str]]:
    """Findings with an empty ratchet, iterated to a fixpoint.

    Excluding one linter for a file can surface second-order findings there
    (e.g. nolintlint reporting a now-unused //nolint), so lint again with the
    block built so far until a pass comes back clean.
    """
    total: dict[str, set[str]] = defaultdict(set)
    for _ in range(5):
        new = lint(head, render(total), tail)
        if not new:
            return total
        for linter, files in new.items():
            total[linter] |= files
    sys.exit("lint ratchet did not converge after 5 passes")


def render(findings: dict[str, set[str]]) -> str:
    lines: list[str] = []
    for linter in sorted(findings):
        files = sorted(findings[linter])
        alternation = "|".join(re.escape(f).replace("/", "/") for f in files)
        lines.append(f"      - linters: [{linter}]\n")
        lines.append(f"        path: ^({alternation})$\n")
    return "".join(lines)


def main() -> int:
    check = "--check" in sys.argv[1:]
    head, block, tail = split_config(CONFIG.read_text())
    wanted = render(current_findings(head, tail))

    if check:
        if wanted != block:
            print("FAIL — the legacy lint ratchet in .golangci.yml is out of date.", file=sys.stderr)
            print("Run scripts/dev/lint-ratchet.py; the list may only shrink.", file=sys.stderr)
            return 1
        print("PASS — legacy lint ratchet is minimal")
        return 0

    CONFIG.write_text(head + BEGIN + wanted + END + tail)
    entries = sum(len(v) for v in findings_count(wanted))
    print(f"ratchet rewritten: {wanted.count('linters:')} linters, {entries} file entries")
    return 0


def findings_count(block: str) -> list[list[str]]:
    return [m.group(1).split("|") for m in re.finditer(r"path: \^\((.*)\)\$", block)]


if __name__ == "__main__":
    sys.exit(main())
