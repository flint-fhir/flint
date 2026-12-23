package server

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"sync"
	"sync/atomic"
	"time"

	"github.com/flint-fhir/flint/pkg/auth"
	"github.com/google/uuid"
)

const (
	wsHandshakeGUID            = "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"
	defaultWSHeartbeatInterval = 30 * time.Second
	defaultWSBindTokenTTL      = 5 * time.Minute
	defaultWSInitialBindWait   = 10 * time.Second
	maxWSMessageBytes          = 64 * 1024
	maxWSControlPayloadBytes   = 125
	maxWSFramesPerMessage      = 1024
	wsReadInitialAllocBytes    = 4096
	defaultMaxWSConns          = 1024
	maxWSBindTokens            = 10000

	backportHeartbeatExtURL      = "http://hl7.org/fhir/uv/subscriptions-backport/StructureDefinition/backport-heartbeat-period"
	backportPayloadContentExtURL = "http://hl7.org/fhir/uv/subscriptions-backport/StructureDefinition/backport-payload-content"

	wsOpContinuation byte = 0x0
	wsOpText         byte = 0x1
	wsOpBinary       byte = 0x2
	wsOpClose        byte = 0x8
	wsOpPing         byte = 0x9
	wsOpPong         byte = 0xA
)

type wsBindToken struct {
	token           string
	tenant          string
	subscriptionIDs []string
	secCtx          *auth.SecurityContext
	expiresAt       time.Time
}

type wsSubscriptionBinding struct {
	subID           string
	contentMode     string
	legacyPing      bool
	heartbeatPeriod time.Duration
	lastHeartbeat   time.Time
	secCtx          *auth.SecurityContext
}

type wsSubscriberConn struct {
	id      string
	tenant  string
	conn    net.Conn
	bufrw   *bufio.ReadWriter
	writeMu sync.Mutex
	closed  atomic.Bool
	done    chan struct{}

	mu       sync.RWMutex
	bindings map[string]*wsSubscriptionBinding
}

func (c *wsSubscriberConn) close() {
	if c.closed.CompareAndSwap(false, true) {
		close(c.done)
		_ = c.conn.Close()
	}
}

func (c *wsSubscriberConn) boundCount() int {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return len(c.bindings)
}

func (c *wsSubscriberConn) setBinding(b *wsSubscriptionBinding) {
	c.mu.Lock()
	if c.bindings == nil {
		c.bindings = make(map[string]*wsSubscriptionBinding)
	}
	c.bindings[b.subID] = b
	c.mu.Unlock()
}

func (c *wsSubscriberConn) removeBinding(subID string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, ok := c.bindings[subID]; ok {
		delete(c.bindings, subID)
		return true
	}
	return false
}

func (c *wsSubscriberConn) getBinding(subID string) *wsSubscriptionBinding {
	c.mu.RLock()
	defer c.mu.RUnlock()
	b, ok := c.bindings[subID]
	if !ok || b == nil {
		return nil
	}
	cp := *b
	return &cp
}

func (c *wsSubscriberConn) writeFrame(opcode byte, payload []byte) error {
	if c.closed.Load() {
		return net.ErrClosed
	}
	c.writeMu.Lock()
	defer c.writeMu.Unlock()

	_ = c.conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
	defer func() { _ = c.conn.SetWriteDeadline(time.Time{}) }()

	var hdr [10]byte
	hdr[0] = 0x80 | (opcode & 0x0F) // FIN=1, RSV=0
	hdrLen := 2
	n := len(payload)
	switch {
	case n < 126:
		hdr[1] = byte(n)
	case n <= 65535:
		hdr[1] = 126
		binary.BigEndian.PutUint16(hdr[2:4], uint16(n))
		hdrLen = 4
	default:
		hdr[1] = 127
		binary.BigEndian.PutUint64(hdr[2:10], uint64(n))
		hdrLen = 10
	}

	if _, err := c.bufrw.Write(hdr[:hdrLen]); err != nil {
		return err
	}
	if n > 0 {
		if _, err := c.bufrw.Write(payload); err != nil {
			return err
		}
	}
	return c.bufrw.Flush()
}

func (c *wsSubscriberConn) writeText(msg string) error {
	return c.writeFrame(wsOpText, []byte(msg))
}

func (c *wsSubscriberConn) writeJSON(v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return c.writeFrame(wsOpText, b)
}

