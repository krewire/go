// Package broadcast provides a Go-first RFC 6455 WebSocket server and
// channel-based event broadcasting hub with curated minimal dependencies.
package broadcast

import (
	"bufio"
	"context"
	"crypto/sha1"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
)

const wsGUID = "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"

var (
	// ErrUnauthorized is returned when a channel authorizer rejects a subscription.
	ErrUnauthorized = errors.New("broadcast: unauthorized channel subscription")
	// ErrNotWebSocket is returned when an HTTP request is not a valid WebSocket upgrade.
	ErrNotWebSocket = errors.New("broadcast: not a websocket upgrade request")
)

// Message represents a broadcast event envelope sent over channels.
type Message struct {
	Channel string `json:"channel"`
	Event   string `json:"event"`
	Data    any    `json:"data,omitempty"`
}

// Authorizer checks whether an HTTP request may subscribe to channel.
type Authorizer func(r *http.Request, channel string) bool

// Conn represents a single WebSocket connection.
type Conn struct {
	netConn net.Conn
	br      *bufio.Reader
	writeMu sync.Mutex
	closed  bool
}

// Close closes the underlying network connection.
func (c *Conn) Close() error {
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	if c.closed {
		return nil
	}
	c.closed = true
	_ = c.writeFrameLocked(0x8, nil) // close frame
	return c.netConn.Close()
}

// SendJSON marshals v as JSON and writes it as a text WebSocket frame.
func (c *Conn) SendJSON(v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return c.SendText(b)
}

// SendText writes a text WebSocket frame (opcode 0x1).
func (c *Conn) SendText(payload []byte) error {
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	if c.closed {
		return net.ErrClosed
	}
	return c.writeFrameLocked(0x1, payload)
}

func (c *Conn) writeFrameLocked(opcode byte, payload []byte) error {
	var hdr [10]byte
	hdr[0] = 0x80 | (opcode & 0x0f) // FIN=1
	n := len(payload)
	hlen := 2
	switch {
	case n < 126:
		hdr[1] = byte(n)
	case n <= 65535:
		hdr[1] = 126
		binary.BigEndian.PutUint16(hdr[2:4], uint16(n))
		hlen = 4
	default:
		hdr[1] = 127
		binary.BigEndian.PutUint64(hdr[2:10], uint64(n))
		hlen = 10
	}
	if _, err := c.netConn.Write(hdr[:hlen]); err != nil {
		return err
	}
	if n > 0 {
		if _, err := c.netConn.Write(payload); err != nil {
			return err
		}
	}
	return nil
}

// ReadFrame reads a single WebSocket frame from the client (unmasking if masked).
func (c *Conn) ReadFrame() (opcode byte, payload []byte, err error) {
	var h [2]byte
	if _, err := io.ReadFull(c.br, h[:]); err != nil {
		return 0, nil, err
	}
	opcode = h[0] & 0x0f
	masked := h[1]&0x80 != 0
	length := uint64(h[1] & 0x7f)

	switch length {
	case 126:
		var ext [2]byte
		if _, err := io.ReadFull(c.br, ext[:]); err != nil {
			return 0, nil, err
		}
		length = uint64(binary.BigEndian.Uint16(ext[:]))
	case 127:
		var ext [8]byte
		if _, err := io.ReadFull(c.br, ext[:]); err != nil {
			return 0, nil, err
		}
		length = binary.BigEndian.Uint64(ext[:])
	}

	var maskKey [4]byte
	if masked {
		if _, err := io.ReadFull(c.br, maskKey[:]); err != nil {
			return 0, nil, err
		}
	}

	payload = make([]byte, length)
	if length > 0 {
		if _, err := io.ReadFull(c.br, payload); err != nil {
			return 0, nil, err
		}
		if masked {
			for i := range payload {
				payload[i] ^= maskKey[i%4]
			}
		}
	}
	return opcode, payload, nil
}

// Upgrade upgrades an HTTP request to an RFC 6455 WebSocket Conn.
func Upgrade(w http.ResponseWriter, r *http.Request) (*Conn, error) {
	if !strings.EqualFold(r.Header.Get("Upgrade"), "websocket") {
		return nil, ErrNotWebSocket
	}
	key := strings.TrimSpace(r.Header.Get("Sec-WebSocket-Key"))
	if key == "" {
		return nil, ErrNotWebSocket
	}
	hj, ok := w.(http.Hijacker)
	if !ok {
		return nil, errors.New("broadcast: response writer does not support hijacking")
	}
	nc, rw, err := hj.Hijack()
	if err != nil {
		return nil, err
	}

	sum := sha1.Sum([]byte(key + wsGUID))
	accept := base64.StdEncoding.EncodeToString(sum[:])

	resp := "HTTP/1.1 101 Switching Protocols\r\n" +
		"Upgrade: websocket\r\n" +
		"Connection: Upgrade\r\n" +
		"Sec-WebSocket-Accept: " + accept + "\r\n\r\n"
	if _, err := rw.WriteString(resp); err != nil {
		_ = nc.Close()
		return nil, err
	}
	if err := rw.Flush(); err != nil {
		_ = nc.Close()
		return nil, err
	}
	return &Conn{netConn: nc, br: rw.Reader}, nil
}

