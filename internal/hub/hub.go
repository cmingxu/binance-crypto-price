package hub

import (
	"log"
	"net/http"
	"sync"
	"time"

	"github.com/gorilla/websocket"
	"github.com/goccy/go-json"
)

// TickResult is sent to frontend clients on each 5ms tick.
type TickResult struct {
	Timestamp    int64              `json:"ts"`
	Prices       map[string]float64 `json:"prices"`
	MaxAlertDiff float64            `json:"max_alert_diff"`
	TradeCount   int                `json:"trade_count"`
	TopDiffs     []DiffEntry        `json:"top_diffs,omitempty"`
	Signals      []SignalPoint      `json:"signals,omitempty"`
}

// DiffEntry represents a single exchange pair difference.
type DiffEntry struct {
	Pair      string  `json:"pair"`
	Diff      float64 `json:"diff"`
	TP95      float64 `json:"tp95"`
	AlertDiff float64 `json:"alert_diff"`
}

// SignalPoint records a trending signal for an exchange at the binance future price.
type SignalPoint struct {
	Exchange   string  `json:"exchange"`
	Signal     string  `json:"signal"` // "up" or "down"
	Price      float64 `json:"price"`
	Ts         int64   `json:"ts"`
	TrendValue float64 `json:"trend_value"` // guessed price change = avg(alertDiff)/2
}

// PriceTick is the lightweight payload sent to frontend every 5ms.
type PriceTick struct {
	Ts      int64          `json:"ts"`
	Price   float64        `json:"price"`
	Signals []SignalPoint  `json:"signals,omitempty"`
	Acc     *AccuracyStats `json:"acc,omitempty"`
}

// AccuracyStats tracks signal prediction accuracy at multiple lookback windows.
type AccuracyStats struct {
	W30   WindowStats `json:"w30"`
	W100  WindowStats `json:"w100"`
	W250  WindowStats `json:"w250"`
	W1000 WindowStats `json:"w1000"`
}

// WindowStats holds success/fail/miss counts for one lookback window.
type WindowStats struct {
	Success int `json:"success"`
	Fail    int `json:"fail"`
	Miss    int `json:"miss"`
}

// Client represents a connected frontend WebSocket client.
type Client struct {
	conn *websocket.Conn
	send chan []byte
}

// Hub manages connected WebSocket clients and broadcasts tick results.
type Hub struct {
	mu       sync.RWMutex
	clients  map[*Client]struct{}
	register chan *Client
	unreg    chan *Client

	// Latest snapshot for new clients
	latest   *TickResult
	latestMu sync.RWMutex
}

// New creates a new Hub.
func New() *Hub {
	h := &Hub{
		clients:  make(map[*Client]struct{}),
		register: make(chan *Client),
		unreg:    make(chan *Client),
	}
	go h.run()
	return h
}

func (h *Hub) run() {
	for {
		select {
		case c := <-h.register:
			h.mu.Lock()
			h.clients[c] = struct{}{}
			h.mu.Unlock()

			// Send latest snapshot if available
			h.latestMu.RLock()
			if h.latest != nil {
				data, err := json.Marshal(h.latest)
				if err == nil {
					select {
					case c.send <- data:
					default:
					}
				}
			}
			h.latestMu.RUnlock()

		case c := <-h.unreg:
			h.mu.Lock()
			if _, ok := h.clients[c]; ok {
				delete(h.clients, c)
				close(c.send)
			}
			h.mu.Unlock()
		}
	}
}

// Broadcast sends a TickResult to all connected clients.
func (h *Hub) Broadcast(result TickResult) {
	h.latestMu.Lock()
	h.latest = &result
	h.latestMu.Unlock()

	data, err := json.Marshal(result)
	if err != nil {
		return
	}

	h.mu.RLock()
	defer h.mu.RUnlock()

	for c := range h.clients {
		select {
		case c.send <- data:
		default:
		}
	}
}

// BroadcastPrice sends a lightweight PriceTick (binance_future only) to all clients.
func (h *Hub) BroadcastPrice(pt PriceTick) {
	data, err := json.Marshal(pt)
	if err != nil {
		return
	}

	h.mu.RLock()
	defer h.mu.RUnlock()

	for c := range h.clients {
		select {
		case c.send <- data:
		default:
		}
	}
}

// LatestSnapshot returns the most recent TickResult, or nil.
func (h *Hub) LatestSnapshot() *TickResult {
	h.latestMu.RLock()
	defer h.latestMu.RUnlock()
	if h.latest == nil {
		return nil
	}
	cpy := *h.latest
	return &cpy
}

var upgrader = websocket.Upgrader{
	ReadBufferSize:  1024,
	WriteBufferSize: 4096,
	CheckOrigin: func(r *http.Request) bool {
		return true // allow all origins in dev
	},
}

const (
	writeWait      = 10 * time.Second
	pingPeriod     = 30 * time.Second
	pingWriteWait  = 5 * time.Second
	maxMessageSize = 512
)

// ServeWS handles a WebSocket upgrade request and registers the client.
func (h *Hub) ServeWS(w http.ResponseWriter, r *http.Request) {
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		log.Printf("[hub] upgrade error: %v", err)
		return
	}

	c := &Client{
		conn: conn,
		send: make(chan []byte, 256),
	}

	h.register <- c

	go h.writePump(c)
	go h.readPump(c)
}

func (h *Hub) readPump(c *Client) {
	defer func() {
		h.unreg <- c
		c.conn.Close()
	}()

	c.conn.SetReadLimit(maxMessageSize)
	c.conn.SetReadDeadline(time.Now().Add(pingPeriod * 2))
	c.conn.SetPongHandler(func(string) error {
		c.conn.SetReadDeadline(time.Now().Add(pingPeriod * 2))
		return nil
	})

	for {
		_, _, err := c.conn.ReadMessage()
		if err != nil {
			break
		}
	}
}

func (h *Hub) writePump(c *Client) {
	ticker := time.NewTicker(pingPeriod)
	defer func() {
		ticker.Stop()
		c.conn.Close()
	}()

	for {
		select {
		case msg, ok := <-c.send:
			if !ok {
				c.conn.WriteMessage(websocket.CloseMessage, []byte{})
				return
			}
			c.conn.SetWriteDeadline(time.Now().Add(writeWait))
			if err := c.conn.WriteMessage(websocket.TextMessage, msg); err != nil {
				return
			}
		case <-ticker.C:
			c.conn.SetWriteDeadline(time.Now().Add(pingWriteWait))
			if err := c.conn.WriteMessage(websocket.PingMessage, nil); err != nil {
				return
			}
		}
	}
}