func (c *wsSubscriberConn) writeClose(code uint16, reason string) {
	var payload []byte
	if code > 0 {
		reasonBytes := []byte(reason)
		if len(reasonBytes) > 120 {
			reasonBytes = reasonBytes[:120]
		}
		payload = make([]byte, 2+len(reasonBytes))
		binary.BigEndian.PutUint16(payload[:2], code)
		copy(payload[2:], reasonBytes)
	}
	_ = c.writeFrame(wsOpClose, payload)
}

func readWSFramePayload(r io.Reader, payloadLen uint64) ([]byte, error) {
	if payloadLen == 0 {
		return nil, nil
	}
	if payloadLen <= wsReadInitialAllocBytes {
		buf := make([]byte, payloadLen)
		if _, err := io.ReadFull(r, buf); err != nil {
			return nil, err
		}
		return buf, nil
	}
	buf := bytes.NewBuffer(make([]byte, 0, wsReadInitialAllocBytes))
	n, err := io.CopyN(buf, r, int64(payloadLen))
	if err != nil {
		if errors.Is(err, io.EOF) {
			return nil, io.ErrUnexpectedEOF
		}
		return nil, err
	}
	if uint64(n) < payloadLen {
		return nil, io.ErrUnexpectedEOF
	}
	return buf.Bytes(), nil
}

func (c *wsSubscriberConn) readMessage() (byte, []byte, error) {
	var (
		msgOpcode   byte
		accumulated []byte
		inFragment  bool
		framesRead  int
	)
	for {
		var hdr [2]byte
		if _, err := io.ReadFull(c.bufrw, hdr[:]); err != nil {
			return 0, nil, err
		}
		framesRead++
		if framesRead > maxWSFramesPerMessage {
			c.writeClose(1009, "too many frames")
			return 0, nil, fmt.Errorf("websocket message exceeds %d frames", maxWSFramesPerMessage)
		}
		fin := (hdr[0] & 0x80) != 0
		rsv := hdr[0] & 0x70
		if rsv != 0 {
			c.writeClose(1002, "unsupported RSV bits")
			return 0, nil, fmt.Errorf("websocket protocol error: non-zero RSV bits")
		}
		opcode := hdr[0] & 0x0F
		masked := (hdr[1] & 0x80) != 0
		payloadLen := uint64(hdr[1] & 0x7F)

		switch payloadLen {
		case 126:
			var ext [2]byte
			if _, err := io.ReadFull(c.bufrw, ext[:]); err != nil {
				return 0, nil, err
			}
			payloadLen = uint64(binary.BigEndian.Uint16(ext[:]))
		case 127:
			var ext [8]byte
			if _, err := io.ReadFull(c.bufrw, ext[:]); err != nil {
				return 0, nil, err
			}
			payloadLen = binary.BigEndian.Uint64(ext[:])
		}

		if !masked {
			c.writeClose(1002, "client frames must be masked")
			return 0, nil, fmt.Errorf("websocket protocol error: unmasked client frame")
		}
		isControl := opcode >= 0x08
		if isControl && (!fin || payloadLen > maxWSControlPayloadBytes) {
			c.writeClose(1002, "invalid control frame")
			return 0, nil, fmt.Errorf("websocket protocol error: invalid control frame (opcode=0x%x fin=%v len=%d)", opcode, fin, payloadLen)
		}
		if payloadLen > maxWSMessageBytes || uint64(len(accumulated))+payloadLen > maxWSMessageBytes {
			c.writeClose(1009, "message too big")
			return 0, nil, fmt.Errorf("websocket message exceeds %d bytes", maxWSMessageBytes)
		}

		var maskKey [4]byte
		if _, err := io.ReadFull(c.bufrw, maskKey[:]); err != nil {
			return 0, nil, err
		}
		framePayload, err := readWSFramePayload(c.bufrw, payloadLen)
		if err != nil {
			return 0, nil, err
		}
		for i := range framePayload {
			framePayload[i] ^= maskKey[i%4]
		}

		// Control frames (Close, Ping, Pong) may arrive mid-fragmentation per RFC 6455 §5.5.
		switch opcode {
		case wsOpClose:
			c.writeClose(1000, "")
			return wsOpClose, nil, io.EOF
		case wsOpPing:
			_ = c.writeFrame(wsOpPong, framePayload)
			continue
		case wsOpPong:
			continue
		}

		if opcode == wsOpContinuation {
			if !inFragment {
				c.writeClose(1002, "unexpected continuation frame")
				return 0, nil, fmt.Errorf("websocket protocol error: unexpected continuation frame")
			}
			accumulated = append(accumulated, framePayload...)
			if fin {
				return msgOpcode, accumulated, nil
			}
			continue
		}

		if opcode != wsOpText && opcode != wsOpBinary {
			c.writeClose(1003, "unsupported opcode")
			return 0, nil, fmt.Errorf("websocket unsupported opcode 0x%x", opcode)
		}
		if inFragment {
			c.writeClose(1002, "expected continuation frame")
			return 0, nil, fmt.Errorf("websocket protocol error: expected continuation frame")
		}
		if fin {
			return opcode, framePayload, nil
		}
		inFragment = true
		msgOpcode = opcode
		accumulated = append(accumulated[:0], framePayload...)
	}
}

