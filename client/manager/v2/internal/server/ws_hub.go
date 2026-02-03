package server

import (
	"encoding/json"
	"log"
	"net/http"
	"net/url"
	"sync"
	"time"

	"github.com/gorilla/websocket"
	"github.com/iRavenIO/MESHX/client/manager/v2/internal/network"
)

// WSHub manages WebSocket connections for the network dashboard.
type WSHub struct {
	clients    map[*WSClient]bool
	register   chan *WSClient
	unregister chan *WSClient
	broadcast  chan []byte

	obsService *network.ObservabilityService

	mu sync.RWMutex

	upgrader websocket.Upgrader
}

// WSClient represents a connected WebSocket client.
type WSClient struct {
	hub  *WSHub
	conn *websocket.Conn
	send chan []byte
}

// WSMessage is a WebSocket message sent to clients.
type WSMessage struct {
	Type    string      `json:"type"`
	Payload interface{} `json:"payload"`
}

// NewWSHub creates a new WebSocket hub.
func NewWSHub(obsService *network.ObservabilityService) *WSHub {
	return &WSHub{
		clients:    make(map[*WSClient]bool),
		register:   make(chan *WSClient),
		unregister: make(chan *WSClient),
		broadcast:  make(chan []byte, 256),
		obsService: obsService,
		upgrader: websocket.Upgrader{
			CheckOrigin: func(r *http.Request) bool {
				// Only allow connections from loopback addresses
				origin := r.Header.Get("Origin")
				if origin == "" {
					return true // non-browser client
				}
				u, err := url.Parse(origin)
				if err != nil {
					return false
				}
				host := u.Hostname()
				return host == "127.0.0.1" || host == "localhost" || host == "::1"
			},
			ReadBufferSize:  1024,
			WriteBufferSize: 1024,
		},
	}
}

// Run starts the hub's event loop.
func (h *WSHub) Run(stopCh <-chan struct{}) {
	// Start periodic snapshot broadcasts
	snapshotTicker := time.NewTicker(5 * time.Second)
	statsTicker := time.NewTicker(2 * time.Second)
	defer snapshotTicker.Stop()
	defer statsTicker.Stop()

	for {
		select {
		case <-stopCh:
			h.mu.Lock()
			for client := range h.clients {
				close(client.send)
				delete(h.clients, client)
			}
			h.mu.Unlock()
			return

		case client := <-h.register:
			h.mu.Lock()
			h.clients[client] = true
			h.mu.Unlock()
			// Send initial snapshot to new client
			h.sendInitialState(client)

		case client := <-h.unregister:
			h.mu.Lock()
			if _, ok := h.clients[client]; ok {
				delete(h.clients, client)
				close(client.send)
			}
			h.mu.Unlock()

		case message := <-h.broadcast:
			h.mu.RLock()
			for client := range h.clients {
				select {
				case client.send <- message:
				default:
					// Client buffer full, skip this message
				}
			}
			h.mu.RUnlock()

		case <-snapshotTicker.C:
			h.broadcastSnapshot()

		case <-statsTicker.C:
			h.broadcastStats()
		}
	}
}

// sendInitialState sends the current state to a new client.
func (h *WSHub) sendInitialState(client *WSClient) {
	if h.obsService == nil {
		return
	}

	snapshot := h.obsService.GetSnapshot()
	if snapshot == nil {
		return
	}

	msg := WSMessage{Type: "snapshot", Payload: snapshot}
	data, err := json.Marshal(msg)
	if err != nil {
		return
	}

	select {
	case client.send <- data:
	default:
		// Buffer full
	}
}

// broadcastSnapshot sends the current snapshot to all clients.
func (h *WSHub) broadcastSnapshot() {
	if h.obsService == nil {
		return
	}

	snapshot := h.obsService.GetSnapshot()
	if snapshot == nil {
		return
	}

	msg := WSMessage{Type: "snapshot", Payload: snapshot}
	data, err := json.Marshal(msg)
	if err != nil {
		return
	}

	h.broadcast <- data
}

