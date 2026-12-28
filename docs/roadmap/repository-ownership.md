# Repository ownership of roadmap work

Status: inventory for [krewire/go#860](https://github.com/krewire/go/issues/860), taken on 2026-12-22.

> **Update 2026-12-28 ([krewire/go#862](https://github.com/krewire/go/issues/862)).** After this inventory, `main`
> moved the UI and TUI code into the separate [`krewire/ui`](https://github.com/krewire/ui) repository (dcac6c1,
> a90e8ac), moved the `.kiw` DSL to `pkg.krewire.com/go/kiw` (c09332a), and replaced the `api`, `cloud`, `ui`, `tui`, and
> `devtools` modules with the 18-entry workspace listed in the [Go Module Inventory](../modules/inventory.md) (`cloud`
> became `infra` and `async/worker`, `devtools` became `internal/devtools`, the package resolver and `api/commerce` were
> removed). Rows below that route work to `ui/`, `tui/`, `api/`, `cloud/`, or `devtools/` inside `krewire/go` are
> superseded: UI and TUI work belongs to `krewire/ui`, and the remaining paths need re-verification against the
> current tree.

## Rule

Roadmap items are GitHub Issues in the repository that owns the implementation.
There is no central roadmap or governance repository. Work that spans
repositories gets one linked Issue per owning repository, and each Issue links
the others.

| Work | Owner repository |
|---|---|
| Go libraries (`pkg.krewire.com/go/*`: `core`, `util`, `config`, `data`, `cache`, `web`, `security`, `async`, `messaging`, `observability`, `runtime`, `infra`, `ai`, `mcp`, `testing`, `kiw`, `app`, `internal/devtools`) | [`krewire/go`](https://github.com/krewire/go) |
| UI and TUI (`github.com/krewire/ui/{css,ts,web,tui}`) | [`krewire/ui`](https://github.com/krewire/ui) |
| CLI and developer toolchain (`krew`) | [`krewire/krew`](https://github.com/krewire/krew) |
| Agent engine | [`krewire/agent`](https://github.com/krewire/agent) |
| Products | [`krewire/auth`](https://github.com/krewire/auth), [`krewire/cloud`](https://github.com/krewire/cloud), [`krewire/dash`](https://github.com/krewire/dash) |
| Composite framework and framework documentation (`content/`) | [`krewire/krewire`](https://github.com/krewire/krewire) |
| Official website and remote MCP server | [`krewire/krewire.com`](https://github.com/krewire/krewire.com) |
| Community portal | [`krewire/krewire.github.io`](https://github.com/krewire/krewire.github.io) |
| TypeScript, Rust, Python, PHP libraries | [`krewire/ts`](https://github.com/krewire/ts), [`krewire/rs`](https://github.com/krewire/rs), [`krewire/py`](https://github.com/krewire/py), [`krewire/php`](https://github.com/krewire/php) |

Driver and adapter placement: there is no replacement for the former `hub`
repository. The SQLite, MySQL, and PostgreSQL/pgx drivers are approved official
drivers scoped to `pkg.krewire.com/go/data/*` (`data/db/sqlite`, `data/db/mysql`,
`data/db/postgres`; records DRV-001 to DRV-003 in
`internal/devtools/conformance/architecture.json`, [#859](https://github.com/krewire/go/issues/859),
[krewire/krewire#5](https://github.com/krewire/krewire/issues/5)). The HSM
adapter belongs to [`krewire/auth`](https://github.com/krewire/auth) as
`auth/hsm`. The former `hub/plugin` is `core/plugin`; the former `hub/resolver`
(briefly `devtools/resolver`) was removed on `main`.

## Unavailable repositories

Checked with `gh repo view` on 2026-12-22. None of these resolve; the
organization has 15 non-archived repositories (`go`, `krew`, `agent`, `auth`,
`cloud`, `dash`, `krewire`, `krewire.com`, `krewire.github.io`, `ts`, `rs`,
`py`, `php`, `course`, `experimental`).

| Repository | Where its content is now |
|---|---|
| `krewire/internal` | Not available. Roadmap files and decision issues (for example `internal#8`, `internal#14`, `internal#24`) are not readable. Its ADRs will not be recreated. |
| `krewire/hub` | Drivers absorbed into `krewire/go` (`data/db/*`), plugin registry in `core/plugin`; the package resolver was later removed. The framework compiler plugins (Tailwind, Svelte, Vue) and the Z3 bridge were removed and get no replacement. |
| `krewire/ui`, `krewire/tui` | Since 2026-12-26 the UI and TUI Go modules live in the re-created `krewire/ui` repository (`css`, `ts`, `web`, `tui`); `krewire/tui` does not exist. TypeScript code in `krewire/ts` (`ui/`, `tui/`). Issues such as `krewire/ui#9` and `krewire/ui#13` are not readable. |
| `krewire/test` | Go code in `krewire/go` (`testing/`); TypeScript code in `krewire/ts` (`test/`). |
| `krewire/services` (`services/auth`, `services/cloud`) | `krewire/auth`, `krewire/cloud`. |
| `krewire/panel`, `krewire/forge`, `krewire/vault` | Not found. `panel` exists only as the package `ui/panel`. |

Related name collision: `krewire/krewire` was the old name of this repository
and is now the composite framework repository, so old links such as
`github.com/krewire/krewire/issues/145` or
`github.com/krewire/krewire/blob/main/docs/...` no longer reach this
repository. These links are listed below but are not part of this inventory's
counts.

## Summary

| Source | Found | Historical | Actionable | Action taken |
|---|---|---|---|---|
| Open issues, all 15 repositories (667 open issues scanned) | 162 issues | 3 | 159 | Updated by the maintainer on 2026-12-22 |
| Closed issues (`gh search issues --state closed`) | about 60 matches (`internal` 40, `hub` 8, `ui` 11, `tui` 1) | all | 0 | None: history stays as written |
| Milestones, all 15 repositories | 0 | 0 | 0 | None: no milestones exist |
| Maintained documentation (8 repositories cloned) | see per-repository table | dated evidence records | see table | Fixed in place |

Historical open issues: [go#142](https://github.com/krewire/go/issues/142)
(dated 2026-11-21 baseline), [go#859](https://github.com/krewire/go/issues/859)
and [go#860](https://github.com/krewire/go/issues/860) (they describe the
absence). Evidence paragraphs inside actionable issues (CI run logs in #832 and
#162, the `ee82e551` commit citation in #829) are also historical and keep
their wording.

## Open issues

### Roadmap links to `krewire/internal` (Phase 0 to 2, 25 issues)

Each has a "Roadmap reference" link to `krewire/internal/blob/main/docs/roadmap/2027/Q1/...`. The Issue itself becomes the roadmap item.

| Issues | Owner | Notes |
|---|---|---|
| [go#159](https://github.com/krewire/go/issues/159), [go#160](https://github.com/krewire/go/issues/160), [go#161](https://github.com/krewire/go/issues/161) | `krewire/go` | Architecture drift, threat model, layering contract (`internal/devtools/conformance`, `architecture.json`) |
| [go#162](https://github.com/krewire/go/issues/162) | `krewire/go` + `krewire/krew` | Configuration contract decision; Core `34469c6` and Krew `4e1647c` already removed `krewire.yaml` |
| [go#163](https://github.com/krewire/go/issues/163), [go#164](https://github.com/krewire/go/issues/164), [go#165](https://github.com/krewire/go/issues/165), [go#166](https://github.com/krewire/go/issues/166), [go#167](https://github.com/krewire/go/issues/167), [go#168](https://github.com/krewire/go/issues/168), [go#169](https://github.com/krewire/go/issues/169) | `krewire/go` | Phase 0 gates: `archcheck` in `internal/devtools/conformance` (the `phase0` package was removed on `main`). #168 needs a linked `krewire/krew` issue if hooks ship through the CLI |
| [go#170](https://github.com/krewire/go/issues/170), [go#171](https://github.com/krewire/go/issues/171), [go#172](https://github.com/krewire/go/issues/172), [go#173](https://github.com/krewire/go/issues/173), [go#174](https://github.com/krewire/go/issues/174), [go#176](https://github.com/krewire/go/issues/176) | `krewire/go` | Concurrency, memory governors, CAS cache (`async`, `runtime`) |
| [go#175](https://github.com/krewire/go/issues/175) | `krewire/krew` (+ `krewire/go`) | Packaging in `krew`; needs a linked `krewire/krew` issue |
| [go#177](https://github.com/krewire/go/issues/177), [go#178](https://github.com/krewire/go/issues/178), [go#179](https://github.com/krewire/go/issues/179), [go#180](https://github.com/krewire/go/issues/180), [go#181](https://github.com/krewire/go/issues/181), [go#183](https://github.com/krewire/go/issues/183) | `krewire/go` | `testing/synctime`, `testing/perturb`, `testing/quarantine`, `testing/mutate`, `testing/cmd/testgate` |
| [go#182](https://github.com/krewire/go/issues/182) | `krewire/krew` + `krewire/go` | `krew test` flags in `krew`; test-gate action in `testing/cmd/testgate` |

### `ui`/`tui` repository scope (70 issues)

2026-Q3 template: "**Repository Scope**: `ui` and `tui` repositories (`github.com/krewire/ui/*`, `github.com/krewire/tui/*`)".
2027-Q3 template: Model C package-based component distribution for `github.com/krewire/ui/*` and scope (`ui`, `krew`, `krewire`, `tui`, `agent`).

| Issues | Owner | Notes |
|---|---|---|
| [go#240](https://github.com/krewire/go/issues/240), [go#241](https://github.com/krewire/go/issues/241), [go#242](https://github.com/krewire/go/issues/242), [go#243](https://github.com/krewire/go/issues/243), [go#244](https://github.com/krewire/go/issues/244), [go#245](https://github.com/krewire/go/issues/245), [go#246](https://github.com/krewire/go/issues/246), [go#247](https://github.com/krewire/go/issues/247), [go#248](https://github.com/krewire/go/issues/248), [go#249](https://github.com/krewire/go/issues/249), [go#250](https://github.com/krewire/go/issues/250), [go#251](https://github.com/krewire/go/issues/251), [go#253](https://github.com/krewire/go/issues/253), [go#254](https://github.com/krewire/go/issues/254), [go#255](https://github.com/krewire/go/issues/255), [go#256](https://github.com/krewire/go/issues/256), [go#257](https://github.com/krewire/go/issues/257), [go#258](https://github.com/krewire/go/issues/258), [go#259](https://github.com/krewire/go/issues/259), [go#260](https://github.com/krewire/go/issues/260), [go#261](https://github.com/krewire/go/issues/261), [go#262](https://github.com/krewire/go/issues/262), [go#263](https://github.com/krewire/go/issues/263), [go#264](https://github.com/krewire/go/issues/264), [go#265](https://github.com/krewire/go/issues/265), [go#267](https://github.com/krewire/go/issues/267) | `krewire/go` (`ui/`, `tui/`) | |
| [go#252](https://github.com/krewire/go/issues/252), [go#266](https://github.com/krewire/go/issues/266) | `krewire/go` + `krewire/krew` | CLI integration needs a linked `krewire/krew` issue |
| [go#373](https://github.com/krewire/go/issues/373), [go#374](https://github.com/krewire/go/issues/374), [go#375](https://github.com/krewire/go/issues/375), [go#376](https://github.com/krewire/go/issues/376), [go#377](https://github.com/krewire/go/issues/377), [go#378](https://github.com/krewire/go/issues/378), [go#380](https://github.com/krewire/go/issues/380), [go#381](https://github.com/krewire/go/issues/381), [go#382](https://github.com/krewire/go/issues/382), [go#383](https://github.com/krewire/go/issues/383), [go#384](https://github.com/krewire/go/issues/384), [go#386](https://github.com/krewire/go/issues/386), [go#387](https://github.com/krewire/go/issues/387), [go#388](https://github.com/krewire/go/issues/388), [go#389](https://github.com/krewire/go/issues/389), [go#390](https://github.com/krewire/go/issues/390), [go#391](https://github.com/krewire/go/issues/391), [go#393](https://github.com/krewire/go/issues/393), [go#394](https://github.com/krewire/go/issues/394), [go#395](https://github.com/krewire/go/issues/395), [go#396](https://github.com/krewire/go/issues/396), [go#397](https://github.com/krewire/go/issues/397), [go#398](https://github.com/krewire/go/issues/398), [go#399](https://github.com/krewire/go/issues/399), [go#400](https://github.com/krewire/go/issues/400), [go#401](https://github.com/krewire/go/issues/401), [go#402](https://github.com/krewire/go/issues/402), [go#403](https://github.com/krewire/go/issues/403), [go#404](https://github.com/krewire/go/issues/404), [go#405](https://github.com/krewire/go/issues/405), [go#407](https://github.com/krewire/go/issues/407), [go#408](https://github.com/krewire/go/issues/408), [go#409](https://github.com/krewire/go/issues/409), [go#410](https://github.com/krewire/go/issues/410), [go#412](https://github.com/krewire/go/issues/412), [go#414](https://github.com/krewire/go/issues/414) | `krewire/go` (`ui/`, `tui/`, `web/`) | |
| [go#379](https://github.com/krewire/go/issues/379), [go#385](https://github.com/krewire/go/issues/385), [go#392](https://github.com/krewire/go/issues/392), [go#406](https://github.com/krewire/go/issues/406), [go#413](https://github.com/krewire/go/issues/413) | `krewire/go` + `krewire/krew` | Packaging/CLI part needs a linked `krewire/krew` issue |
| [go#411](https://github.com/krewire/go/issues/411) | `krewire/go` + `krewire/agent` | "AI component generator in agent": needs maintainer decision on whether the generator belongs in `krewire/agent` or `krewire/go` (`ai/`) |

### `hub` repository scope (42 issues)

Template: "**Repository Scope**: ... (`krew`, `krewire`, `hub`, `cloud`)", a Port & Adapter boundary with third-party drivers isolated in `hub/*`, "Strict Port & Adapter driver decoupling (`hub/*` isolation)". #346, #347, #348 and #350 also name `hub` in the title.

| Issues | Owner | Notes |
|---|---|---|
| [go#331](https://github.com/krewire/go/issues/331), [go#332](https://github.com/krewire/go/issues/332), [go#333](https://github.com/krewire/go/issues/333), [go#334](https://github.com/krewire/go/issues/334), [go#335](https://github.com/krewire/go/issues/335), [go#336](https://github.com/krewire/go/issues/336), [go#337](https://github.com/krewire/go/issues/337), [go#338](https://github.com/krewire/go/issues/338), [go#339](https://github.com/krewire/go/issues/339), [go#340](https://github.com/krewire/go/issues/340), [go#341](https://github.com/krewire/go/issues/341), [go#342](https://github.com/krewire/go/issues/342), [go#343](https://github.com/krewire/go/issues/343), [go#344](https://github.com/krewire/go/issues/344), [go#345](https://github.com/krewire/go/issues/345), [go#346](https://github.com/krewire/go/issues/346), [go#347](https://github.com/krewire/go/issues/347), [go#348](https://github.com/krewire/go/issues/348), [go#349](https://github.com/krewire/go/issues/349), [go#350](https://github.com/krewire/go/issues/350), [go#351](https://github.com/krewire/go/issues/351), [go#352](https://github.com/krewire/go/issues/352), [go#353](https://github.com/krewire/go/issues/353), [go#354](https://github.com/krewire/go/issues/354), [go#355](https://github.com/krewire/go/issues/355), [go#356](https://github.com/krewire/go/issues/356), [go#358](https://github.com/krewire/go/issues/358), [go#359](https://github.com/krewire/go/issues/359), [go#360](https://github.com/krewire/go/issues/360), [go#361](https://github.com/krewire/go/issues/361), [go#362](https://github.com/krewire/go/issues/362), [go#363](https://github.com/krewire/go/issues/363), [go#364](https://github.com/krewire/go/issues/364), [go#365](https://github.com/krewire/go/issues/365), [go#366](https://github.com/krewire/go/issues/366), [go#367](https://github.com/krewire/go/issues/367), [go#368](https://github.com/krewire/go/issues/368), [go#369](https://github.com/krewire/go/issues/369), [go#370](https://github.com/krewire/go/issues/370), [go#372](https://github.com/krewire/go/issues/372) | `krewire/go` (`data/*`, `data/orm`) | Driver work follows the official-driver exception (#859) |
| [go#357](https://github.com/krewire/go/issues/357), [go#371](https://github.com/krewire/go/issues/371) | `krewire/go` + `krewire/krew` | `krew migrate` / WAL tooling in `krew`; needs a linked `krewire/krew` issue |

### 2029 items naming `hub/*` packages (5 issues)

| Issue | Reference | Owner | Status |
|---|---|---|---|
| [go#760](https://github.com/krewire/go/issues/760) | "sovereign proxy mirror registry in hub/resolver", "krewire/toolchain" | `krewire/go` (`internal/devtools/toolchain`) | Needs maintainer decision: the package resolver was removed on `main` |
| [go#683](https://github.com/krewire/go/issues/683) | "HSM adapter in hub/hsm" (PKCS#11 bridge), plus `auth/identity`, `auth/middleware` | [`krewire/auth`](https://github.com/krewire/auth) (`auth/hsm`) | Decided 2026-12-22 |
| [go#686](https://github.com/krewire/go/issues/686) | "updating auth and hub platforms" | [`krewire/auth`](https://github.com/krewire/auth) (`auth/hsm`) | Decided 2026-12-22; follows #683 |
| [go#725](https://github.com/krewire/go/issues/725) | "external solver bridge adapter in hub/z3" | None | The Z3 bridge was removed; no replacement is planned |
| [go#728](https://github.com/krewire/go/issues/728) | "updating krewire and hub modules" | None | Follows #725 |

### Commerce EPIC and children (8 issues)

| Issue | Reference | Owner | Action proposed |
|---|---|---|---|
| [go#833](https://github.com/krewire/go/issues/833) | Invariant "Third-party SDKs and drivers live in `krewire/hub` as adapters"; row 10a and child `krewire/ui#13`; row 12 `krewire/ui` | `krewire/go` | Rewrite the invariant per #859; point row 10a to `ui/components` (landing pack) in `krewire/go`, where the section components and `ui/core/landing_sections_test.go` already exist; maintainer confirms whether 10a is complete |
| [go#834](https://github.com/krewire/go/issues/834), [go#838](https://github.com/krewire/go/issues/838), [go#854](https://github.com/krewire/go/issues/854) | "database implementations in `hub`" | `krewire/go` (application or narrowly scoped integration package) | Replace `hub` wording |
| [go#843](https://github.com/krewire/go/issues/843) | Depends on `krewire/ui#13` | `krewire/go` | Replace dependency with `ui/components` in `krewire/go` |
| [go#845](https://github.com/krewire/go/issues/845) | `krewire/ui` event attributes, `krewire/ui#13`, conversion adapters in `hub` | `krewire/go` (`web/`, `ui/`) | Replace references |
| [go#852](https://github.com/krewire/go/issues/852), [go#855](https://github.com/krewire/go/issues/855) | Third-party adapter "placed in `hub`" | `krewire/go` | Replace with the official-driver exception wording; #855's unofficial WhatsApp Web client is outside the exception and stays a non-goal |

Other "Krewire home" values in #833 (`krewire/commerce`, `krewire/web`, `krewire/mail`, `krewire/storage`, `krewire/book`, `krewire/templates`, `krewire/conformance`) name packages in `krewire/go`, not repositories, so they need no owner change.

### Links to `krewire/internal` decision issues (6 issues)

`internal#14` (ecosystem capability map and licensing decision) and `internal#24` (willingness-to-pay validation) are unreadable.

| Issue | Owner | Action proposed |
|---|---|---|
| [go#831](https://github.com/krewire/go/issues/831) | `krewire/go` | Carries the licensing decision and the license and repository inventory that `internal#14` used to track (decided 2026-12-22) |
| [go#829](https://github.com/krewire/go/issues/829) | `krewire/go` | Keep the `ee82e551` commit citation (historical); mark `internal#14`/`internal#24` as unavailable |
| [go#832](https://github.com/krewire/go/issues/832) | `krewire/go` | Replace `internal#14` with #831. The defect itself appears fixed: `build-release.sh` now bundles only this checkout (`-repo krewire=.`); maintainer to confirm with a nightly run |
| [krew#27](https://github.com/krewire/krew/issues/27), [krewire.com#48](https://github.com/krewire/krewire.com/issues/48), [krewire.github.io#22](https://github.com/krewire/krewire.github.io/issues/22) | same repository | Link `krewire/go#831` instead of `internal#14` |

Decided 2026-12-22: the licensing decision formerly in `internal#14` continues in [go#831](https://github.com/krewire/go/issues/831).

### `krewire/ui` in `krewire.com` CI issues (3 issues)

| Issue | Owner | Status |
|---|---|---|
| [krewire.com#34](https://github.com/krewire/krewire.com/issues/34), [krewire.com#51](https://github.com/krewire/krewire.com/issues/51), [krewire.com#52](https://github.com/krewire/krewire.com/issues/52) | `krewire/krewire.com` | The MCP gates were moved to `krewire/go` `ui/components` on the `krewire.com` `fino` branch (`549954e`, `af74458`), not yet on `main`. Issue text still names `krewire/ui` |

### Old `krewire/krewire` links (13 issues, not counted above)

[go#139](https://github.com/krewire/go/issues/139), [go#142](https://github.com/krewire/go/issues/142), [go#162](https://github.com/krewire/go/issues/162), [go#829](https://github.com/krewire/go/issues/829), [go#830](https://github.com/krewire/go/issues/830), [go#832](https://github.com/krewire/go/issues/832), [go#856](https://github.com/krewire/go/issues/856), [go#857](https://github.com/krewire/go/issues/857), [krew#27](https://github.com/krewire/krew/issues/27), [krewire.com#48](https://github.com/krewire/krewire.com/issues/48), [krewire.com#49](https://github.com/krewire/krewire.com/issues/49), [krewire.github.io#22](https://github.com/krewire/krewire.github.io/issues/22) link `github.com/krewire/krewire/{issues,blob,actions,commit}/...` meaning this repository. Replace `github.com/krewire/krewire/` with `github.com/krewire/go/` in those links. [go#859](https://github.com/krewire/go/issues/859)'s links to `krewire/krewire/issues/1` to `4` correctly mean the new framework repository and stay.

### ADR citations (about 215 open issues)

About 215 open issues cited the former `krewire/internal` ADRs. Decided 2026-12-22: those ADRs will not exist and are not recreated; the maintainer is removing the citations from the issues, and maintained documentation and code comments no longer cite them. The current contract is `internal/devtools/conformance/architecture.json` with the [Dependency Policy](../foundation/dependency-policy.md). This does not change ownership.

## Maintained documentation

| Repository | Files with references | Classification | Action |
|---|---|---|---|
| `krewire/go` | `CONTRIBUTING.md`, `docs/index.md`, `docs/modules/*` (`hub`, `index`, `orm`, `commerce`, `kiw`, `ui`, `tui`, `toolchain`, `web-runtime/ui-tui`, `platform/utilities`, `platform/testing`), `docs/tools/krew/*`, `docs/workloads/{cli,gateway,maturity-matrix}.md`, `docs/guides/{boundary-incident-runbook,workload-architecture-guide}.md`, `docs/foundation/{product-and-brand-architecture,release-and-compatibility,open-source-and-commercial-boundaries}.md`, `app/ui/docs/**`, `app/tui/docs/**`, `data/db/README.md`, `devtools/templates/new/store/README.md.tmpl`, comments in `api/commerce/{catalog,order}_store.go` and `.github/scripts/go/srcbundle/main.go` | Actionable | Fixed in this change: import paths now `pkg.krewire.com/go/{ui,tui,data,core}/...`, links now `github.com/krewire/go/tree/main/...`, ADR links marked unavailable, source bundle layout matches `build-release.sh`, a roadmap-ownership rule added to `CONTRIBUTING.md` |
| `krewire/go` | `docs/foundation/phase0/drift-baseline.md`, `docs/foundation/phase0/architecture-contract.md`, `docs/foundation/developer-value-validation.md`, `.github/scripts/sh/release-notes.sh` | Historical (dated snapshots, evidence citations, release notes) | Unchanged |
| `krewire/go` | `docs/foundation/architecture.md`, `internal/devtools/conformance/architecture.json` (ARCH-P001 remediation text), `internal/devtools/conformance/cmd/archcheck/main.go` comment | Actionable | Fixed by the architecture/dependency-policy change (#859, #161) and the ADR cleanup of 2026-12-22 |
| `krewire/go` | `ui/components/Ecosystem.kiw` (links to `github.com/krewire/ui`), `ui/editors/vscode/package.json` (`repository.url`), `ui/styles/src/tokens.css`, `ui/components/components.schema.json` and `web/server/landing/*` ("krewire/ui component", `krewire/ui#9`), `tui/core/doc.go`, `tui/term/doc.go`, `ui/core/architecture_test.go`, `tui/core/architecture_test.go` | Actionable, code | Proposed follow-up Issue in `krewire/go`: update the links and `package.json`, regenerate `page.schema.json` from `web/server/landing/schema.go`, and change the banned import prefixes in the architecture tests to `pkg.krewire.com/go/...` |
| `krewire/krew` | `CONTRIBUTING.md`, `docs/architecture.md`, `docs/modules/core.md` | Actionable | Fixed |
| `krewire/krew` | `core/commands/add.go` help text and `package_cmd_test.go` (`krew add github.com/krewire/ui`, `go:github.com/krewire/ui`) | Actionable, code | Proposed follow-up Issue in `krewire/krew`: resolve `@krewire/ui` to `pkg.krewire.com/go/ui` |
| `krewire/krewire` | `content/{en,id}/docs/` (`02-getting-started/07-dsl`, `08-mcp-server`, `03-workloads/02-cli`, `05-web-ui/04-ui`, `05-tui`, `06-ui/*`, `09-cli-reference/01-commands`, `10-guides/06-ai-native-engineering`, `07-community-ecosystem`), `llms.txt` | Actionable | Fixed in the sources. The committed `.krewire/build/` HTML must be rebuilt by maintainers |
| `krewire/krewire` | `content/{en,id}/docs/11-architecture/*` (`02-ecosystem-dag`: `krewire/services`, `ui`, `tui`, `hub`; `03-scope-levels`; `04-data-flow`) | Actionable | Left to the concurrent framework policy change; not edited here |
| `krewire/krewire.com` | `docs/modules/mcp.md`, `docs/modules/todo-app.md`, `docs/claims/register.json` (C-KIW-STDLIB evidence), `layouts/Landing.kiw` footer, `lang/{en,id}/playground.json`, `pages/ui/playground.kiw` | Actionable | Fixed (on top of `fino`) |
| `krewire/krewire.com` | `mcp/mcp/ecosystem.json` (`hub`, `tui`, `ui`, `internal` entries; `vault` in a test fixture), `mcp/mcp/*.go` comments, `scripts/py/gen-ui-previews.py` | Actionable, data | Proposed follow-up Issue in `krewire/krewire.com`: regenerate `ecosystem.json` from `scripts/py/ecosystem-inventory.py`. Layers and roles for the new repositories need a maintainer decision |
| `krewire/krewire.github.io` | `README.md`, `docs/architecture.md`, `docs/ai-contributions.md`, `layouts/Landing.kiw`, `public/registry/ecosystem.json` (`test`, `ui`, `tui`) | Actionable | Fixed |
| `krewire/cloud` | `docs/modules/{index,controlplane,gateway}.md`, `docs/agent-runtime-sandbox.md` | Actionable | Fixed |
| `krewire/auth` | `CONTRIBUTING.md`, `docs/modules/{server,web,webauth}.md` | Actionable | Fixed |
| `krewire/dash` | `docs/architecture.md` (UI, ADR relative link to `../../internal`, sibling checkouts), `docs/getting-started.md` (cloned `krewire/services/auth`) | Actionable | Fixed |
| `krewire/dash` | `docs/modules/{api,authz,conformance}.md`, `docs/architecture.md` §3.1 graph (`github.com/krewire/services/auth`, `github.com/krewire/krewire/sec`) | Actionable | Proposed follow-up Issue in `krewire/dash`: reconcile the module graph and allowlist docs with `go.mod` and `conformance/boundary_test.go`. A dated note was added to §3.1 |

## Maintainer decisions (2026-12-22)

1. Removed repositories and features (`internal`, `hub`, `ui`, `tui`, `services`, the Tailwind, Svelte and Vue plugins, the Z3 bridge, and the like) need no further consideration. No replacement is planned, and documentation does not route work to them.
2. The former `krewire/internal` ADRs (numbers 001 to 007) will not exist and are not recreated. References are removed from maintained documentation and code comments; historical records (release notes, changelogs, phase-0 evidence baselines) keep their wording.
3. The licensing decision formerly tracked in `internal#14` continues in [go#831](https://github.com/krewire/go/issues/831).
4. The HSM adapter ([go#683](https://github.com/krewire/go/issues/683), [go#686](https://github.com/krewire/go/issues/686)) belongs to [`krewire/auth`](https://github.com/krewire/auth) as `auth/hsm`.
5. The SQLite, MySQL, and PostgreSQL/pgx drivers are allowed as official drivers, scoped to `pkg.krewire.com/go/data/*` (DRV-001 to DRV-003 approved; see the [Dependency Audit](../foundation/dependency-audit.md)).
6. GitHub Issues: the 161 open issues that pointed to removed repositories, plus [go#843](https://github.com/krewire/go/issues/843), were updated; [krewire/krewire#4](https://github.com/krewire/krewire/issues/4) was closed as a duplicate of [#3](https://github.com/krewire/krewire/issues/3); the ADR citations in about 215 `krewire/go` issues are being removed and aligned with decision 5.
7. The 12 companion issues in `krewire/krew` (the "needs a linked `krewire/krew` issue" notes above) are postponed.

Still open:

1. [go#411](https://github.com/krewire/go/issues/411): AI component generator in `krewire/agent` or `krewire/go`.
2. Row 10a of [go#833](https://github.com/krewire/go/issues/833) (`krewire/ui#13`): confirm whether the landing section components in `ui/components` complete it.
3. Layers and roles for the repositories missing from `krewire.com`'s `mcp/mcp/ecosystem.json`.

## Issue updates

The maintainer applied the issue updates on 2026-12-22.
