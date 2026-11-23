# AGENTS.md

## Working principles

- Read [the implementation handoff](docs/implementation-handoff.md), the relevant
  [plan](tasks/plan.md), and [backlog](tasks/todo.md) before starting work.
- Think before coding. Prefer simple designs and surgical changes.
- Produce and review UI mockups and storyboards before application implementation.
- Keep first-release scope separate from Phase 7 Projects and later native clients.
- Treat proposed quality and resource targets as unmeasured until evidence exists.
- Always stage new project files. Never stage credentials, recordings, or private evaluation data.

## Go environment

- GOROOT: `/Users/grejo.j/.gvm/gos/go1.25.5/`
- Go binary: `/Users/grejo.j/.gvm/gos/go1.25.5/bin/go`
- Always use this path directly on this workstation. Do not discover another Go installation through system, Homebrew, or ServBay paths.

## Web and native parity

- Every user-facing feature is added to **both** the web app and the native app (macOS first, then iPhone/iPad). Land them together or record the gap the same day; do not ship one side and forget the other.
- If something cannot be supported on one side, **flag it while implementing**: tell the user in the same turn and add a row to [docs/parity.md](docs/parity.md) with the reason and what would close it. Do not silently diverge.
- Shared behavior (provider requests, prompts, JSON shapes, validation rules, consent defaults) lives in one contract document, e.g. [docs/meeting-ai-contract.md](docs/meeting-ai-contract.md). Change the contract first, then both clients.
