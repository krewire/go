// Package core provides a unified entry point for Krewire's core foundations:
// environment detection & app secrets, structured logging, and rich errors.
// Subpackages remain available for backward compatibility.
package core

import (
	"pkg.krewire.com/go/core/env"
	errors "pkg.krewire.com/go/core/errors"
	"pkg.krewire.com/go/core/log"
	"pkg.krewire.com/go/core/service"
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

// Structured errors.
type ErrorAttr = errors.Attr

var (
	WithErrorAttrs = errors.WithAttrs
	ErrorAttrsOf   = errors.AttrsOf
	WithErrorHint  = errors.WithHint
	ErrorHintOf    = errors.HintOf
	FormatErrTree  = errors.FormatTree
)

// Service provider contracts.
type (
	ServiceRegistry = service.Registry
	ServiceProvider = service.Provider
	ServiceStarter  = service.Starter
	ServiceStopper  = service.Stopper
)