// broadcastStats sends just the stats to all clients (more frequent updates).
func (h *WSHub) broadcastStats() {
	if h.obsService == nil {
		return
	}

	snapshot := h.obsService.GetSnapshot()
	if snapshot == nil {
		return
	}

	msg := WSMessage{Type: "stats", Payload: snapshot.Stats}
	data, err := json.Marshal(msg)
	if err != nil {
		return
	}

	h.broadcast <- data
}

// BroadcastEvent sends a single event to all clients.
func (h *WSHub) BroadcastEvent(event network.NetworkEvent) {
	msg := WSMessage{Type: "event", Payload: event}
	data, err := json.Marshal(msg)
	if err != nil {
		return
	}

	h.broadcast <- data
}

// BroadcastNodeUpdate sends a node status update to all clients.
func (h *WSHub) BroadcastNodeUpdate(nodeID, status, errorMsg string) {
	update := map[string]string{
		"id":     nodeID,
		"status": status,
	}
	if errorMsg != "" {
		update["error"] = errorMsg
	}

	msg := WSMessage{Type: "node_update", Payload: update}
	data, err := json.Marshal(msg)
	if err != nil {
		return
	}

	h.broadcast <- data
}

// Broadcast sends raw data to all clients.
func (h *WSHub) Broadcast(data []byte) {
	select {
	case h.broadcast <- data:
	default:
		// Channel full, skip
	}
}

// BroadcastJSON broadcasts a typed JSON message to all clients.
func (h *WSHub) BroadcastJSON(msgType string, payload interface{}) {
	msg := WSMessage{Type: msgType, Payload: payload}
	data, err := json.Marshal(msg)
	if err != nil {
		log.Printf("BroadcastJSON marshal error: %v", err)
		return
	}
	h.Broadcast(data)
}

// HandleWebSocket handles WebSocket upgrade and connection management.
func (h *WSHub) HandleWebSocket(w http.ResponseWriter, r *http.Request) {
	conn, err := h.upgrader.Upgrade(w, r, nil)
	if err != nil {
		log.Printf("WebSocket upgrade error: %v", err)
		return
	}

	client := &WSClient{
		hub:  h,
		conn: conn,
		send: make(chan []byte, 256),
	}

	h.register <- client

	// Start writer and reader goroutines
	go h.clientWriter(client)
	go h.clientReader(client)
}

// clientWriter handles writing messages to the WebSocket.
func (h *WSHub) clientWriter(client *WSClient) {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	defer func() {
		h.unregister <- client
		client.conn.Close()
	}()

	for {
		select {
		case message, ok := <-client.send:
			if !ok {
				// Channel closed
				client.conn.WriteMessage(websocket.CloseMessage, []byte{})
				return
			}

			client.conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
			if err := client.conn.WriteMessage(websocket.TextMessage, message); err != nil {
				return
			}

		case <-ticker.C:
			// Send ping to keep connection alive
			client.conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
			if err := client.conn.WriteMessage(websocket.PingMessage, nil); err != nil {
				return
			}
		}
	}
}

// clientReader handles reading messages from the WebSocket.
func (h *WSHub) clientReader(client *WSClient) {
	defer func() {
		h.unregister <- client
		client.conn.Close()
	}()

	client.conn.SetReadLimit(512)
	client.conn.SetReadDeadline(time.Now().Add(60 * time.Second))
	client.conn.SetPongHandler(func(string) error {
		client.conn.SetReadDeadline(time.Now().Add(60 * time.Second))
		return nil
	})

	for {
		if _, _, err := client.conn.ReadMessage(); err != nil {
			break
		}
	}
}

// ClientCount returns the number of connected clients.
func (h *WSHub) ClientCount() int {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return len(h.clients)
}
