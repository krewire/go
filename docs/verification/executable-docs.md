# Executable Documentation

Core documentation is verified by Go tests in [`conformance/docscheck`](../../internal/devtools/conformance/docscheck/docscheck.go). The checks run in every CI test job and, with every prerequisite enforced, in the CI `docs` job that release and nightly pipelines call as their quality gate. A failing check therefore blocks release publication.

## What is checked

| Check | Source of truth | Test |
|---|---|---|
| Local links and anchors resolve inside the repository | the file tree | `TestMarkdownLinks` |
| Module inventory, module/package counts, module catalog | `go.work` | `TestModuleInventory`, `TestModuleCountClaims`, `TestModuleCatalogTable` |
| Workload pages and counts | `observe.Workload` constants | `TestWorkloads` |
| `Import:` lines of module pages | Core tree and sibling checkouts | `TestModulePageImports` |
| CLI commands, groups, and flags in every `krew …` code example | [`registry.json`](../tools/krew/registry.json), generated from krew's `core/cli/app.go` | `TestCLIReference*`, `TestCLIInvocations`, `cmd/krewregistry -check` |
| Marked shell snippets execute | the snippets themselves | `TestExecutableSnippets` |
| Marked Go snippets compile and vet | the Core workspace | `TestExecutableSnippets` |
| `krew new` / `krew init` / `krew build` for every workload; `test`, `vet`, `fmt`, `verify --json`, `config --json`, `add ui/<name>` | a krew binary built from krew's default branch | `TestWorkloadOnboarding` |

`krewire.yaml` schema validation is not part of this suite: the configuration file was removed in favour of zero-configuration conventions, and `krew config --json` (checked above for valid JSON) is the supported way to inspect resolved settings.

## Snippet convention

Mark a fenced block with an HTML comment on the line before it. Unmarked blocks are illustrative and never run.

````markdown
<!-- docs:run id=quickstart-new session=quickstart requires=krew,go timeout=3m expect="created hello-world/go.mod" -->
```bash
krew new hello-world --no-input
```

<!-- docs:compile id=router-example imports=fmt,net/http,pkg.krewire.com/go/web/router -->
```go
r := router.New()
```

<!-- docs:pseudocode -->
```go
engine.Plan(ctx, brief) // shape only; not compiled
```
````

| Directive | Meaning |
|---|---|
| `docs:run` | Run with `bash -euo pipefail` in a fresh temporary directory. Blocks with the same `session` run in document order as one script in one directory. `requires` lists binaries that must be available (`krew` comes from `KREW_BIN`); `timeout` bounds the block (default `2m`); `expect` is a substring the combined output must contain — use it only for stable output. |
| `docs:compile` | Build and vet a Go block against the Core workspace (`go.work` members, `CGO_ENABLED=0`). A block without a `package` clause is wrapped in `package main` / `func main` with the comma-separated `imports`. |
| `docs:pseudocode` | Illustrative code that must not be executed or compiled. |

Every `run`/`compile` directive needs a unique `id`.

### Isolation

Snippets and onboarding steps run in temporary directories with `GOWORK=off` (a user's machine, not the contributor workspace) and an allowlisted environment: `PATH`, Go cache/proxy variables, and a throwaway `HOME`. Tokens, cloud credentials, and every other variable of the caller are dropped, so documentation can never run with production credentials. Do not mark snippets that deploy, publish, or contact paid services.

## Running locally

```bash
cd conformance
go test ./docscheck/...                                   # skips steps whose prerequisites are missing
(cd ../../krew && go build -o /tmp/krew ./cli)
KREW_BIN=/tmp/krew DOCSCHECK_STRICT=1 DOCSCHECK_REPORT=/tmp/docs-report.json go test -count=1 ./docscheck/...
go run ./cmd/krewregistry -krew ../../krew               # refresh docs/tools/krew/registry.json after CLI changes
DOCSCHECK_UPDATE=1 go test ./docscheck -run TestModuleInventory  # refresh docs/modules/inventory.md
```

`DOCSCHECK_STRICT=1` turns skipped prerequisites into failures; CI always sets it.

## Release binding

The CI `docs` job builds krew from its default branch, runs the suite strictly, and uploads `docs-verification.json` as the `docs-verification-<sha>` workflow artifact. The report (schema `krewire.docs-verification/v1`) records the commit, the release-candidate version passed by `release.yaml`/`nightly.yaml`, the Go and krew versions, and one result per check (`pass`, `fail`, `skipped`, `excepted`) with its duration. `ci-ok` depends on the `docs` job, and release/nightly publication depends on `ci-ok`.

## Exceptions

A known, accepted failure is recorded in [`exceptions.json`](./exceptions.json):

```json
{"id": "…", "check": "snippet", "file": "docs/getting-started.md", "match": "snippet/quickstart",
 "owner": "…", "rationale": "…", "review_by": "2027-01-31"}
```

`check` is one of `link`, `module-count`, `workload-count`, `import`, `cli-command`, `cli-flag`, `snippet`, `onboarding`; `match` is the exact offending text (link target, claim, `command --flag`, or result id). Every field is required. An exception past its `review_by` date fails the suite, and so does one that no finding uses (stale), so the register cannot silently grow. Excepted failures still appear in the report with status `excepted`.
