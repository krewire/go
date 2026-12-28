// Package mcpclient is a policy-governed Model Context Protocol (MCP) client
// that lets a Krewire agent discover and call tools on explicitly configured
// external MCP servers. It is minimal-dependency and opt-in: nothing connects unless
// a server is listed and enabled in the configuration, and the configuration
// is frozen when the Manager is created, so an agent cannot add servers,
// change credentials, or widen permissions during a run.
//
// Supported: stdio and Streamable HTTP (JSON and SSE responses) transports,
// protocol version negotiation, tools/list with pagination,
// notifications/tools/list_changed, and tools/call. Not supported (requests
// are rejected, never silently degraded): the deprecated HTTP+SSE transport
// of protocol 2024-11-05, resources, prompts, sampling, and elicitation. See
// docs/modules/mcpclient.md for the compatibility matrix.
package mcpclient

import (
	"errors"
	"fmt"
)

// Code classifies a failure. Codes are stable; match them with errors.As.
type Code string

const (
	CodeConfig             Code = "config"              // invalid or unsafe configuration
	CodeTransport          Code = "transport"           // spawn, connect, read/write, or disconnect failure
	CodeProtocol           Code = "protocol"            // malformed or unexpected JSON-RPC traffic
	CodeTimeout            Code = "timeout"             // deadline exceeded
	CodeCanceled           Code = "canceled"            // caller canceled
	CodeServer             Code = "server_error"        // JSON-RPC error returned by the server
	CodeUnsupportedVersion Code = "unsupported_version" // no common protocol version
	CodeCapability         Code = "capability"          // server lacks a required capability
	CodeSchema             Code = "schema"              // tool definition failed validation
	CodeUnknownTool        Code = "unknown_tool"        // not discovered or not exposed
	CodeDenied             Code = "policy_denied"       // blocked by the allowlist or policy
	CodeApprovalRequired   Code = "approval_required"   // sensitive call without approval
	CodeCollision          Code = "name_collision"      // namespaced name clashes
	CodeLimit              Code = "limit_exceeded"      // response size or concurrency limit
	CodeClosed             Code = "closed"              // client or manager closed
)

// Error is the typed error returned by every exported operation.
type Error struct {
	Code   Code
	Server string
	Tool   string
	RPC    int // JSON-RPC error code for CodeServer
	Msg    string
	Err    error
}

func (e *Error) Error() string {
	s := "mcp"
	if e.Server != "" {
		s += " " + e.Server
	}
	if e.Tool != "" {
		s += "/" + e.Tool
	}
	s += ": " + string(e.Code)
	if e.Msg != "" {
		s += ": " + e.Msg
	}
	if e.Err != nil {
		s += ": " + e.Err.Error()
	}
	return s
}

func (e *Error) Unwrap() error { return e.Err }

// Is matches another *Error by code, so errors.Is(err, &Error{Code: c}) works.
func (e *Error) Is(target error) bool {
	var t *Error
	return errors.As(target, &t) && t.Code == e.Code && t.Server == "" && t.Tool == ""
}

func errf(code Code, server, format string, args ...any) *Error {
	return &Error{Code: code, Server: server, Msg: fmt.Sprintf(format, args...)}
}

// CodeOf returns the Code of err, or "" when err is not an *Error.
func CodeOf(err error) Code {
	var e *Error
	if errors.As(err, &e) {
		return e.Code
	}
	return ""
}
