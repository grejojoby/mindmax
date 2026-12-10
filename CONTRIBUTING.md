# Contributing to Mindmax

Mindmax is a self-hosted notes and meetings app. Public issues and pull requests
are where we discuss changes. Browse the [backlog](tasks/todo.md) and
[open issues](https://github.com/grejojoby/mindmax/issues) before starting. For a
larger change, open an issue describing the problem and proposed behavior so the
design can be discussed before implementation.

## Run the app

Install Go 1.25.5, Node.js 24 or later, and npm. Set `GO_BINARY` to the full path
to your Go binary, then build the application. See the [README](README.md) for a
local SQLite setup and [development guide](docs/development.md) for details.

## Send a pull request

1. Fork the repository and make a branch from `main`.
2. Read [AGENTS.md](AGENTS.md) and the [current handoff](docs/implementation-handoff.md). For changes to editor behavior, check the web app and macOS client.
3. Run `go test ./...`, `npm --prefix web test`, and `npm --prefix web run build`. Describe what you checked and link any related issue. Include a screenshot or short recording for interface changes, using synthetic data.
4. Keep API keys, real notes, transcripts, and evaluation data out of issues, pull requests, and commits. Report vulnerabilities through the [security policy](SECURITY.md).

Contributions are licensed under [AGPL-3.0-only](LICENSE).
