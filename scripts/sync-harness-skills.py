#!/usr/bin/env python3
"""Check or sync project skill mirrors across .claude, .cursor, and .codex."""
import argparse
import filecmp
import shutil
import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
HARNESSES = ("claude", "cursor", "codex")
SKILL_SLUG = "procare-cli"
ROOT_SKILL = ROOT / "SKILL.md"


def target_path(harness: str) -> Path:
    return ROOT / f".{harness}" / "skills" / SKILL_SLUG / "SKILL.md"


def main(argv: list[str]) -> int:
    ap = argparse.ArgumentParser(description=__doc__)
    ap.add_argument("--check", action="store_true", help="Exit 1 if any harness mirror differs from SKILL.md")
    ap.add_argument("--fix", action="store_true", help="Sync SKILL.md into all harness mirrors")
    args = ap.parse_args(argv)

    if not ROOT_SKILL.exists():
        print(f"missing root {ROOT_SKILL}", file=sys.stderr)
        return 1

    if args.fix:
        for h in HARNESSES:
            dst = target_path(h)
            dst.parent.mkdir(parents=True, exist_ok=True)
            shutil.copyfile(ROOT_SKILL, dst)
            print(f"synced {dst.relative_to(ROOT)}")
        return 0

    drifted = []
    for h in HARNESSES:
        dst = target_path(h)
        if not dst.exists() or not filecmp.cmp(ROOT_SKILL, dst, shallow=False):
            drifted.append(dst.relative_to(ROOT))

    if drifted:
        print("Harness skill mirrors out of sync with SKILL.md:")
        for d in drifted:
            print(f"  {d}")
        print("Run: python3 scripts/sync-harness-skills.py --fix")
        return 1

    print(f"harness skills in sync ({len(HARNESSES)} harnesses)")
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
