package hub

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"

	"mofrp/pkg/crypto"
	"mofrp/pkg/protocol"
)

const (
	DefaultGracePeriod = 60 * time.Second
	DefaultTokenTTL    = 30 * time.Second
)

var (
	ErrNodeOffline   = errors.New("node is offline")
	ErrClientOffline = errors.New("client is offline")
	ErrRPCTimeout    = errors.New("rpc timeout")
)

type wsPeer struct {
	conn    *websocket.Conn
	writeMu sync.Mutex
	closed  chan struct{}
	once    sync.Once
}

func newWSPeer(conn *websocket.Conn) *wsPeer {
	return &wsPeer{
		conn:   conn,
		closed: make(chan struct{}),
	}
}

func (p *wsPeer) Send(env *protocol.Envelope) error {
	return p.SendWithTimeout(env, 10*time.Second)
}

func (p *wsPeer) SendWithTimeout(env *protocol.Envelope, timeout time.Duration) error {
	p.writeMu.Lock()
	defer p.writeMu.Unlock()
	_ = p.conn.SetWriteDeadline(time.Now().Add(timeout))
	return p.conn.WriteJSON(env)
}

func (p *wsPeer) SendCloseFrame(reason string, timeout time.Duration) {
	p.writeMu.Lock()
	defer p.writeMu.Unlock()
	deadline := time.Now().Add(timeout)
	_ = p.conn.SetWriteDeadline(deadline)
	_ = p.conn.WriteControl(
		websocket.CloseMessage,
		websocket.FormatCloseMessage(websocket.CloseNormalClosure, reason),
		deadline,
	)
}

func (p *wsPeer) Close() {
	p.once.Do(func() {
		close(p.closed)
		_ = p.conn.Close()
	})
}

// ActiveFrpSession records a verified client frp Login session on a node.
type ActiveFrpSession struct {
	ClientID uint
	UserID   uint
	NodeID   uint
	RunID    string
	LoginAt  time.Time
}

// Callbacks connects Hub events to Master business services without circular imports.
type Callbacks struct {
	OnNodeConnected    func(nodeID uint)
	OnNodeDisconnected func(nodeID uint)
	OnClientConnected  func(clientID uint, ip string)
	OnClientGrace      func(clientID uint)
	OnClientOffline    func(clientID uint)
}

// Hub manages all active WebSocket sessions (Nodes, Clients, UI viewers),
// short-lived one-time connection tokens, and the 60s grace-period interlock.
type Hub struct {
	Tokens      *crypto.OneTimeTokenManager
	GracePeriod time.Duration
	Callbacks   Callbacks

	mu             sync.RWMutex
	nodes          map[uint]*wsPeer
	clients        map[uint]*wsPeer
	uiPeers        map[*wsPeer]uint // peer -> userID
	graceTimers    map[uint]*time.Timer
	activeSessions map[uint]map[uint]string // clientID -> (nodeID -> runID)
	syncRev        int64

	rpcMu      sync.Mutex
	nodeRPCs   map[string]chan protocol.RPCReply
	nodeRPCSeq atomic.Uint64
}

func NewHub(tokenSecret string, gracePeriod time.Duration) *Hub {
	if gracePeriod <= 0 {
		gracePeriod = DefaultGracePeriod
	}
	return &Hub{
		Tokens:         crypto.NewOneTimeTokenManager(tokenSecret, DefaultTokenTTL),
		GracePeriod:    gracePeriod,
		nodes:          make(map[uint]*wsPeer),
		clients:        make(map[uint]*wsPeer),
		uiPeers:        make(map[*wsPeer]uint),
		graceTimers:    make(map[uint]*time.Timer),
		activeSessions: make(map[uint]map[uint]string),
		nodeRPCs:       make(map[string]chan protocol.RPCReply),
	}
}

func (h *Hub) NextRevision() int64 {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.syncRev++
	return h.syncRev
}

// --- Node management ---

func (h *Hub) RegisterNode(nodeID uint, conn *websocket.Conn) *wsPeer {
	peer := newWSPeer(conn)
	h.mu.Lock()
	if old, ok := h.nodes[nodeID]; ok {
		old.Close()
	}
	h.nodes[nodeID] = peer
	h.mu.Unlock()

	if h.Callbacks.OnNodeConnected != nil {
		h.Callbacks.OnNodeConnected(nodeID)
	}
	h.BroadcastUI(protocol.TypeUINodeStatus, map[string]any{"node_id": nodeID, "status": "online"})
	return peer
}

