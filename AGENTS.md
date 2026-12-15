# Agent Instructions

- For command shapes, frozen JSON contracts, universal `--dry-run`, gated messaging, and exit codes, read [docs/MACHINE_CONTRACT.md](docs/MACHINE_CONTRACT.md).
- For ProCare Connect wire details and media CDN quirks, read [docs/API_NOTES.md](docs/API_NOTES.md).
- For security invariants and ClawHub standards, read [SECURITY.md](SECURITY.md) and [SKILL.md](SKILL.md).
- Never commit `.env`, `config.json`, or token cache files. Never weaken or remove security guard tests.

## Pull Request Workflow

- Never push changes directly to `main` — always open a pull request from a branch.
- Every pull request description must follow [.github/PULL_REQUEST_TEMPLATE.md](.github/PULL_REQUEST_TEMPLATE.md) (enforced by `.github/workflows/pr-template-check.yml`):
  - **First line:** `Closes #N` if merging finishes the issue, `Refs #N <remaining work>` only if real work remains, or `No issue: <why>`.
  - **Six required headings (all non-empty):**
    1. `What this is` — bug fix / feature / cleanup, 1–2 sentences, why it matters to Steven.
    2. `Reproduced` — bugs only: how you made it happen before fixing with proof; write `Not a bug.` if not a bug.
    3. `What changed` — 2–4 sentences a non-programmer understands (no file names or jargon).
    4. `Proof it works` — same steps after the fix, real use over tests, quoted logs/screenshots/IDs.
    5. `Keeps working` — test count + situations covered, metric to watch (or `None` + why), logging for warnings/errors (or `None` + why).
    6. `What you need to do` — merge / decide / nothing, risk level with one line why, how to undo.
