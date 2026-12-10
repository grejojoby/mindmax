# Mindmax

Mindmax is an open-source, self-hosted app for notes and multilingual meetings.
The server ships with a web editor and an SQLite database. The macOS client
connects to a running Mindmax server and adds native recording and speech
features.

- Write and organize rich-text notes with nested navigation, attachments, drafts,
  and recovery. Folder-backed notes are Markdown files with version history,
  including edits made in another editor.
- Run the app on your own machine or server. Use the browser or connect the macOS
  app.
- Capture meetings and review transcripts and minutes. External AI providers
  are optional and configured by the installation owner.

Mindmax is in active development. See the [implementation status](docs/evaluations/README.md)
for work in progress and measured results.

## Run locally

Install [Go 1.25.5](https://go.dev/dl/), [Node.js 24 or later](https://nodejs.org/),
and npm. Clone the repository and build the embedded web app and server.

```sh
git clone https://github.com/grejojoby/mindmax.git
cd mindmax
GO_BINARY="$(command -v go)" ./scripts/build.sh
export MINDMAX_DATA_DIR="$PWD/data"
./dist/mindmax migrate
./dist/mindmax serve
```

Open [http://127.0.0.1:9766](http://127.0.0.1:9766) to create the first account.
The [development guide](docs/development.md) covers the server and web workflow.
For containers, see the [Docker setup](docs/docker.md). The [macOS source and
build script](apps/macos/) are in this repository.

## Contribute

Read the [contribution guide](CONTRIBUTING.md), [current implementation handoff](docs/implementation-handoff.md),
and [project backlog](tasks/todo.md). Share feature ideas and reproducible bug
reports in [GitHub Issues](https://github.com/grejojoby/mindmax/issues). Report
security issues privately using the [security policy](SECURITY.md).

## License

Mindmax is licensed under [AGPL-3.0-only](LICENSE). See [dependency notices](docs/licenses.md)
for third-party software and [model notices](docs/model-notices.md) for AI
integrations.