func (h *Hub) UnregisterNode(nodeID uint, peer *wsPeer) {
	peer.Close()
	h.mu.Lock()
	removed := false
	if cur, ok := h.nodes[nodeID]; ok && cur == peer {
		delete(h.nodes, nodeID)
		removed = true
	}
	h.mu.Unlock()

	if removed {
		if h.Callbacks.OnNodeDisconnected != nil {
			h.Callbacks.OnNodeDisconnected(nodeID)
		}
		h.BroadcastUI(protocol.TypeUINodeStatus, map[string]any{"node_id": nodeID, "status": "offline"})
	}
}

func (h *Hub) IsNodeOnline(nodeID uint) bool {
	h.mu.RLock()
	defer h.mu.RUnlock()
	_, ok := h.nodes[nodeID]
	return ok
}

func (h *Hub) SendToNode(nodeID uint, msgType string, payload any) error {
	h.mu.RLock()
	peer, ok := h.nodes[nodeID]
	h.mu.RUnlock()
	if !ok {
		return ErrNodeOffline
	}
	env, err := protocol.NewEnvelope(msgType, "", payload)
	if err != nil {
		return err
	}
	return peer.Send(env)
}

// CallNodeRPC sends a request over the Node WebSocket and awaits a matching TypeRPCReply.
func (h *Hub) CallNodeRPC(nodeID uint, msgType string, payload any, out any) error {
	h.mu.RLock()
	peer, ok := h.nodes[nodeID]
	h.mu.RUnlock()
	if !ok {
		return ErrNodeOffline
	}

	reqID := fmt.Sprintf("m%d", h.nodeRPCSeq.Add(1))
	ch := make(chan protocol.RPCReply, 1)
	h.rpcMu.Lock()
	h.nodeRPCs[reqID] = ch
	h.rpcMu.Unlock()
	defer func() {
		h.rpcMu.Lock()
		delete(h.nodeRPCs, reqID)
		h.rpcMu.Unlock()
	}()

	env, err := protocol.NewEnvelope(msgType, reqID, payload)
	if err != nil {
		return err
	}
	if err := peer.Send(env); err != nil {
		return err
	}

	select {
	case rep := <-ch:
		if !rep.OK {
			return errors.New(rep.Error)
		}
		if out != nil && len(rep.Data) > 0 {
			return json.Unmarshal(rep.Data, out)
		}
		return nil
	case <-peer.closed:
		return ErrNodeOffline
	case <-time.After(6 * time.Second):
		return ErrRPCTimeout
	}
}

// DeliverNodeReply routes a TypeRPCReply received from a Node back to the waiting CallNodeRPC caller.
func (h *Hub) DeliverNodeReply(reqID string, rep protocol.RPCReply) {
	if reqID == "" {
		return
	}
	h.rpcMu.Lock()
	ch, ok := h.nodeRPCs[reqID]
	h.rpcMu.Unlock()
	if ok {
		select {
		case ch <- rep:
		default:
		}
	}
}

func (h *Hub) ReplyToPeer(peer *wsPeer, reqID string, ok bool, errMsg string, data any) error {
	var raw json.RawMessage
	if data != nil {
		b, err := json.Marshal(data)
		if err != nil {
			return err
		}
		raw = b
	}
	env, err := protocol.NewEnvelope(protocol.TypeRPCReply, reqID, protocol.RPCReply{
		OK:    ok,
		Error: errMsg,
		Data:  raw,
	})
	if err != nil {
		return err
	}
	return peer.Send(env)
}

// --- Client management + 60s Grace Period Interlock ---

func (h *Hub) RegisterClient(clientID uint, ip string, conn *websocket.Conn) *wsPeer {
	peer := newWSPeer(conn)
	var old *wsPeer
	h.mu.Lock()
	if prev, ok := h.clients[clientID]; ok {
		old = prev
	}
	if timer, ok := h.graceTimers[clientID]; ok {
		timer.Stop()
		delete(h.graceTimers, clientID)
	}
	h.clients[clientID] = peer
	h.mu.Unlock()

	if old != nil {
		go func(prev *wsPeer) {
			if env, err := protocol.NewEnvelope(protocol.TypeForceDisconnect, "", protocol.ForceDisconnectPayload{
				Reason:   "same device connected from another session",
				Revoked:  false,
				Replaced: true,
			}); err == nil {
				_ = prev.SendWithTimeout(env, 2*time.Second)
				prev.SendCloseFrame("replaced", time.Second)
			}
			select {
			case <-prev.closed:
			case <-time.After(100 * time.Millisecond):
			}
			prev.Close()
		}(old)
	}

	if h.Callbacks.OnClientConnected != nil {
		h.Callbacks.OnClientConnected(clientID, ip)
	}
	h.BroadcastUI(protocol.TypeUIClientStatus, map[string]any{"client_id": clientID, "status": "online"})
	return peer
}

