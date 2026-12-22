// Package mcp implements a pure-Go Model Context Protocol (MCP 2025-03-26 / 2024-11-05)
// JSON-RPC 2.0 server supporting both Streamable HTTP (POST/GET/DELETE with SSE)
// and newline-delimited stdio transports over a pluggable clinical FHIR backend.
package mcp

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
)

// Server implements a transport-agnostic MCP JSON-RPC 2.0 server.
type Server struct {
	name         string
	version      string
	backend      ClinicalBackend
	sessionStore SessionStore

	mu       sync.RWMutex
	sessions map[string]time.Time
}

// NewServer creates a new MCP Server backed by backend.
func NewServer(name, version string, backend ClinicalBackend) *Server {
	if strings.TrimSpace(name) == "" {
		name = "flint-fhir-mcp"
	}
	if strings.TrimSpace(version) == "" {
		version = "0.7.0"
	}
	return &Server{
		name:     name,
		version:  version,
		backend:  backend,
		sessions: make(map[string]time.Time),
	}
}

// SetSessionStore configures an optional cluster-shared SessionStore for Mcp-Session-Id state.
func (s *Server) SetSessionStore(st SessionStore) {
	s.mu.Lock()
	s.sessionStore = st
	s.mu.Unlock()
}

func (s *Server) getSessionStore() SessionStore {
	s.mu.RLock()
	st := s.sessionStore
	s.mu.RUnlock()
	return st
}

func (s *Server) evictSessionsLocked(now time.Time) {
	var oldestID string
	var oldestTime time.Time
	for id, ts := range s.sessions {
		if now.Sub(ts) > inMemorySessionTTL {
			delete(s.sessions, id)
			continue
		}
		if oldestID == "" || ts.Before(oldestTime) {
			oldestID = id
			oldestTime = ts
		}
	}
	if len(s.sessions) >= maxInMemorySessions && oldestID != "" {
		delete(s.sessions, oldestID)
	}
}

func (s *Server) newSessionID(ctx context.Context) string {
	var buf [16]byte
	_, _ = rand.Read(buf[:])
	id := hex.EncodeToString(buf[:])
	if st := s.getSessionStore(); st != nil {
		_ = st.SaveSession(ctx, id)
		return id
	}
	now := time.Now().UTC()
	s.mu.Lock()
	if len(s.sessions) >= maxInMemorySessions {
		s.evictSessionsLocked(now)
	}
	s.sessions[id] = now
	s.mu.Unlock()
	return id
}

func (s *Server) hasSession(ctx context.Context, id string) bool {
	if st := s.getSessionStore(); st != nil {
		ok, err := st.HasSession(ctx, id)
		return err == nil && ok
	}
	s.mu.RLock()
	ts, ok := s.sessions[id]
	s.mu.RUnlock()
	if !ok {
		return false
	}
	if time.Since(ts) > inMemorySessionTTL {
		s.mu.Lock()
		if curTS, stillThere := s.sessions[id]; stillThere && time.Since(curTS) > inMemorySessionTTL {
			delete(s.sessions, id)
		}
		s.mu.Unlock()
		return false
	}
	return true
}

func (s *Server) deleteSession(ctx context.Context, id string) bool {
	if st := s.getSessionStore(); st != nil {
		ok, err := st.DeleteSession(ctx, id)
		return err == nil && ok
	}
	s.mu.Lock()
	_, existed := s.sessions[id]
	delete(s.sessions, id)
	s.mu.Unlock()
	return existed
}

func isNotificationID(raw json.RawMessage) bool {
	trimmed := bytes.TrimSpace(raw)
	return len(trimmed) == 0
}

func nullID() json.RawMessage {
	return json.RawMessage("null")
}

