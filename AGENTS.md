# AGENTS.md — go (`pkg.krewire.com/go/*`)

Pure multi-module Go monorepo (**16 public domain modules** + `internal/devtools`, `go.work`, no root `go.mod`, MIT). UI and TUI live in the standalone [`github.com/krewire/ui`](https://github.com/krewire/ui) repository (`css/`, `kiw/`, `ts/`, `web/`, `tui/`).
Global rules, 7-layer pyramid, and Git invariants live in root `../AGENTS.md` and `../CONVENTIONS.md`. See `llms.txt` and `.mcp.json` for AI tooling.

## Local Invariants

- **Modular Libraries**: Every module is independently importable (`go get pkg.krewire.com/go/<cat>/<mod>`).
- **Downward-Only**: `core/errors` = minimal dependency; `core/model` = stdlib + `core/errors`; no module imports `krew` or `krewire`.
- **No Hardcoding**: Never copy `krewire.css`, inline `<style>`/`<script>`, or hardcode secrets/URLs/ports in `web/docs`, `web/server`, or templates. Consume `github.com/krewire/ui/*` and `core/env`.
- **No `src/`**: Use domain dirs (`core/`, `security/`, `data/`, `web/`, `messaging/`, `async/`, `observability/`, `runtime/`, `api/`, `cloud/`, `ai/`, `mcp/`, `devtools/`, `cmd/`).
- Never use local filesystem paths in docs; use GitHub URLs or `pkg.krewire.com/go/...`.

## Verify

```bash
gofmt -l . && krew compact go-vet && krew compact go-test
```

## Closing Replies

- End every task reply with a concise, actionable **Next Steps** recommendation (1–3 concrete follow-ups relevant to the completed work).
