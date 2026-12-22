# Package resolution and plugins (formerly `hub`)

The former `github.com/krewire/hub` repository is no longer part of the
Krewire organization. Its code was absorbed into this repository:

| Former path | Current package |
|---|---|
| `hub/resolver` | [`pkg.krewire.com/go/devtools/resolver`](../../devtools/resolver) |
| `hub/plugin` | [`pkg.krewire.com/go/core/plugin`](../../core/plugin) |
| `hub/sqlite`, `hub/postgres`, `hub/mysql`, `hub/redis`, `hub/db` | `pkg.krewire.com/go/data/{sqlite,postgres,mysql,redis,db}` (see [`orm.md`](./orm.md), [`redis.md`](./redis.md)) |

## Purpose

Package resolution, semantic version constraint solving, and the opt-in plugin
registry used by `krew add` and `krew remove`.

- **`devtools/resolver`**: resolves Go module paths, remote git URLs, and npm
  package specs (`@latest`, `@v0.2.0`). `DefaultChain()` cascades
  `PluginResolver` → `GoResolver` → `NpmResolver`; `ParseSpec` parses and
  validates a package specification.
- **`core/plugin`**: lifecycle interface and registry for opt-in framework
  plugins (`Register`, `Find`, `FindInstaller`, `FindByVersion`). Names and
  aliases are matched case-insensitively; the npm name `tailwindcss` maps to a
  registered `tailwind` plugin.

## Example

```go
package main

import (
	"fmt"

	"pkg.krewire.com/go/core/plugin"
	"pkg.krewire.com/go/devtools/resolver"
)

func main() {
	spec, err := resolver.ParseSpec("svelte@latest")
	if err != nil {
		panic(err)
	}
	fmt.Println(spec.String())

	if p := plugin.Find("svelte"); p != nil {
		fmt.Printf("plugin found: %s\n", p.Name())
	}
}
```

## Design boundary

The registry ships no framework compilers. Concrete Tailwind, Svelte, and Vue
plugins that lived in the former `hub` repository are not part of the current
workspace; where such a plugin should live is an open maintainer decision
recorded in [Repository ownership of roadmap work](../roadmap/repository-ownership.md).
Third-party dependencies follow the dependency policy: the standard library,
first-party Krewire libraries, and verified official drivers kept in a narrowly
scoped integration package with a recorded exception (#859).
