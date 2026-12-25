# `pkg.krewire.com/go/infra`

Universal declarative infrastructure and deployment primitives:

- `provider`, `providers/{localfile,memory}` — resource provider interfaces and built-in drivers.
- `schema`, `contract`, `state`, `store` — declarative resource schemas, plan/apply state, and state stores.
- `engine` — plan, apply, drift detection, and policy enforcement.
- `deploy` — deployment targets (`binary`, `systemd`, `gh_pages`, `infra`).
- `conformance` — provider contract conformance suite.
