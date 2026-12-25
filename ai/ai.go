// Package ai provides a unified entry point for Krewire AI message and tool
// primitives.
package ai

import aicore "pkg.krewire.com/go/ai/core"

// Messages & tools.
type (
	Role     = aicore.Role
	Message  = aicore.Message
	ToolCall = aicore.ToolCall
	Tool     = aicore.Tool
)

var (
	SystemMessage    = aicore.SystemMessage
	UserMessage      = aicore.UserMessage
	AssistantMessage = aicore.AssistantMessage
	ToolMessage      = aicore.ToolMessage
)