// Hub manages WebSocket connections and channel subscriptions.
type Hub struct {
	mu       sync.RWMutex
	channels map[string]map[*Conn]struct{}
	auth     Authorizer
	fake     *Recorder
}

// NewHub constructs a Hub with an optional channel Authorizer.
func NewHub(auth Authorizer) *Hub {
	return &Hub{
		channels: make(map[string]map[*Conn]struct{}),
		auth:     auth,
	}
}

// Subscribe registers conn on channel (checking Authorizer if request != nil and channel is private/presence).
func (h *Hub) Subscribe(r *http.Request, channel string, conn *Conn) error {
	if (strings.HasPrefix(channel, "private-") || strings.HasPrefix(channel, "presence-")) && h.auth != nil {
		if r == nil || !h.auth(r, channel) {
			return ErrUnauthorized
		}
	}
	h.mu.Lock()
	if h.channels == nil {
		h.channels = make(map[string]map[*Conn]struct{})
	}
	if _, ok := h.channels[channel]; !ok {
		h.channels[channel] = make(map[*Conn]struct{})
	}
	h.channels[channel][conn] = struct{}{}
	h.mu.Unlock()
	return nil
}

// Unsubscribe removes conn from channel.
func (h *Hub) Unsubscribe(channel string, conn *Conn) {
	h.mu.Lock()
	if subs, ok := h.channels[channel]; ok {
		delete(subs, conn)
		if len(subs) == 0 {
			delete(h.channels, channel)
		}
	}
	h.mu.Unlock()
}

// RemoveConn removes conn from all subscribed channels.
func (h *Hub) RemoveConn(conn *Conn) {
	h.mu.Lock()
	for ch, subs := range h.channels {
		delete(subs, conn)
		if len(subs) == 0 {
			delete(h.channels, ch)
		}
	}
	h.mu.Unlock()
}

// Broadcast sends an event message to all subscribers of channel.
func (h *Hub) Broadcast(_ context.Context, channel, event string, data any) error {
	msg := Message{Channel: channel, Event: event, Data: data}

	h.mu.RLock()
	fake := h.fake
	subsMap := h.channels[channel]
	conns := make([]*Conn, 0, len(subsMap))
	for c := range subsMap {
		conns = append(conns, c)
	}
	h.mu.RUnlock()

	if fake != nil {
		fake.add(msg)
		return nil
	}

	var errs []error
	for _, c := range conns {
		if err := c.SendJSON(msg); err != nil {
			errs = append(errs, err)
			h.RemoveConn(c)
		}
	}
	return errors.Join(errs...)
}

// ServeHTTP upgrades incoming connections, subscribes to ?channel=<name> (default "public"),
// and keeps the connection alive until closed.
func (h *Hub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	channel := r.URL.Query().Get("channel")
	if channel == "" {
		channel = "public"
	}
	if (strings.HasPrefix(channel, "private-") || strings.HasPrefix(channel, "presence-")) && h.auth != nil {
		if !h.auth(r, channel) {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
	}
	conn, err := Upgrade(w, r)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	defer func() {
		h.RemoveConn(conn)
		_ = conn.Close()
	}()

	_ = h.Subscribe(r, channel, conn)

	for {
		opcode, payload, err := conn.ReadFrame()
		if err != nil || opcode == 0x8 {
			return
		}
		if opcode == 0x9 { // ping -> pong
			conn.writeMu.Lock()
			_ = conn.writeFrameLocked(0xA, payload)
			conn.writeMu.Unlock()
		}
	}
}

// Fake enables test recording mode and suppresses socket writes.
func (h *Hub) Fake() *Recorder {
	rec := &Recorder{}
	h.mu.Lock()
	h.fake = rec
	h.mu.Unlock()
	return rec
}

// Recorder captures broadcast messages in tests.
type Recorder struct {
	mu       sync.RWMutex
	messages []Message
}

func (r *Recorder) add(m Message) {
	r.mu.Lock()
	r.messages = append(r.messages, m)
	r.mu.Unlock()
}

// Messages returns a snapshot of recorded broadcast messages.
func (r *Recorder) Messages() []Message {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]Message, len(r.messages))
	copy(out, r.messages)
	return out
}