// HandlePayload processes a single or batch JSON-RPC 2.0 payload.
func (s *Server) HandlePayload(ctx context.Context, tenant string, body []byte) (respJSON []byte, isNotification bool, newSessionID string, err error) {
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) == 0 {
		resp, _ := json.Marshal(RPCResponse{
			JSONRPC: JSONRPCVersion,
			ID:      nullID(),
			Error:   &RPCError{Code: CodeInvalidRequest, Message: "empty JSON-RPC request body"},
		})
		return resp, false, "", nil
	}

	if trimmed[0] == '[' {
		var batch []json.RawMessage
		if err := json.Unmarshal(trimmed, &batch); err != nil {
			resp, _ := json.Marshal(RPCResponse{
				JSONRPC: JSONRPCVersion,
				ID:      nullID(),
				Error:   &RPCError{Code: CodeParseError, Message: "invalid JSON batch: " + err.Error()},
			})
			return resp, false, "", nil
		}
		if len(batch) == 0 {
			resp, _ := json.Marshal(RPCResponse{
				JSONRPC: JSONRPCVersion,
				ID:      nullID(),
				Error:   &RPCError{Code: CodeInvalidRequest, Message: "empty JSON-RPC batch array"},
			})
			return resp, false, "", nil
		}
		if len(batch) > MaxBatchSize {
			resp, _ := json.Marshal(RPCResponse{
				JSONRPC: JSONRPCVersion,
				ID:      nullID(),
				Error:   &RPCError{Code: CodeInvalidRequest, Message: fmt.Sprintf("JSON-RPC batch size %d exceeds maximum of %d requests", len(batch), MaxBatchSize)},
			})
			return resp, false, "", nil
		}
		responses := make([]RPCResponse, 0, len(batch))
		var issuedSession string
		for _, item := range batch {
			rObj, notif, sid := s.dispatchSingleRaw(ctx, tenant, item)
			if sid != "" && issuedSession == "" {
				issuedSession = sid
			}
			if !notif && rObj != nil {
				responses = append(responses, *rObj)
			}
		}
		if len(responses) == 0 {
			return nil, true, issuedSession, nil
		}
		out, mErr := json.Marshal(responses)
		return out, false, issuedSession, mErr
	}

	rObj, notif, sid := s.dispatchSingleRaw(ctx, tenant, trimmed)
	if notif || rObj == nil {
		return nil, true, sid, nil
	}
	out, mErr := json.Marshal(rObj)
	return out, false, sid, mErr
}

func (s *Server) dispatchSingleRaw(ctx context.Context, tenant string, raw []byte) (*RPCResponse, bool, string) {
	var req RPCRequest
	if err := json.Unmarshal(raw, &req); err != nil {
		return &RPCResponse{
			JSONRPC: JSONRPCVersion,
			ID:      nullID(),
			Error:   &RPCError{Code: CodeParseError, Message: "parse error: " + err.Error()},
		}, false, ""
	}
	if req.JSONRPC != JSONRPCVersion || strings.TrimSpace(req.Method) == "" {
		id := req.ID
		if len(bytes.TrimSpace(id)) == 0 {
			id = nullID()
		}
		return &RPCResponse{
			JSONRPC: JSONRPCVersion,
			ID:      id,
			Error:   &RPCError{Code: CodeInvalidRequest, Message: "invalid JSON-RPC 2.0 request"},
		}, false, ""
	}

	if isNotificationID(req.ID) || strings.HasPrefix(req.Method, "notifications/") {
		return nil, true, ""
	}

	res, rpcErr, sid := s.executeMethod(ctx, tenant, req.Method, req.Params)
	if rpcErr != nil {
		return &RPCResponse{
			JSONRPC: JSONRPCVersion,
			ID:      req.ID,
			Error:   rpcErr,
		}, false, sid
	}
	return &RPCResponse{
		JSONRPC: JSONRPCVersion,
		ID:      req.ID,
		Result:  res,
	}, false, sid
}

func mapBackendError(err error) *RPCError {
	switch {
	case errors.Is(err, ErrUnauthorized):
		return &RPCError{Code: CodeUnauthorized, Message: err.Error()}
	case errors.Is(err, ErrForbidden):
		return &RPCError{Code: CodeForbidden, Message: err.Error()}
	case errors.Is(err, ErrInvalidParam):
		return &RPCError{Code: CodeInvalidParams, Message: err.Error()}
	default:
		return &RPCError{Code: CodeInternalError, Message: err.Error()}
	}
}

