package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"time"
)

const (
	// LatestProtocolVersion is the MCP Streamable HTTP specification revision.
	LatestProtocolVersion = "2025-03-26"
	// LegacyProtocolVersion is the MCP 2024-11-05 specification revision.
	LegacyProtocolVersion = "2024-11-05"

	JSONRPCVersion = "2.0"

	CodeParseError     = -32700
	CodeInvalidRequest = -32600
	CodeMethodNotFound = -32601
	CodeInvalidParams  = -32602
	CodeInternalError  = -32603
	CodeUnauthorized   = -32001
	CodeForbidden      = -32003

	MaxStdioLineBytes   = 16 << 20
	MaxBatchSize        = 100
	maxInMemorySessions = 10000
	inMemorySessionTTL  = 24 * time.Hour
)

var (
	ErrUnauthorized = errors.New("mcp: unauthorized")
	ErrForbidden    = errors.New("mcp: forbidden by SMART scope or patient compartment")
	ErrInvalidParam = errors.New("mcp: invalid parameters")
)

// ContentBlock represents an MCP text or embedded resource content block.
type ContentBlock struct {
	Type     string           `json:"type"`
	Text     string           `json:"text,omitempty"`
	Resource *ResourceContent `json:"resource,omitempty"`
}

// ToolAnnotations provides MCP 2025-03-26 behavioral hints for AI agents.
type ToolAnnotations struct {
	Title           string `json:"title,omitempty"`
	ReadOnlyHint    bool   `json:"readOnlyHint"`
	DestructiveHint bool   `json:"destructiveHint"`
	IdempotentHint  bool   `json:"idempotentHint"`
	OpenWorldHint   bool   `json:"openWorldHint"`
}

// ToolDefinition describes an exposed clinical FHIR R4 MCP tool.
type ToolDefinition struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	InputSchema map[string]any  `json:"inputSchema"`
	Annotations ToolAnnotations `json:"annotations"`
}

// ToolCallResult represents the result of a tools/call invocation.
type ToolCallResult struct {
	Content           []ContentBlock `json:"content"`
	StructuredContent any            `json:"structuredContent,omitempty"`
	IsError           bool           `json:"isError,omitempty"`
	HTTPStatus        int            `json:"-"`
}

// ResourceDefinition describes a static MCP resource entry.
type ResourceDefinition struct {
	URI         string `json:"uri"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	MimeType    string `json:"mimeType,omitempty"`
}

// ResourceTemplate describes an RFC 6570 URI template exposed by resources/templates/list.
type ResourceTemplate struct {
	URITemplate string `json:"uriTemplate"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	MimeType    string `json:"mimeType,omitempty"`
}

// ResourceContent represents a concrete resource payload returned by resources/read.
type ResourceContent struct {
	URI      string `json:"uri"`
	MimeType string `json:"mimeType,omitempty"`
	Text     string `json:"text,omitempty"`
}

// PromptArgument describes an argument accepted by an MCP prompt.
type PromptArgument struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Required    bool   `json:"required,omitempty"`
}

// PromptDefinition describes an exposed clinical MCP prompt template.
type PromptDefinition struct {
	Name        string           `json:"name"`
	Description string           `json:"description,omitempty"`
	Arguments   []PromptArgument `json:"arguments,omitempty"`
}

// PromptMessage represents a message in a resolved MCP prompt.
type PromptMessage struct {
	Role    string       `json:"role"`
	Content ContentBlock `json:"content"`
}

// GetPromptResult is returned by prompts/get.
type GetPromptResult struct {
	Description string          `json:"description,omitempty"`
	Messages    []PromptMessage `json:"messages"`
}

// ClinicalBackend abstracts SMART-authorized clinical FHIR execution from MCP wire framing.
type ClinicalBackend interface {
	CallTool(ctx context.Context, tenant string, toolName string, args map[string]any) (*ToolCallResult, error)
	ReadResource(ctx context.Context, tenant string, uri string) ([]ResourceContent, error)
	GetPrompt(ctx context.Context, tenant string, name string, args map[string]string) (*GetPromptResult, error)
}

// RPCRequest is a JSON-RPC 2.0 request or notification envelope.
type RPCRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

// RPCError is a JSON-RPC 2.0 error object.
type RPCError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    any    `json:"data,omitempty"`
}

// RPCResponse is a JSON-RPC 2.0 response envelope.
type RPCResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *RPCError       `json:"error,omitempty"`
}

// SessionStore is an optional persistence hook allowing stateless multi-replica clusters
// to share MCP Streamable HTTP session IDs without importing database drivers.
type SessionStore interface {
	SaveSession(ctx context.Context, sessionID string) error
	HasSession(ctx context.Context, sessionID string) (bool, error)
	DeleteSession(ctx context.Context, sessionID string) (bool, error)
}
