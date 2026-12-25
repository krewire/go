package config

import (
	"testing"
	"time"
)

func TestConfigLoadAsAndTypedVars(t *testing.T) {
	type appCfg struct {
		Port int    `json:"port"`
		Name string `json:"name"`
	}

	t.Setenv("KREWIRE_NAME", "krewire-dx")
	cfg, err := LoadAs[appCfg]("nonexistent-config.json", WithPrefix("KREWIRE"))
	if err != nil {
		t.Fatalf("LoadAs: %v", err)
	}
	if cfg.Name != "krewire-dx" {
		t.Fatalf("Name = %q, want krewire-dx", cfg.Name)
	}

	vars := Vars{
		"PORT":    "8080",
		"DEBUG":   "true",
		"TIMEOUT": "5s",
		"BAD_INT": "abc",
	}
	if got := vars.GetInt("PORT", 3000); got != 8080 {
		t.Fatalf("GetInt(PORT) = %d", got)
	}
	if got := vars.GetInt("BAD_INT", 3000); got != 3000 {
		t.Fatalf("GetInt(BAD_INT) = %d", got)
	}
	if !vars.GetBool("DEBUG", false) {
		t.Fatal("GetBool(DEBUG) should be true")
	}
	if got := vars.GetDuration("TIMEOUT", time.Second); got != 5*time.Second {
		t.Fatalf("GetDuration = %v", got)
	}
}