func (h *Hub) UnregisterClient(clientID uint, peer *wsPeer) {
	peer.Close()
	h.mu.Lock()
	cur, ok := h.clients[clientID]
	if !ok || cur != peer {
		h.mu.Unlock()
		return
	}
	delete(h.clients, clientID)

	hasFrpSessions := len(h.activeSessions[clientID]) > 0
	if hasFrpSessions && h.GracePeriod > 0 {
		if oldTimer, exists := h.graceTimers[clientID]; exists {
			oldTimer.Stop()
		}
		h.graceTimers[clientID] = time.AfterFunc(h.GracePeriod, func() {
			h.onGraceExpired(clientID)
		})
		h.mu.Unlock()

		if h.Callbacks.OnClientGrace != nil {
			h.Callbacks.OnClientGrace(clientID)
		}
		h.BroadcastUI(protocol.TypeUIClientStatus, map[string]any{"client_id": clientID, "status": "grace"})
		return
	}
	h.mu.Unlock()

	if h.Callbacks.OnClientOffline != nil {
		h.Callbacks.OnClientOffline(clientID)
	}
	h.BroadcastUI(protocol.TypeUIClientStatus, map[string]any{"client_id": clientID, "status": "offline"})
}

func (h *Hub) onGraceExpired(clientID uint) {
	h.mu.Lock()
	if _, reconnected := h.clients[clientID]; reconnected {
		delete(h.graceTimers, clientID)
		h.mu.Unlock()
		return
	}
	delete(h.graceTimers, clientID)
	nodeSessions := h.activeSessions[clientID]
	delete(h.activeSessions, clientID)
	h.mu.Unlock()

	log.Printf("[hub] client %d grace period (%s) expired; kicking active node sessions", clientID, h.GracePeriod)
	for nodeID, runID := range nodeSessions {
		_ = h.SendToNode(nodeID, protocol.TypeKickClient, protocol.KickClientPayload{
			ClientID: clientID,
			UserKey:  protocol.FormatClientUserKey(clientID),
			RunID:    runID,
			Reason:   "control channel disconnected beyond grace period",
		})
	}
	if h.Callbacks.OnClientOffline != nil {
		h.Callbacks.OnClientOffline(clientID)
	}
	h.BroadcastUI(protocol.TypeUIClientStatus, map[string]any{"client_id": clientID, "status": "offline"})
}

// IsClientOnline strictly checks active WS presence (required for issuing new 30s connect tokens).
func (h *Hub) IsClientOnline(clientID uint) bool {
	h.mu.RLock()
	defer h.mu.RUnlock()
	_, ok := h.clients[clientID]
	return ok
}

// IsClientAllowedForActiveSession returns true if client is online OR within its 60s grace window.
func (h *Hub) IsClientAllowedForActiveSession(clientID uint) bool {
	h.mu.RLock()
	defer h.mu.RUnlock()
	if _, ok := h.clients[clientID]; ok {
		return true
	}
	_, inGrace := h.graceTimers[clientID]
	return inGrace
}

// RecordFrpSession tracks a verified frp client session on a node.
func (h *Hub) RecordFrpSession(clientID, nodeID uint, runID string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.activeSessions[clientID] == nil {
		h.activeSessions[clientID] = make(map[uint]string)
	}
	h.activeSessions[clientID][nodeID] = runID
}

// IsFrpSessionActive checks if (clientID, nodeID, runID) is registered and still allowed.
func (h *Hub) IsFrpSessionActive(clientID, nodeID uint, runID string) bool {
	h.mu.RLock()
	defer h.mu.RUnlock()
	if _, online := h.clients[clientID]; !online {
		if _, inGrace := h.graceTimers[clientID]; !inGrace {
			return false
		}
	}
	sessions := h.activeSessions[clientID]
	if sessions == nil {
		return false
	}
	curRunID, ok := sessions[nodeID]
	if !ok {
		return false
	}
	if runID != "" && curRunID != "" && curRunID != runID {
		return false
	}
	return true
}

