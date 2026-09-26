package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"sync"

	"github.com/gobwas/ws"
	"github.com/gobwas/ws/wsutil"
)

type WSClient struct {
	url    string
	mu     sync.Mutex
	conn   net.Conn
	closed bool
	cookie string
	msgs   chan []byte
	log    *slog.Logger
	dials  int
}

func NewWSClient(url string, log *slog.Logger) *WSClient {
	return &WSClient{
		url:  url,
		msgs: make(chan []byte, 128),
		log:  log,
	}
}

func (c *WSClient) Messages() <-chan []byte { return c.msgs }

func (c *WSClient) Connected() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.conn != nil && !c.closed
}

func (c *WSClient) Dials() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.dials
}

func (c *WSClient) PlayerID() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.cookie == "" {
		return ""
	}
	for _, part := range strings.Split(c.cookie, ";") {
		part = strings.TrimSpace(part)
		if v, ok := strings.CutPrefix(part, "player_id="); ok {
			return v
		}
	}
	return ""
}

func (c *WSClient) Dial(ctx context.Context) error {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return fmt.Errorf("client closed")
	}

	var header http.Header
	if c.cookie != "" {
		header = http.Header{"Cookie": []string{c.cookie}}
	}
	dialer := ws.Dialer{
		Header: ws.HandshakeHeaderHTTP(header),
		OnHeader: func(key, value []byte) error {
			if string(key) == "Set-Cookie" && strings.HasPrefix(string(value), "player_id=") {
				c.cookie = string(value)
			}
			return nil
		},
	}

	conn, _, _, err := dialer.Dial(ctx, c.url)
	if err != nil {
		c.mu.Unlock()
		return fmt.Errorf("dial %s: %w", c.url, err)
	}

	c.conn = conn
	c.dials++
	cookie := c.cookie
	dials := c.dials
	c.mu.Unlock()

	playerID := ""
	for _, part := range strings.Split(cookie, ";") {
		part = strings.TrimSpace(part)
		if v, ok := strings.CutPrefix(part, "player_id="); ok {
			playerID = v
		}
	}
	c.log.Debug("connected", "player_id", playerID, "dials", dials)
	go c.readLoop(conn)
	return nil
}

func (c *WSClient) readLoop(conn net.Conn) {
	defer func() {
		_ = conn.Close()
		c.mu.Lock()
		if c.conn == conn {
			c.conn = nil
		}
		c.mu.Unlock()
	}()
	for {
		data, err := wsutil.ReadServerText(conn)
		if err != nil {
			c.log.Debug("read loop ended", "error", err)
			return
		}
		select {
		case c.msgs <- data:
		default:

			c.log.Warn("message channel full, dropping message")
		}
	}
}

func (c *WSClient) Send(msg map[string]any) error {
	data, err := json.Marshal(msg)
	if err != nil {
		return err
	}
	return c.SendRaw(data)
}

func (c *WSClient) SendRaw(data []byte) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return fmt.Errorf("client closed")
	}
	if c.conn == nil {
		return fmt.Errorf("not connected")
	}
	return wsutil.WriteClientText(c.conn, data)
}

func (c *WSClient) abruptClose() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.conn != nil {
		_ = c.conn.Close()
		c.conn = nil
	}
}

func (c *WSClient) Close() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return
	}
	c.closed = true
	if c.conn != nil {
		_ = c.conn.Close()
		c.conn = nil
	}
	close(c.msgs)
}