type subscriptionWSHub struct {
	mu                 sync.RWMutex
	tokens             map[string]wsBindToken
	conns              map[string]*wsSubscriberConn
	byTenantSub        map[string]map[string]*wsSubscriberConn
	maxConns           int
	reserved           int
	defaultHeartbeat   time.Duration
	bindTokenTTL       time.Duration
	initialBindTimeout time.Duration
}

func newSubscriptionWSHub() *subscriptionWSHub {
	return &subscriptionWSHub{
		tokens:             make(map[string]wsBindToken),
		conns:              make(map[string]*wsSubscriberConn),
		byTenantSub:        make(map[string]map[string]*wsSubscriberConn),
		maxConns:           defaultMaxWSConns,
		defaultHeartbeat:   defaultWSHeartbeatInterval,
		bindTokenTTL:       defaultWSBindTokenTTL,
		initialBindTimeout: defaultWSInitialBindWait,
	}
}

func (h *subscriptionWSHub) mintBindToken(tenant string, subIDs []string, secCtx *auth.SecurityContext, now time.Time) wsBindToken {
	h.mu.Lock()
	defer h.mu.Unlock()
	for k, v := range h.tokens {
		if !v.expiresAt.After(now) {
			delete(h.tokens, k)
		}
	}
	if len(h.tokens) >= maxWSBindTokens {
		var oldestKey string
		var oldestExp time.Time
		for k, v := range h.tokens {
			if oldestKey == "" || v.expiresAt.Before(oldestExp) {
				oldestKey = k
				oldestExp = v.expiresAt
			}
		}
		if oldestKey != "" {
			delete(h.tokens, oldestKey)
		}
	}
	ttl := h.bindTokenTTL
	if ttl <= 0 {
		ttl = defaultWSBindTokenTTL
	}
	tok := wsBindToken{
		token:           "wsbt-" + uuid.NewString(),
		tenant:          tenant,
		subscriptionIDs: append([]string(nil), subIDs...),
		secCtx:          secCtx,
		expiresAt:       now.Add(ttl),
	}
	h.tokens[tok.token] = tok
	return tok
}

func (h *subscriptionWSHub) hasBindToken(token string) bool {
	h.mu.RLock()
	defer h.mu.RUnlock()
	_, ok := h.tokens[token]
	return ok
}

func (h *subscriptionWSHub) consumeBindToken(tenant, token string, now time.Time) (wsBindToken, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	tok, ok := h.tokens[token]
	if !ok {
		return wsBindToken{}, fmt.Errorf("invalid or unknown WebSocket binding token")
	}
	if !tok.expiresAt.After(now) {
		delete(h.tokens, token)
		return wsBindToken{}, fmt.Errorf("WebSocket binding token has expired")
	}
	if tok.tenant != tenant {
		return wsBindToken{}, fmt.Errorf("WebSocket binding token tenant %q cannot bind to tenant %q", tok.tenant, tenant)
	}
	delete(h.tokens, token)
	return tok, nil
}

func (h *subscriptionWSHub) tryReserveConn() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.maxConns > 0 && len(h.conns)+h.reserved >= h.maxConns {
		return false
	}
	h.reserved++
	return true
}

func (h *subscriptionWSHub) releaseReservedConn() {
	h.mu.Lock()
	if h.reserved > 0 {
		h.reserved--
	}
	h.mu.Unlock()
}

func (h *subscriptionWSHub) registerReservedConn(c *wsSubscriberConn) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.reserved > 0 {
		h.reserved--
	}
	h.conns[c.id] = c
}

func (h *subscriptionWSHub) unregisterConn(c *wsSubscriberConn) {
	c.close()
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.conns, c.id)
	for key, subs := range h.byTenantSub {
		delete(subs, c.id)
		if len(subs) == 0 {
			delete(h.byTenantSub, key)
		}
	}
}

