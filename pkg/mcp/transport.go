package mcp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
)

// ServeHTTP handles MCP Streamable HTTP (POST, GET SSE/metadata, DELETE session).
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request, tenant string) {
	if strings.TrimSpace(tenant) == "" {
		tenant = "default"
	}
	w.Header().Set("Cache-Control", "no-store")

	switch r.Method {
	case http.MethodDelete:
		sid := strings.TrimSpace(r.Header.Get("Mcp-Session-Id"))
		if sid == "" {
			http.Error(w, `{"error":"missing Mcp-Session-Id header"}`, http.StatusBadRequest)
			return
		}
		if !s.deleteSession(r.Context(), sid) {
			http.Error(w, `{"error":"session not found"}`, http.StatusNotFound)
			return
		}
		w.WriteHeader(http.StatusNoContent)

	case http.MethodGet:
		accept := strings.ToLower(r.Header.Get("Accept"))
		if strings.Contains(accept, "text/event-stream") {
			sid := strings.TrimSpace(r.Header.Get("Mcp-Session-Id"))
			if sid == "" {
				sid = s.newSessionID(r.Context())
			}
			w.Header().Set("Content-Type", "text/event-stream")
			w.Header().Set("Connection", "keep-alive")
			w.Header().Set("Mcp-Session-Id", sid)
			w.WriteHeader(http.StatusOK)
			_, _ = fmt.Fprintf(w, "event: endpoint\ndata: /fhir/r4/%s/$mcp\n\n", url.PathEscape(tenant))
			if flusher, ok := w.(http.Flusher); ok {
				flusher.Flush()
			}
			// If query ?once=true is supplied (for non-blocking health/stream probes), return immediately;
			// otherwise wait until client disconnects.
			if r.URL.Query().Get("once") == "true" {
				return
			}
			<-r.Context().Done()
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"name":            s.name,
			"version":         s.version,
			"protocolVersion": LatestProtocolVersion,
			"tenant":          tenant,
			"transport":       "streamable-http",
			"toolsCount":      len(BuiltinTools()),
		})

	case http.MethodPost:
		existingSID := strings.TrimSpace(r.Header.Get("Mcp-Session-Id"))
		if existingSID != "" {
			if !s.hasSession(r.Context(), existingSID) {
				http.Error(w, `{"error":"invalid or expired Mcp-Session-Id"}`, http.StatusNotFound)
				return
			}
		}

		body, err := io.ReadAll(io.LimitReader(r.Body, MaxStdioLineBytes+1))
		if err != nil {
			http.Error(w, `{"error":"failed to read request body"}`, http.StatusBadRequest)
			return
		}
		if len(body) > MaxStdioLineBytes {
			http.Error(w, `{"error":"request body exceeds maximum size"}`, http.StatusRequestEntityTooLarge)
			return
		}
		respJSON, isNotif, newSID, err := s.HandlePayload(r.Context(), tenant, body)
		if err != nil {
			http.Error(w, `{"error":"internal serialization failure"}`, http.StatusInternalServerError)
			return
		}
		outSID := newSID
		if outSID == "" {
			outSID = existingSID
		}
		if outSID != "" {
			w.Header().Set("Mcp-Session-Id", outSID)
		}
		if isNotif {
			w.WriteHeader(http.StatusAccepted)
			return
		}

		accept := strings.ToLower(r.Header.Get("Accept"))
		wantsSSE := r.URL.Query().Get("format") == "sse" ||
			(strings.Contains(accept, "text/event-stream") && !strings.Contains(accept, "application/json"))
		if wantsSSE {
			w.Header().Set("Content-Type", "text/event-stream")
			w.WriteHeader(http.StatusOK)
			_, _ = fmt.Fprintf(w, "event: message\ndata: %s\n\n", string(respJSON))
			if flusher, ok := w.(http.Flusher); ok {
				flusher.Flush()
			}
			return
		}

		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(respJSON)

	default:
		w.Header().Set("Allow", "GET, POST, DELETE")
		http.Error(w, `{"error":"method not allowed"}`, http.StatusMethodNotAllowed)
	}
}

// ServeStdio processes newline-delimited JSON-RPC 2.0 messages from in and writes
// newline-delimited JSON-RPC 2.0 responses to out until EOF or context cancellation.
func (s *Server) ServeStdio(ctx context.Context, tenant string, in io.Reader, out io.Writer) error {
	if strings.TrimSpace(tenant) == "" {
		tenant = "default"
	}
	scanner := bufio.NewScanner(in)
	scanner.Buffer(make([]byte, 64*1024), MaxStdioLineBytes)

	var writeMu sync.Mutex
	for scanner.Scan() {
		if err := ctx.Err(); err != nil {
			return err
		}
		line := bytes.TrimSpace(scanner.Bytes())
		if len(line) == 0 {
			continue
		}
		respJSON, isNotif, _, err := s.HandlePayload(ctx, tenant, line)
		if err != nil {
			return err
		}
		if isNotif || len(respJSON) == 0 {
			continue
		}
		writeMu.Lock()
		_, wErr := out.Write(append(respJSON, '\n'))
		writeMu.Unlock()
		if wErr != nil {
			return wErr
		}
	}
	return scanner.Err()
}
