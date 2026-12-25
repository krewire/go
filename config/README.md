# `pkg.krewire.com/go/config`

Typed configuration loader for Krewire applications (`Load`, `LoadAs`, `LoadOrDefault`, `Override`, `OverrideEnv`, `Vars`, `.env` parsing).

## Standard Convention (`app/config/*.go`)

Define application configuration as typed Go structs under `app/config/*.go` rather than duplicating settings inside `docker-compose.yaml` or shell scripts:

```go
package config

import "pkg.krewire.com/go/config"

type App struct {
	Port int    `yaml:"port" env:"PORT"`
	Mode string `yaml:"mode" env:"APP_MODE"`
}

func Load() App {
	cfg := App{Port: 8080, Mode: "all"}
	_ = config.LoadOrDefault("config.yaml", &cfg)
	_ = config.OverrideEnv(&cfg)
	return cfg
}
```

Precedence: **struct defaults < YAML file < environment variables (secrets / deployment overrides)**.