func (h *subscriptionWSHub) closeAll() {
	if h == nil {
		return
	}
	h.mu.Lock()
	conns := make([]*wsSubscriberConn, 0, len(h.conns))
	for _, c := range h.conns {
		conns = append(conns, c)
	}
	h.conns = make(map[string]*wsSubscriberConn)
	h.byTenantSub = make(map[string]map[string]*wsSubscriberConn)
	h.mu.Unlock()
	for _, c := range conns {
		c.close()
	}
}

func (h *subscriptionWSHub) bindConnSubscription(c *wsSubscriberConn, b *wsSubscriptionBinding) {
	c.setBinding(b)
	key := c.tenant + "/" + b.subID
	h.mu.Lock()
	defer h.mu.Unlock()
	if _, exists := h.conns[c.id]; !exists {
		return
	}
	subs, ok := h.byTenantSub[key]
	if !ok {
		subs = make(map[string]*wsSubscriberConn)
		h.byTenantSub[key] = subs
	}
	subs[c.id] = c
}

func (h *subscriptionWSHub) unbindConnSubscription(c *wsSubscriberConn, subID string) bool {
	removed := c.removeBinding(subID)
	key := c.tenant + "/" + subID
	h.mu.Lock()
	defer h.mu.Unlock()
	if subs, ok := h.byTenantSub[key]; ok {
		delete(subs, c.id)
		if len(subs) == 0 {
			delete(h.byTenantSub, key)
		}
	}
	return removed
}

func (h *subscriptionWSHub) subscribersFor(tenant, subID string) []*wsSubscriberConn {
	key := tenant + "/" + subID
	h.mu.RLock()
	defer h.mu.RUnlock()
	subs := h.byTenantSub[key]
	if len(subs) == 0 {
		return nil
	}
	out := make([]*wsSubscriberConn, 0, len(subs))
	for _, c := range subs {
		if !c.closed.Load() {
			out = append(out, c)
		}
	}
	return out
}

func (h *subscriptionWSHub) unbindAllForSubscription(tenant, subID string) {
	key := tenant + "/" + subID
	h.mu.Lock()
	subs := h.byTenantSub[key]
	delete(h.byTenantSub, key)
	conns := make([]*wsSubscriberConn, 0, len(subs))
	for _, c := range subs {
		conns = append(conns, c)
	}
	h.mu.Unlock()

	for _, c := range conns {
		c.removeBinding(subID)
	}
}

// SetSubscriptionHeartbeatInterval configures the default periodic heartbeat interval
// for active RFC 6455 WebSocket Subscription bindings that do not specify an explicit
// HL7 R5 Backport backport-heartbeat-period extension.
func (s *Server) SetSubscriptionHeartbeatInterval(d time.Duration) {
	if s.subWSHub == nil {
		s.subWSHub = newSubscriptionWSHub()
	}
	s.subWSHub.mu.Lock()
	s.subWSHub.defaultHeartbeat = d
	s.subWSHub.mu.Unlock()
}

// SetMaxWebSocketConns configures the maximum number of concurrent RFC 6455
// WebSocket Subscription connections permitted by this server (defaults to 1024 when <= 0).
func (s *Server) SetMaxWebSocketConns(n int) {
	if s.subWSHub == nil {
		s.subWSHub = newSubscriptionWSHub()
	}
	if n <= 0 {
		n = defaultMaxWSConns
	}
	s.subWSHub.mu.Lock()
	s.subWSHub.maxConns = n
	s.subWSHub.mu.Unlock()
}

// MaxWebSocketConns returns the configured maximum concurrent WebSocket Subscription connections.
func (s *Server) MaxWebSocketConns() int {
	if s.subWSHub == nil {
		return defaultMaxWSConns
	}
	s.subWSHub.mu.RLock()
	defer s.subWSHub.mu.RUnlock()
	if s.subWSHub.maxConns <= 0 {
		return defaultMaxWSConns
	}
	return s.subWSHub.maxConns
}

// SubscriptionHeartbeatInterval returns the configured default WebSocket Subscription heartbeat interval.
func (s *Server) SubscriptionHeartbeatInterval() time.Duration {
	if s.subWSHub == nil {
		return defaultWSHeartbeatInterval
	}
	s.subWSHub.mu.RLock()
	defer s.subWSHub.mu.RUnlock()
	return s.subWSHub.defaultHeartbeat
}

// ActiveWebSocketSubscribers returns the number of active WebSocket connections currently
// bound to Subscription/{subID} in tenant.
func (s *Server) ActiveWebSocketSubscribers(tenant, subID string) int {
	if s.subWSHub == nil {
		return 0
	}
	return len(s.subWSHub.subscribersFor(tenant, subID))
}
