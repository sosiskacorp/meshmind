package discovery

import (
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

const BeaconPort = 48291

// Peer represents a MeshMind node discovered in the local network or connected manually.
type Peer struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	IP          string    `json:"ip"`
	Port        int       `json:"port"`
	PublicKey   string    `json:"publicKey"`
	Fingerprint string    `json:"fingerprint"`
	HasOllama   bool      `json:"hasOllama"`
	Models      []string  `json:"models"`
	LastSeen    time.Time `json:"lastSeen"`
	Manual      bool      `json:"manual"`
}

type beaconPacket struct {
	Type        string   `json:"type"`
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Port        int      `json:"port"`
	PublicKey   string   `json:"publicKey"`
	Fingerprint string   `json:"fingerprint"`
	HasOllama   bool     `json:"hasOllama"`
	Models      []string `json:"models"`
}

// Manager handles UDP LAN beacons and manual peer registration.
type Manager struct {
	mu       sync.RWMutex
	self     Peer
	peers    map[string]Peer
	onChange func([]Peer)
}

func NewManager(self Peer, onChange func([]Peer)) *Manager {
	return &Manager{
		self:     self,
		peers:    make(map[string]Peer),
		onChange: onChange,
	}
}

// UpdateSelf updates local node metadata (e.g., detected Ollama models).
func (m *Manager) UpdateSelf(hasOllama bool, models []string) {
	m.mu.Lock()
	m.self.HasOllama = hasOllama
	m.self.Models = models
	m.mu.Unlock()
}

// Self returns a snapshot of the local node info.
func (m *Manager) Self() Peer {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.self
}

// Peers returns all active peers (excluding expired non-manual ones).
func (m *Manager) Peers() []Peer {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]Peer, 0, len(m.peers))
	for _, p := range m.peers {
		out = append(out, p)
	}
	return out
}

// GetPeer looks up an active peer by ID.
func (m *Manager) GetPeer(id string) (Peer, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	p, ok := m.peers[id]
	return p, ok
}

// ConnectManual queries a remote MeshMind node over HTTP to register it even when Wi-Fi blocks UDP broadcast.
func (m *Manager) ConnectManual(address string) (Peer, error) {
	addr := strings.TrimSpace(address)
	addr = strings.TrimPrefix(addr, "http://")
	addr = strings.TrimPrefix(addr, "https://")
	addr = strings.TrimSuffix(addr, "/")

	client := &http.Client{Timeout: 3 * time.Second}
	resp, err := client.Get("http://" + addr + "/api/status")
	if err != nil {
		return Peer{}, fmt.Errorf("connect %s: %w", addr, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return Peer{}, fmt.Errorf("peer returned HTTP %d", resp.StatusCode)
	}

	var status struct {
		Node Peer `json:"node"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&status); err != nil {
		return Peer{}, err
	}
	if status.Node.ID == "" || status.Node.ID == m.self.ID {
		return Peer{}, fmt.Errorf("invalid or self node")
	}

	host, _, err := net.SplitHostPort(addr)
	if err == nil && host != "" {
		status.Node.IP = host
	}
	status.Node.LastSeen = time.Now()
	status.Node.Manual = true

	m.upsertPeer(status.Node)
	return status.Node, nil
}

// Start launches the UDP discovery listener, broadcast sender, and stale-peer reaper.
func (m *Manager) Start(stopCh <-chan struct{}) {
	// Listener socket (falls back gracefully if another local instance already holds BeaconPort)
	go func() {
		addr := &net.UDPAddr{IP: net.IPv4zero, Port: BeaconPort}
		conn, err := net.ListenUDP("udp4", addr)
		if err != nil {
			return
		}
		defer conn.Close()

		buf := make([]byte, 4096)
		for {
			select {
			case <-stopCh:
				return
			default:
			}
			_ = conn.SetReadDeadline(time.Now().Add(1500 * time.Millisecond))
			n, remoteAddr, err := conn.ReadFromUDP(buf)
			if err != nil {
				continue
			}
			var pkt beaconPacket
			if err := json.Unmarshal(buf[:n], &pkt); err != nil || pkt.Type != "meshmind-beacon-v1" {
				continue
			}
			if pkt.ID == "" || pkt.ID == m.self.ID {
				continue
			}
			m.upsertPeer(Peer{
				ID:          pkt.ID,
				Name:        pkt.Name,
				IP:          remoteAddr.IP.String(),
				Port:        pkt.Port,
				PublicKey:   pkt.PublicKey,
				Fingerprint: pkt.Fingerprint,
				HasOllama:   pkt.HasOllama,
				Models:      pkt.Models,
				LastSeen:    time.Now(),
			})
		}
	}()

	// Broadcaster + reaper
	go func() {
		conn, err := net.DialUDP("udp4", nil, &net.UDPAddr{IP: net.IPv4bcast, Port: BeaconPort})
		if err == nil {
			defer conn.Close()
		}

		ticker := time.NewTicker(2500 * time.Millisecond)
		defer ticker.Stop()

		sendBeacon := func() {
			if conn == nil {
				return
			}
			self := m.Self()
			pkt := beaconPacket{
				Type:        "meshmind-beacon-v1",
				ID:          self.ID,
				Name:        self.Name,
				Port:        self.Port,
				PublicKey:   self.PublicKey,
				Fingerprint: self.Fingerprint,
				HasOllama:   self.HasOllama,
				Models:      self.Models,
			}
			if raw, err := json.Marshal(pkt); err == nil {
				_, _ = conn.Write(raw)
			}
		}

		sendBeacon()
		for {
			select {
			case <-ticker.C:
				sendBeacon()
				m.reapStale(12 * time.Second)
			case <-stopCh:
				return
			}
		}
	}()
}

func (m *Manager) upsertPeer(p Peer) {
	m.mu.Lock()
	m.peers[p.ID] = p
	list := make([]Peer, 0, len(m.peers))
	for _, item := range m.peers {
		list = append(list, item)
	}
	m.mu.Unlock()
	if m.onChange != nil {
		m.onChange(list)
	}
}

func (m *Manager) reapStale(ttl time.Duration) {
	now := time.Now()
	m.mu.Lock()
	changed := false
	for id, p := range m.peers {
		if !p.Manual && now.Sub(p.LastSeen) > ttl {
			delete(m.peers, id)
			changed = true
		}
	}
	var list []Peer
	if changed {
		for _, item := range m.peers {
			list = append(list, item)
		}
	}
	m.mu.Unlock()
	if changed && m.onChange != nil {
		m.onChange(list)
	}
}
