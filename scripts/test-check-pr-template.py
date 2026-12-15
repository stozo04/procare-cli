#!/usr/bin/env python3
"""Unit tests for scripts/check-pr-template.py."""
import importlib.util
import sys
import unittest
from pathlib import Path

SCRIPT_PATH = Path(__file__).resolve().parent / "check-pr-template.py"
SPEC = importlib.util.spec_from_file_location("check_pr_template", SCRIPT_PATH)
MOD = importlib.util.module_from_spec(SPEC)
assert SPEC.loader is not None
SPEC.loader.exec_module(MOD)

VALID_BODY = """No issue: setting up the repository PR template and automated check.

## 1. What this is
Cleanup and workflow guardrail so every PR gives Steven a consistent summary.

## 2. Reproduced
Not a bug.

## 3. What changed
Added a default pull request form and an automatic check that confirms every required section is filled out before merge.

## 4. Proof it works
Ran the validator script on valid and incomplete descriptions and confirmed pass/fail exit codes.

## 5. Keeps working
6 unit tests cover valid first lines, missing headings, empty headings, and comment-only sections. Metric: None. Logging: None.

## 6. What you need to do
Merge when ready. Risk: Low — only checks PR descriptions. Undo: revert this PR.
"""


class CheckPRTemplateTests(unittest.TestCase):
    def test_valid_no_issue(self):
        self.assertEqual(MOD.validate(VALID_BODY), [])

    def test_valid_closes_and_refs(self):
        self.assertEqual(MOD.validate(VALID_BODY.replace("No issue: setting up the repository PR template and automated check.", "Closes #12")), [])
        self.assertEqual(MOD.validate(VALID_BODY.replace("No issue: setting up the repository PR template and automated check.", "Refs #12 — follow-up UI remains")), [])

    def test_invalid_first_line(self):
        bad = VALID_BODY.replace("No issue: setting up the repository PR template and automated check.", "Fixed a thing")
        errs = MOD.validate(bad)
        self.assertTrue(any("First non-empty line" in e for e in errs))

    def test_missing_heading(self):
        bad = VALID_BODY.replace("## 4. Proof it works\n", "")
        errs = MOD.validate(bad)
        self.assertTrue(any("4. Proof it works" in e for e in errs))

    def test_empty_or_comment_only_heading(self):
        bad = VALID_BODY.replace("Not a bug.", "<!-- placeholder only -->")
        errs = MOD.validate(bad)
        self.assertTrue(any("2. Reproduced" in e and "no content" in e for e in errs))

    def test_unnumbered_headings_also_accepted(self):
        unnumbered = VALID_BODY
        for n in range(1, 7):
            unnumbered = unnumbered.replace(f"## {n}. ", "## ")
        self.assertEqual(MOD.validate(unnumbered), [])


if __name__ == "__main__":
    result = unittest.main(exit=False)
    sys.exit(0 if result.result.wasSuccessful() else 1)
