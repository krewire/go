# Krewire Go Libraries Dependency Audit

> Dependency classification and official-driver exception registry for `pkg.krewire.com/go/*` (tracked with [krewire/go#859](https://github.com/krewire/go/issues/859)).

## 1. Verified Official-Driver Exceptions

| Module / Adapter Package | Driver Module | Integration Target | Canonical Upstream Owner | License | Status | Review Date |
| :--- | :--- | :--- | :--- | :--- | :--- | :--- |
| `data/mysql` | `github.com/go-sql-driver/mysql` | MySQL (`database/sql`) | Go-MySQL-Driver | MPL-2.0 | Approved | 2027-03-31 |
| `data/postgres` | `github.com/jackc/pgx/v5/stdlib` | PostgreSQL (`database/sql`) | Jack Christensen (`jackc`) | MIT | Approved | 2027-03-31 |
| `data/sqlite` | `modernc.org/sqlite` | Pure-Go SQLite (`database/sql`) | Modernc | BSD-3-Clause | Approved | 2027-03-31 |

## 2. Third-Party Packages Pending Remediation (`krewire/go#859`)

The following non-driver third-party imports remain in `go/` and are tracked for removal or replacement with Go standard library implementations under [krewire/go#859](https://github.com/krewire/go/issues/859):

| Package | Imported Third-Party Module | Classification | Remediation |
| :--- | :--- | :--- | :--- |
| `devtools/toolchain/projctx`, `web/assets`, `web/docs`, `web/i18n`, `web/server/ssg` | `gopkg.in/yaml.v3` | Third-party utility (`ARCH-P001`) | Replace with stdlib/internal YAML or JSON/TOML parser |
| `testing`, `testing/browser`, `web/markdown`, `web/server/ssg` | `golang.org/x/net/html` | Extended non-stdlib (`ARCH-P001`) | Replace or isolate per `go#859` |
| `web/server/ssg` | `github.com/tdewolff/minify/v2`, `github.com/disintegration/imaging`, `github.com/chai2010/webp` | Third-party utilities (`ARCH-P001`) | Replace or move out of governed library scope |
| `cloud/gateway` | `golang.org/x/crypto/acme/autocert` | Extended non-stdlib (`ARCH-P001`) | Review/replace per `go#859` |
| `cloud/supervisor` | `golang.org/x/sys/unix` | Extended non-stdlib (`ARCH-P001`) | Review/isolate per `go#859` |

## 3. Layer & Cycle Audit Baseline

Running `pkg.krewire.com/go/devtools/conformance/archcheck` across all 17 modules in `go.work` reports:
- **0 peer-product imports** (`ARCH-L002`)
- **0 production-only cycles** (`ARCH-L003`)
- **Pending upward imports (`ARCH-L001`)**: `core/app` (`cloud/{runner,service,storage,worker}`, `web/{i18n,server}`) and `core/resolver` (`web/{svelte,tailwind,vue}`), tracked for layer realignment.
- **Pending test-closed cycles (`ARCH-L006`)**: `data/orm` tests importing driver/backend subpackages (`data/{mysql,postgres,sqlite}`, `data/orm/{elasticsearch,mongodb}`), `app` ↔ `app/testkit`, `api/commerce` ↔ `commercetest`, `api/commerce/whatsapp` ↔ `cloudapi`, `cloud/infra/providers/memory` ↔ `conformance`/`engine`, `devtools/toolchain/{conformance,fakeengine}` ↔ `adapter`, `security/auth/state` ↔ `statetest`, `ui/components` ↔ `internal/analyze`.
