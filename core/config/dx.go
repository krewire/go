package config

import (
	"os"
	"strconv"
	"strings"
	"time"
)

// OverrideEnv applies environment variable overrides to dst using os.LookupEnv.
func OverrideEnv(dst any, opts ...Option) error {
	return Override(dst, os.LookupEnv, opts...)
}

// LoadAs loads configuration from path into a new T value and applies
// environment overrides via os.LookupEnv.
func LoadAs[T any](path string, opts ...Option) (T, error) {
	var cfg T
	if err := Load(path, &cfg); err != nil {
		return cfg, err
	}
	if err := OverrideEnv(&cfg, opts...); err != nil {
		return cfg, err
	}
	return cfg, nil
}

// GetInt returns the integer value for key, or fallback when absent or invalid.
func (v Vars) GetInt(key string, fallback int) int {
	raw, ok := v[key]
	if !ok || strings.TrimSpace(raw) == "" {
		return fallback
	}
	n, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil {
		return fallback
	}
	return n
}

// GetBool returns the boolean value for key, or fallback when absent or invalid.
func (v Vars) GetBool(key string, fallback bool) bool {
	raw, ok := v[key]
	if !ok || strings.TrimSpace(raw) == "" {
		return fallback
	}
	b, err := strconv.ParseBool(strings.TrimSpace(raw))
	if err != nil {
		return fallback
	}
	return b
}

// GetDuration returns the time.Duration value for key, or fallback when absent or invalid.
func (v Vars) GetDuration(key string, fallback time.Duration) time.Duration {
	raw, ok := v[key]
	if !ok || strings.TrimSpace(raw) == "" {
		return fallback
	}
	d, err := time.ParseDuration(strings.TrimSpace(raw))
	if err != nil {
		return fallback
	}
	return d
}
