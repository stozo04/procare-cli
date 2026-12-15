# procare-cli

[![CI](https://github.com/stozo04/procare-cli/actions/workflows/ci.yml/badge.svg)](https://github.com/stozo04/procare-cli/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/stozo04/procare-cli?sort=semver)](https://github.com/stozo04/procare-cli/releases)
[![License: MIT](https://img.shields.io/badge/License-MIT-yellow.svg)](LICENSE)

An **agent-friendly**, single static **Go** CLI for **ProCare Connect** parent accounts (`schools.procareconnect.com`). Pull daily preschool activities, schedules, attendance sign-ins, notes, photos, videos, classroom chats, and school/front-office messages as structured JSON—download photos and videos atomically with SHA-256 manifests for local database handoff, and send gated messages safely with universal `--dry-run`.

No Python interpreter, no Playwright, no browser runtime.

> Point an agent at this repo. See **[the machine contract](docs/MACHINE_CONTRACT.md)** for the full self-serve guide, **[API notes](docs/API_NOTES.md)** for ProCare Connect wire details, and **[SKILL.md](SKILL.md)** for the ClawHub skill.

## Features

- **Multi-tenant & multi-child:** Automatically discovers your school's tenant API host (`*.procareconnect.com`) via `online-auth.procareconnect.com`, and supports single- or multi-child accounts (`--kid <id|name|all>`).
- **One-shot daily summary (`today --json`):** Kids, weekday schedules, meals/naps/notes/activities, sign-ins, photos, videos, and messages in one call (optionally downloading media via `--download-media`).
- **Atomic local media downloads (`media download`):** Downloads photos and videos to deterministic paths with magic-byte format detection, SHA-256 hashes, and idempotent `--skip-existing` re-runs.
- **Universal `--dry-run`:** Every read and write command supports `--dry-run --json` with zero network or disk side effects.
- **Gated outbound messaging:** `messages send` is blocked by default (`exit 78`) unless explicitly enabled via exported `PROCARE_ALLOW_SEND=true` or trusted user config (`allow_send: true`).
- **Self-healing:** Automatically re-authenticates on expired tokens (`401`), backs off and retries `429`/`5xx` errors on reads and login (never automatically retrying outbound `messages send` on `5xx` or connection drops to prevent duplicate delivery), and writes media atomically so interrupted runs recover cleanly.

## Install

**Pre-built binary:** download from the [Releases](https://github.com/stozo04/procare-cli/releases) page and place `procare-cli` on your `PATH`.

**With Go (1.24+):**

```bash
go install github.com/stozo04/procare-cli/cmd/procare-cli@latest
```

## Quick Start

Provide your ProCare Connect **Parent** credentials via environment variables, a gitignored `.env`, or a gitignored `config.json`:

```bash
export PROCARE_EMAIL="you@example.com"
export PROCARE_PASSWORD="your-password"

procare-cli login --json
procare-cli today --json
procare-cli media download --days 7 --out ./media --json
procare-cli messages list --json
```

Previewing a gated message (safe, zero network calls):

```bash
procare-cli messages send --channel conversation --body "Running 5 minutes late" --dry-run --json
```

## ClawHub Skill

Published as a public skill on ClawHub under slug `procare-cli` (`SKILL.md`), auto-updated on changes to allowlisted docs on `main` via GitHub Actions.

## Development

```bash
make build
make test-race
make check
```

## Releasing

Merging normal PRs only updates `main`. Release Please keeps one release PR open, titled `chore(main): release X.Y.Z`, with the next version picked from the PR titles since the last release (`fix:` bumps the patch number, `feat:` the minor number, `feat!:` the major number). Merging that release PR tags `vX.Y.Z`, and GoReleaser builds the Linux, macOS and Windows binaries and attaches them to the GitHub Release.

Pushing a `v*` tag by hand still runs the Release workflow on its own. If you do, set `.github/.release-please-manifest.json` to the same version in a follow-up PR.

Release Please needs **Settings → Actions → General → Workflow permissions → Allow GitHub Actions to create and approve pull requests** turned on.

## License

MIT — see [LICENSE](LICENSE).
