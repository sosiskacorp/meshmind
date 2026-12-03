package discovery

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"meshmind/internal/ai"
)

const BeaconPort = 48291

// Peer represents a MeshMind node discovered in LAN or connected remotely over WAN/VPN.
type Peer struct {
	ID             string          `json:"id"`
	Name           string          `json:"name"`
	IP             string          `json:"ip"`
	Port           int             `json:"port"`
	BaseURL        string          `json:"baseUrl"`
	ConnectionMode string          `json:"connectionMode"`
	PublicKey      string          `json:"publicKey"`
	Fingerprint    string          `json:"fingerprint"`
	HasOllama      bool            `json:"hasOllama"`
	Models         []string        `json:"models"`
	ModelStatus    *ai.ModelStatus `json:"modelStatus,omitempty"`
	LastSeen       time.Time       `json:"lastSeen"`
	Manual         bool            `json:"manual"`
}

type beaconPacket struct {
	Type        string          `json:"type"`
	ID          string          `json:"id"`
	Name        string          `json:"name"`
	Port        int             `json:"port"`
	PublicKey   string          `json:"publicKey"`
	Fingerprint string          `json:"fingerprint"`
	HasOllama   bool            `json:"hasOllama"`
	Models      []string        `json:"models"`
	ModelStatus *ai.ModelStatus `json:"modelStatus,omitempty"`
}

// Manager handles UDP LAN beacons and manual LAN/WAN peer registration.
type Manager struct {
	mu       sync.RWMutex
	self     Peer
	peers    map[string]Peer
	onChange func([]Peer)
}

func NewManager(self Peer, onChange func([]Peer)) *Manager {
	if self.ConnectionMode == "" {
		self.ConnectionMode = "lan"
	}
	return &Manager{
		self:     self,
		peers:    make(map[string]Peer),
		onChange: onChange,
	}
}

// UpdateSelf updates local node metadata (detected Ollama models & live GPU busy state).
func (m *Manager) UpdateSelf(hasOllama bool, models []string, modelStatus ai.ModelStatus) {
	m.mu.Lock()
	m.self.HasOllama = hasOllama
	m.self.Models = models
	stCopy := modelStatus
	m.self.ModelStatus = &stCopy
	m.mu.Unlock()
}

// Self returns a snapshot of the local node info.
func (m *Manager) Self() Peer {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.self
}

// Peers returns all active peers.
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

// ResolvePeerURL returns the HTTP/HTTPS base URL for contacting a peer.
func ResolvePeerURL(p Peer) string {
	if p.BaseURL != "" {
		return strings.TrimRight(p.BaseURL, "/")
	}
	return fmt.Sprintf("http://%s:%d", p.IP, p.Port)
}

// ConnectManual accepts a MESH-... invite code, full ?peer=... URL, HTTPS tunnel URL, or LAN IP:port.
func (m *Manager) ConnectManual(address string) (Peer, error) {
	raw := strings.TrimSpace(address)
	if raw == "" {
		return Peer{}, fmt.Errorf("вставьте код приглашения MESH-... или адрес узла")
	}

	// Decode MESH-<base64url> invite codes seamlessly
	if len(raw) > 5 && strings.EqualFold(raw[:5], "MESH-") {
		decoded, err := base64.RawURLEncoding.DecodeString(strings.TrimSpace(raw[5:]))
		if err != nil {
			return Peer{}, fmt.Errorf("некорректный код приглашения MESH-")
		}
		raw = string(decoded)
	}

	// Extract ?peer=... or ?invite=... if user pasted a shareable link
	if parsedShare, err := url.Parse(raw); err == nil {
		q := parsedShare.Query()
		if p := q.Get("peer"); p != "" {
			raw = p
		} else if inv := q.Get("invite"); inv != "" && len(inv) > 5 && strings.EqualFold(inv[:5], "MESH-") {
			if dec, decErr := base64.RawURLEncoding.DecodeString(inv[5:]); decErr == nil {
				raw = string(dec)
			}
		}
	}

	raw = strings.TrimRight(strings.TrimSpace(raw), "/")
	if !strings.HasPrefix(raw, "http://") && !strings.HasPrefix(raw, "https://") {
		if strings.Contains(raw, ".trycloudflare.com") || strings.Contains(raw, ".ngrok") {
			raw = "https://" + raw
		} else {
			raw = "http://" + raw
		}
	}

	parsedURL, err := url.Parse(raw)
	if err != nil || parsedURL.Host == "" {
		return Peer{}, fmt.Errorf("некорректный адрес: %s", address)
	}
	baseURL := parsedURL.Scheme + "://" + parsedURL.Host

	client := &http.Client{Timeout: 5 * time.Second}
	resp, err := client.Get(baseURL + "/api/status")
	if err != nil {
		return Peer{}, fmt.Errorf("не удалось подключиться к %s: %w", baseURL, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return Peer{}, fmt.Errorf("узел вернул HTTP %d", resp.StatusCode)
	}

	var status struct {
		Node Peer `json:"node"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&status); err != nil {
		return Peer{}, err
	}
	if status.Node.ID == "" || status.Node.ID == m.self.ID {
		return Peer{}, fmt.Errorf("некорректный узел или попытка подключить самого себя")
	}

	host := parsedURL.Hostname()
	if host != "" {
		status.Node.IP = host
	}
	status.Node.BaseURL = baseURL
	if parsedURL.Scheme == "https" || strings.Contains(host, "trycloudflare") || strings.Contains(host, "ngrok") {
		status.Node.ConnectionMode = "wan"
	} else {
		status.Node.ConnectionMode = "lan"
	}
	status.Node.LastSeen = time.Now()
	status.Node.Manual = true

	m.upsertPeer(status.Node)
	return status.Node, nil
}

// Start launches the UDP discovery listener, broadcast sender, and stale-peer reaper.
func (m *Manager) Start(stopCh <-chan struct{}) {
	go func() {
		addr := &net.UDPAddr{IP: net.IPv4zero, Port: BeaconPort}
		conn, err := net.ListenUDP("udp4", addr)
		if err != nil {
			return
		}
		defer conn.Close()

		buf := make([]byte, 8192)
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
			ipStr := remoteAddr.IP.String()
			m.upsertPeer(Peer{
				ID:             pkt.ID,
				Name:           pkt.Name,
				IP:             ipStr,
				Port:           pkt.Port,
				BaseURL:        fmt.Sprintf("http://%s:%d", ipStr, pkt.Port),
				ConnectionMode: "lan",
				PublicKey:      pkt.PublicKey,
				Fingerprint:    pkt.Fingerprint,
				HasOllama:      pkt.HasOllama,
				Models:         pkt.Models,
				ModelStatus:    pkt.ModelStatus,
				LastSeen:       time.Now(),
			})
		}
	}()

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
				ModelStatus: self.ModelStatus,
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
