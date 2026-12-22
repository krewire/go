# `devtools`

Import: `pkg.krewire.com/go/devtools`

Module overview for the `devtools` Core module (a `go.work` member). Import its packages individually; the module root itself has no Go package.

Package and module counts are generated in the [module inventory](./inventory.md).

## Packages

| Package | Summary | Reference |
|---|---|---|
| `pkg.krewire.com/go/devtools/conformance/cmd/krewregistry` | Command krewregistry writes docs/tools/krew/registry.json, the recorded krew command registry that conformance/docscheck checks the CLI reference against. | — |
| `pkg.krewire.com/go/devtools/conformance/cmd/phase0` | Command phase0 runs the Phase 0 conformance gate (krewire/krewire#167) and prints a redacted, source-bound report. | — |
| `pkg.krewire.com/go/devtools/conformance/cmd/procbench` | Command procbench builds the procbench reference targets with CGO_ENABLED=0 and records process-level cold start and RSS samples. | — |
| `pkg.krewire.com/go/devtools/conformance/docscheck` | Package docscheck verifies that Core documentation matches the repository: local links resolve, module and workload inventories and counts come from code, module reference pages name real import paths, and the krew CLI reference agrees with a snapshot of the real command registry. | — |
| `pkg.krewire.com/go/devtools/conformance/phase0` | Package phase0 is the Phase 0 conformance gate (krewire/krewire#167). | — |
| `pkg.krewire.com/go/devtools/conformance/procbench` | Package procbench measures whole-process cost of minimal HTTP services: cold start (process spawn to first successful /health response), resident set size idle and after a fixed request load, and binary size. | — |
| `pkg.krewire.com/go/devtools/conformance/procbench/targets/router` | — | — |
| `pkg.krewire.com/go/devtools/conformance/procbench/targets/stdlib` | — | — |
| `pkg.krewire.com/go/devtools/conformance/procbench/targets/web` | — | — |
| `pkg.krewire.com/go/devtools/conformance/starter` | Package starter proves that a project starter works for somebody who has nothing but the published sources (krewire/krewire#853). | — |
| `pkg.krewire.com/go/devtools/resolver` | Package resolver maps a `kiw add`/`kiw remove` package spec to the installer that manages it: a registered Krewire plugin, a Go module (via `go get`), or an npm package. | — |
| `pkg.krewire.com/go/devtools/templates` | Package templates holds the project starters of Krewire and renders them into a directory. | [templates](./templates.md) |
| `pkg.krewire.com/go/devtools/toolchain/adapter` | Package adapter defines the protocol between the unified toolchain (host) and an AI engine — the proprietary Krew engine or any third-party agent — and ships both ends of its reference transport: JSON-RPC 2.0 over stdio, one JSON message per line. | — |
| `pkg.krewire.com/go/devtools/toolchain/conformance` | Package conformance is the executable compatibility suite for adapter engines. | — |
| `pkg.krewire.com/go/devtools/toolchain/contract` | Package contract defines the versioned, machine-readable contracts shared by the unified Krewire developer toolchain (`krew`), its deterministic commands, and every AI engine that plugs into it — the proprietary Krew engine as well as third-party agents. | — |
| `pkg.krewire.com/go/devtools/toolchain/fakeengine` | Package fakeengine is the reference adapter.Engine: a deterministic, LLM-free engine that proves the contract end to end. | — |
| `pkg.krewire.com/go/devtools/toolchain/mcpclient` | Package mcpclient is a policy-governed Model Context Protocol (MCP) client that lets a Krewire agent discover and call tools on explicitly configured external MCP servers. | [mcpclient](./mcpclient.md) |
| `pkg.krewire.com/go/devtools/toolchain/policy` | Package policy authorizes engine-requested tool calls against the host policy, the task brief's scope, and HMAC-authenticated approval records. | — |
| `pkg.krewire.com/go/devtools/toolchain/projctx` | Package projctx derives the contract.ProjectContext from a repository's source-of-truth files — go.mod, the root version declaration, AGENTS.md, krewire.yaml, Go package sources, executable architecture guards, and ADRs — and lints it with stable diagnostic codes. | — |
| `pkg.krewire.com/go/devtools/toolchain/sandbox` | Package sandbox runs constrained child processes for the toolchain: explicit argv (no shell), an allowlisted environment, a working directory confined to the workspace, a deadline, bounded output, and process-group termination on Unix (krewire/krewire#164). | — |
| `pkg.krewire.com/go/devtools/toolchain/workflow` | Package workflow orchestrates the shared AI-native lifecycle — discover, plan, decompose, implement, verify, review, report — inside the toolchain. | — |
