#!/usr/bin/env python3
"""Validate that a PR body follows .github/PULL_REQUEST_TEMPLATE.md."""
import os
import re
import sys

FIRST_LINE_RE = re.compile(r"^(Closes #\d+|Refs #\d+\b.*|No issue:\s+\S.*)$")

REQUIRED_HEADINGS = [
    ("1. What this is", re.compile(r"^#{1,6}\s+(?:1\.\s*)?What this is\b", re.IGNORECASE)),
    ("2. Reproduced", re.compile(r"^#{1,6}\s+(?:2\.\s*)?Reproduced\b", re.IGNORECASE)),
    ("3. What changed", re.compile(r"^#{1,6}\s+(?:3\.\s*)?What changed\b", re.IGNORECASE)),
    ("4. Proof it works", re.compile(r"^#{1,6}\s+(?:4\.\s*)?Proof it works\b", re.IGNORECASE)),
    ("5. Keeps working", re.compile(r"^#{1,6}\s+(?:5\.\s*)?Keeps working\b", re.IGNORECASE)),
    ("6. What you need to do", re.compile(r"^#{1,6}\s+(?:6\.\s*)?What you need to do\b", re.IGNORECASE)),
]


def strip_html_comments(text: str) -> str:
    return re.sub(r"<!--.*?-->", "", text, flags=re.DOTALL)


def validate(body: str) -> list[str]:
    errors: list[str] = []
    cleaned = strip_html_comments(body or "").replace("\r\n", "\n")
    lines = cleaned.split("\n")

    first = next((line.strip() for line in lines if line.strip()), "")
    if not first or not FIRST_LINE_RE.match(first):
        errors.append(
            "First non-empty line must be 'Closes #N', 'Refs #N <remaining work>', or 'No issue: <why>'."
        )

    positions: list[tuple[str, int]] = []
    for label, pattern in REQUIRED_HEADINGS:
        idx = next((i for i, line in enumerate(lines) if pattern.match(line.strip())), -1)
        if idx == -1:
            errors.append(f"Missing required heading: {label}")
        else:
            positions.append((label, idx))

    positions.sort(key=lambda pair: pair[1])
    for i, (label, start) in enumerate(positions):
        end = positions[i + 1][1] if i + 1 < len(positions) else len(lines)
        section_text = "\n".join(lines[start + 1 : end]).strip()
        if not section_text:
            errors.append(f"Heading '{label}' has no content.")

    return errors


def main() -> int:
    body = os.environ.get("PR_BODY")
    if body is None:
        body = sys.stdin.read()
    errs = validate(body)
    if errs:
        print("PR description failed template check:", file=sys.stderr)
        for err in errs:
            print(f"  - {err}", file=sys.stderr)
        return 1
    print("PR description matches required template (first line + all 6 headings present).")
    return 0


if __name__ == "__main__":
    sys.exit(main())
