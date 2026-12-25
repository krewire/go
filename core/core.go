// Package core provides a unified entry point for Krewire's core foundations:
// environment detection & app secrets, structured logging, config loading, and
// rich errors. Subpackages remain available for backward compatibility.
package core

import (
	"pkg.krewire.com/go/core/config"
	"pkg.krewire.com/go/core/env"
	errors "pkg.krewire.com/go/core/errors"
	"pkg.krewire.com/go/core/fs"
	"pkg.krewire.com/go/core/log"
)

// Environment & secrets.
type (
	Env         = env.Env
	URLResolver = env.URLResolver
)

var (
	Envs            = env.Envs
	ParseEnv        = env.ParseEnv
	AppKey          = env.AppKey
	RequireAppKey   = env.RequireAppKey
	DecodeAppKey    = env.DecodeAppKey
	DeriveAppSecret = env.DeriveAppSecret
	AppFingerprint  = env.AppFingerprint
)

// Structured logging & correlation.
var (
	SetupLog        = log.Setup
	InstallLog      = log.Install
	WithCorrelation = log.WithCorrelation
	CorrelationFrom = log.CorrelationFrom
	WithLogContext  = log.WithContext
	LogError        = log.LogError
)

// Configuration loading.
type ConfigOption = config.Option

var (
	WithConfigPrefix    = config.WithPrefix
	LoadConfig          = config.Load
	LoadConfigOrDefault = config.LoadOrDefault
	OverrideConfig      = config.Override
)

// Structured errors.
type ErrorAttr = errors.Attr

var (
	WithErrorAttrs = errors.WithAttrs
	ErrorAttrsOf   = errors.AttrsOf
	WithErrorHint  = errors.WithHint
	ErrorHintOf    = errors.HintOf
	FormatErrTree  = errors.FormatTree
)

// Filesystem abstraction.
type (
	FileSystem = fs.FileSystem
	OSFS       = fs.OS
	MemoryFS   = fs.Memory
)

var (
	NewMemoryFS = fs.NewMemory
	CleanPath   = fs.Clean
)
