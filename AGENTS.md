# Agent notes

## Scope

- This is a local, single-profile ENEM study planner. Do not add signup, accounts, multi-user support, privacy/LGPD work, or the phase-two Radar/opportunity map unless the user changes scope.
- `TODO.md` is the current implementation handoff. `todo.txt` is the supplied brief and may mention requirements explicitly excluded by the user; follow the current scope above.
- This is not a question bank, quiz, or exam-simulation product. Study-time metrics must not be described as learning or likelihood of approval.

## Architecture and data

- Go entrypoint: `cmd/saas/main.go`; HTTP API, SQLite schema and handlers: `internal/app/`; Svelte/Vite UI: `web/src/`.
- `internal/app/app.go:migrate` initializes/updates SQLite. Preserve existing databases and use compatible migrations; `data.db` and its WAL/SHM files are local user data.
- `web/embed.go` embeds `web/dist`. Rebuild the frontend before Go builds when UI sources change; committed `web/dist` is also needed by `go test`/`go build`.
- The server must remain bound to `127.0.0.1`; the API also checks loopback/Host. Do not expose it on the LAN.
- The OpenRouter key is stored unencrypted in SQLite. Never return it from API/bootstrap responses or include it in exports/logs; exports intentionally include only a configured flag.

## Commands

- `make check`: `go test -race ./...` followed by `go vet ./...`. It does not build/check the Svelte UI.
- `make frontend`: installs npm dependencies when needed, then runs the Vite production build. Requires Node 22+.
- `make run`, `make build`, `make build-linux`, and `make build-windows` build the frontend first; generated `saas`/`saas.exe` are ignored artifacts.
- `make build-windows` cross-compiles Windows amd64 with `CGO_ENABLED=0`; the resulting executable does not need Node at runtime.
- Run one backend test with `go test ./internal/app -run '^TestGeneratePlanRespectsAvailabilityAndExistingBlocks$' -count=1`.
- `nix develop` provides Go, Node, Git, and GNU Make. No CI workflow is configured; run `make check` locally.
