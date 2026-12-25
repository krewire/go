// Package ai provides a unified entry point for Krewire AI: message/tool
// primitives and autonomous agents.
package ai

import (
	"pkg.krewire.com/go/ai/agent"
	aicore "pkg.krewire.com/go/ai/core"
)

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

// Agent runtime.
type (
	Agent           = agent.Agent
	AgentOption     = agent.Option
	Response        = agent.Response
	EventType       = agent.EventType
	Event           = agent.Event
	EventHandler    = agent.EventHandler
	Approver        = agent.Approver
	SecurityProfile = agent.SecurityProfile
)

var NewAgent = agent.New