func (s *Server) executeMethod(ctx context.Context, tenant string, method string, rawParams json.RawMessage) (any, *RPCError, string) {
	switch method {
	case "initialize":
		var p struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		if len(bytes.TrimSpace(rawParams)) > 0 {
			if err := json.Unmarshal(rawParams, &p); err != nil {
				return nil, &RPCError{Code: CodeInvalidParams, Message: "invalid initialize params: " + err.Error()}, ""
			}
		}
		negVer := LatestProtocolVersion
		if p.ProtocolVersion == LegacyProtocolVersion {
			negVer = LegacyProtocolVersion
		}
		sid := s.newSessionID(ctx)
		return map[string]any{
			"protocolVersion": negVer,
			"capabilities": map[string]any{
				"tools":     map[string]any{"listChanged": false},
				"resources": map[string]any{"subscribe": false, "listChanged": false},
				"prompts":   map[string]any{"listChanged": false},
			},
			"serverInfo": map[string]any{
				"name":    s.name,
				"version": s.version,
			},
			"instructions": "SMART-on-FHIR v2 authorized clinical R4 Model Context Protocol server. All tools and resources enforce the caller's SMART scopes, patient compartment, and AuditEvent trail.",
		}, nil, sid

	case "ping":
		return map[string]any{}, nil, ""

	case "tools/list":
		return map[string]any{
			"tools": BuiltinTools(),
		}, nil, ""

	case "tools/call":
		if s.backend == nil {
			return nil, &RPCError{Code: CodeInternalError, Message: "clinical backend not configured"}, ""
		}
		var p struct {
			Name      string         `json:"name"`
			Arguments map[string]any `json:"arguments"`
		}
		if err := json.Unmarshal(rawParams, &p); err != nil || strings.TrimSpace(p.Name) == "" {
			return nil, &RPCError{Code: CodeInvalidParams, Message: "tools/call requires tool 'name'"}, ""
		}
		if p.Arguments == nil {
			p.Arguments = map[string]any{}
		}
		known := false
		for _, td := range BuiltinTools() {
			if td.Name == p.Name {
				known = true
				break
			}
		}
		if !known {
			return nil, &RPCError{Code: CodeInvalidParams, Message: fmt.Sprintf("unknown MCP tool %q", p.Name)}, ""
		}
		callRes, err := s.backend.CallTool(ctx, tenant, p.Name, p.Arguments)
		if err != nil {
			return nil, mapBackendError(err), ""
		}
		return callRes, nil, ""

	case "resources/list":
		return map[string]any{
			"resources": BuiltinResources(tenant),
		}, nil, ""

	case "resources/templates/list":
		return map[string]any{
			"resourceTemplates": BuiltinResourceTemplates(),
		}, nil, ""

	case "resources/read":
		if s.backend == nil {
			return nil, &RPCError{Code: CodeInternalError, Message: "clinical backend not configured"}, ""
		}
		var p struct {
			URI string `json:"uri"`
		}
		if err := json.Unmarshal(rawParams, &p); err != nil || strings.TrimSpace(p.URI) == "" {
			return nil, &RPCError{Code: CodeInvalidParams, Message: "resources/read requires 'uri'"}, ""
		}
		contents, err := s.backend.ReadResource(ctx, tenant, strings.TrimSpace(p.URI))
		if err != nil {
			return nil, mapBackendError(err), ""
		}
		return map[string]any{
			"contents": contents,
		}, nil, ""

	case "prompts/list":
		return map[string]any{
			"prompts": BuiltinPrompts(),
		}, nil, ""

	case "prompts/get":
		if s.backend == nil {
			return nil, &RPCError{Code: CodeInternalError, Message: "clinical backend not configured"}, ""
		}
		var p struct {
			Name      string            `json:"name"`
			Arguments map[string]string `json:"arguments"`
		}
		if err := json.Unmarshal(rawParams, &p); err != nil || strings.TrimSpace(p.Name) == "" {
			return nil, &RPCError{Code: CodeInvalidParams, Message: "prompts/get requires 'name'"}, ""
		}
		if p.Arguments == nil {
			p.Arguments = map[string]string{}
		}
		promptRes, err := s.backend.GetPrompt(ctx, tenant, p.Name, p.Arguments)
		if err != nil {
			return nil, mapBackendError(err), ""
		}
		return promptRes, nil, ""

	default:
		return nil, &RPCError{Code: CodeMethodNotFound, Message: fmt.Sprintf("method %q not found", method)}, ""
	}
}
