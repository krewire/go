# AGENTS.md — go (`pkg.krewire.com/go/*`)

Pure multi-module Go monorepo (**17 independent modules**, `go.work`, no root `go.mod`, MIT).
Global rules, 7-layer pyramid, and Git invariants live in root `../AGENTS.md` and `../CONVENTIONS.md`. See `llms.txt` and `.mcp.json` for AI tooling.

## Local Invariants

- **Modular Libraries**: Every module is independently importable (`go get pkg.krewire.com/go/<cat>/<mod>`).
- **Dependency Policy** (`docs/foundation/dependency-policy.md`, enforced by `go run ./devtools/conformance/cmd/archcheck`): stdlib + first-party same-or-lower-layer imports (same layer only while acyclic) + approved official drivers in their adapter packages; no upward imports, no cycles (tests included). `core/errors` = stdlib only; `core/model` = stdlib + `core/errors`; no module imports `krew` or `krewire`.
- **No Hardcoding**: Never copy `krewire.css`, inline `<style>`/`<script>`, or hardcode secrets/URLs/ports in `web/docs`, `web/server`, or templates. Consume `pkg.krewire.com/go/ui/*` and `core/env`.
- **No `src/`**: Use domain dirs (`core/`, `security/`, `data/`, `web/`, `messaging/`, `async/`, `observability/`, `runtime/`, `api/`, `cloud/`, `ai/`, `mcp/`, `tui/`, `ui/`, `devtools/`, `cmd/`).
- Never use local filesystem paths in docs; use GitHub URLs or `pkg.krewire.com/go/...`.

## Verify

```bash
gofmt -l . && krew compact go-vet && krew compact go-test
```
