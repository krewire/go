# AGENTS.md — go (`pkg.krewire.com/go/*`)

Multi-module Go workspace (`go.work` with **18 entries**, no root `go.mod`, MIT): **16 libraries** (`core`, `ai`, `async`, `cache`, `config`, `data`, `infra`, `kiw`, `mcp`, `messaging`, `observability`, `runtime`, `security`, `testing`, `util`, `web`), the **`app`** runtime module, and the **`internal/devtools`** tooling module. The generated [module inventory](docs/modules/inventory.md) is the source for counts. `kiw` is the `.kiw` template DSL (standard library only), consumed by [`krewire/ui`](https://github.com/krewire/ui) and [`krewire/krew`](https://github.com/krewire/krew). UI and TUI live in the standalone [`github.com/krewire/ui`](https://github.com/krewire/ui) repository (`css/`, `ts/`, `web/`, `tui/`); keep a checkout at `../ui` to build. There is no `krewire/hub` repository.
Global rules and Git invariants live in root `../AGENTS.md` and `../CONVENTIONS.md`. See `llms.txt` and `.mcp.json` for AI tooling.

## Local Invariants

- **Dependency Policy** ([normative](docs/foundation/dependency-policy.md), contract `internal/devtools/conformance/architecture.json`): layers are `core` = 1, the other libraries = 2, `app` and `internal/devtools` = 3 (a larger number is a higher layer). Import the standard library, first-party modules on the **same or a lower layer** (same-layer only while the full production-and-test graph stays acyclic), and approved official drivers from their adapter package only. **Upward imports and direct or indirect cycles are forbidden**, test imports included. No module imports `krew`, `krewire`, or product repositories.
- **Third-party code**: only the official drivers in `data/db/{mysql,postgres,sqlite}` (records DRV-001…003). Anything else is a violation; see the [Dependency Audit](docs/foundation/dependency-audit.md) for the remaining transitional exceptions.
- **Product/platform peer isolation** is a separate rule for product repositories (`auth`, `cloud`, `dash`, `course`, `note`, `krewire.com`, `krewire.github.io`): they never import each other.
- **Modular Libraries**: Every module is independently importable (`go get pkg.krewire.com/go/<module>`); `internal/devtools` is not public API.
- **No Hardcoding**: Never copy `krewire.css`, inline `<style>`/`<script>`, or hardcode secrets/URLs/ports in `web/docs`, `web/server`, or templates. Consume `github.com/krewire/ui/*` and `core/env`.
- **No `src/`**: Use the module directories (`core/`, `util/`, `config/`, `data/`, `cache/`, `web/`, `security/`, `async/`, `messaging/`, `observability/`, `runtime/`, `infra/`, `ai/`, `mcp/`, `testing/`, `kiw/`, `app/`, `internal/devtools/`).
- Never use local filesystem paths in docs; use GitHub URLs or `pkg.krewire.com/go/...`.

## Verify

```bash
gofmt -l . && krew compact go-vet && krew compact go-test
go run ./internal/devtools/conformance/cmd/archcheck
go test ./internal/devtools/conformance/...
```

## Closing Replies

- End every task reply with a concise, actionable **Next Steps** recommendation (1–3 concrete follow-ups relevant to the completed work).