func (h *Hub) SendToClient(clientID uint, msgType string, payload any) error {
	h.mu.RLock()
	peer, ok := h.clients[clientID]
	h.mu.RUnlock()
	if !ok {
		return ErrClientOffline
	}
	env, err := protocol.NewEnvelope(msgType, "", payload)
	if err != nil {
		return err
	}
	return peer.Send(env)
}

// KickClientImmediately terminates both the Client WS (if online) and all its frps sessions on every node.
func (h *Hub) KickClientImmediately(clientID uint, reason string, revoked bool) {
	h.mu.Lock()
	if timer, ok := h.graceTimers[clientID]; ok {
		timer.Stop()
		delete(h.graceTimers, clientID)
	}
	clientPeer := h.clients[clientID]
	delete(h.clients, clientID)
	nodeSessions := h.activeSessions[clientID]
	delete(h.activeSessions, clientID)

	// Also broadcast kick to all online nodes if sessions map didn't capture one yet
	allNodes := make([]uint, 0, len(h.nodes))
	for nid := range h.nodes {
		allNodes = append(allNodes, nid)
	}
	h.mu.Unlock()

	if clientPeer != nil {
		if env, err := protocol.NewEnvelope(protocol.TypeForceDisconnect, "", protocol.ForceDisconnectPayload{
			Reason:  reason,
			Revoked: revoked,
		}); err == nil {
			_ = clientPeer.Send(env)
		}
		clientPeer.Close()
	}

	kickedNodes := make(map[uint]bool)
	for nodeID, runID := range nodeSessions {
		kickedNodes[nodeID] = true
		_ = h.SendToNode(nodeID, protocol.TypeKickClient, protocol.KickClientPayload{
			ClientID: clientID,
			UserKey:  protocol.FormatClientUserKey(clientID),
			RunID:    runID,
			Reason:   reason,
		})
	}
	for _, nodeID := range allNodes {
		if kickedNodes[nodeID] {
			continue
		}
		_ = h.SendToNode(nodeID, protocol.TypeKickClient, protocol.KickClientPayload{
			ClientID: clientID,
			UserKey:  protocol.FormatClientUserKey(clientID),
			Reason:   reason,
		})
	}

	if h.Callbacks.OnClientOffline != nil {
		h.Callbacks.OnClientOffline(clientID)
	}
	h.BroadcastUI(protocol.TypeUIClientStatus, map[string]any{"client_id": clientID, "status": "offline"})
}

// KickProxy instructs a specific node to close a proxy immediately.
func (h *Hub) KickProxy(nodeID uint, proxyName, reason string) {
	_ = h.SendToNode(nodeID, protocol.TypeKickProxy, protocol.KickProxyPayload{
		ProxyName: proxyName,
		Reason:    reason,
	})
}

// --- UI Event Broadcast ---

func (h *Hub) RegisterUI(userID uint, conn *websocket.Conn) *wsPeer {
	peer := newWSPeer(conn)
	h.mu.Lock()
	h.uiPeers[peer] = userID
	h.mu.Unlock()
	return peer
}

func (h *Hub) UnregisterUI(peer *wsPeer) {
	peer.Close()
	h.mu.Lock()
	delete(h.uiPeers, peer)
	h.mu.Unlock()
}

func (h *Hub) BroadcastUI(msgType string, payload any) {
	env, err := protocol.NewEnvelope(msgType, "", payload)
	if err != nil {
		return
	}
	h.mu.RLock()
	peers := make([]*wsPeer, 0, len(h.uiPeers))
	for p := range h.uiPeers {
		peers = append(peers, p)
	}
	h.mu.RUnlock()

	for _, p := range peers {
		if err := p.Send(env); err != nil {
			h.UnregisterUI(p)
		}
	}
}

// Shutdown closes all active peer connections gracefully.
func (h *Hub) Shutdown(ctx context.Context) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, t := range h.graceTimers {
		t.Stop()
	}
	for _, p := range h.nodes {
		p.Close()
	}
	for _, p := range h.clients {
		p.Close()
	}
	for p := range h.uiPeers {
		p.Close()
	}
	_ = fmt.Sprintf("hub shutdown complete")
}
