package tunnel

import (
	"bufio"
	"fmt"
	"io"
	"net"
	"os/exec"
	"regexp"
	"strings"
	"sync"
)

var tryCloudflareRe = regexp.MustCompile(`https://[a-zA-Z0-9-]+\.trycloudflare\.com`)

// Status represents remote WAN / VPN reachability for cross-network collaboration without shared Wi-Fi.
type Status struct {
	Active               bool   `json:"active"`
	Provider             string `json:"provider"`
	PublicURL            string `json:"publicUrl"`
	VPNURL               string `json:"vpnUrl,omitempty"`
	CloudflaredInstalled bool   `json:"cloudflaredInstalled"`
	Error                string `json:"error,omitempty"`
}

// Manager detects virtual mesh VPNs (Tailscale/ZeroTier) and optionally runs a zero-config Cloudflare Quick Tunnel.
type Manager struct {
	mu        sync.RWMutex
	port      int
	vpnURL    string
	publicURL string
	provider  string
	lastErr   string
	cmd       *exec.Cmd
	onChange  func(Status)
}

func NewManager(port int, onChange func(Status)) *Manager {
	return &Manager{
		port:     port,
		vpnURL:   detectVPNURL(port),
		onChange: onChange,
	}
}

func (m *Manager) Status() Status {
	m.mu.RLock()
	defer m.mu.RUnlock()
	_, err := exec.LookPath("cloudflared")
	return Status{
		Active:               m.publicURL != "",
		Provider:             m.provider,
		PublicURL:            m.publicURL,
		VPNURL:               m.vpnURL,
		CloudflaredInstalled: err == nil,
		Error:                m.lastErr,
	}
}

// SetCustomURL allows specifying a Tailscale Funnel, ZeroTier, ngrok, or reverse-proxy URL manually.
func (m *Manager) SetCustomURL(raw string) (Status, error) {
	u := strings.TrimSpace(raw)
	u = strings.TrimRight(u, "/")
	if u != "" && !strings.HasPrefix(u, "http://") && !strings.HasPrefix(u, "https://") {
		u = "https://" + u
	}

	m.mu.Lock()
	m.publicURL = u
	if u != "" {
		m.provider = "custom"
	} else {
		m.provider = ""
	}
	m.lastErr = ""
	m.mu.Unlock()

	st := m.Status()
	m.emit(st)
	return st, nil
}

// Start launches `cloudflared tunnel --url http://127.0.0.1:<port>` if cloudflared is installed on PATH.
func (m *Manager) Start() (Status, error) {
	bin, err := exec.LookPath("cloudflared")
	if err != nil {
		msg := "Утилита cloudflared не найдена в PATH. Установите cloudflared (бесплатно, без аккаунта) или вставьте свой Tailscale/ZeroTier URL."
		m.mu.Lock()
		m.lastErr = msg
		m.mu.Unlock()
		st := m.Status()
		m.emit(st)
		return st, fmt.Errorf("%s", msg)
	}

	m.Stop()

	cmd := exec.Command(bin, "tunnel", "--no-autoupdate", "--url", fmt.Sprintf("http://127.0.0.1:%d", m.port))
	stdout, _ := cmd.StdoutPipe()
	stderr, _ := cmd.StderrPipe()

	if err := cmd.Start(); err != nil {
		m.mu.Lock()
		m.lastErr = err.Error()
		m.mu.Unlock()
		st := m.Status()
		m.emit(st)
		return st, err
	}

	m.mu.Lock()
	m.cmd = cmd
	m.provider = "cloudflare"
	m.lastErr = ""
	m.mu.Unlock()

	urlCh := make(chan string, 1)
	scanPipe := func(r io.Reader) {
		scanner := bufio.NewScanner(r)
		for scanner.Scan() {
			line := scanner.Text()
			if match := tryCloudflareRe.FindString(line); match != "" {
				select {
				case urlCh <- match:
				default:
				}
			}
		}
	}
	go scanPipe(stdout)
	go scanPipe(stderr)

	go func() {
		_ = cmd.Wait()
		m.mu.Lock()
		if m.cmd == cmd {
			m.cmd = nil
			m.publicURL = ""
			m.provider = ""
		}
		m.mu.Unlock()
		m.emit(m.Status())
	}()

	// Wait briefly for the generated trycloudflare URL, or let background reader update it
	go func() {
		if found := <-urlCh; found != "" {
			m.mu.Lock()
			if m.cmd == cmd {
				m.publicURL = found
				m.lastErr = ""
			}
			m.mu.Unlock()
			m.emit(m.Status())
		}
	}()

	return m.Status(), nil
}

// Stop terminates any running cloudflared process and clears the public tunnel URL.
func (m *Manager) Stop() Status {
	m.mu.Lock()
	if m.cmd != nil && m.cmd.Process != nil {
		_ = m.cmd.Process.Kill()
	}
	m.cmd = nil
	m.publicURL = ""
	m.provider = ""
	m.lastErr = ""
	m.mu.Unlock()

	st := m.Status()
	m.emit(st)
	return st
}

func (m *Manager) emit(st Status) {
	if m.onChange != nil {
		m.onChange(st)
	}
}

// detectVPNURL checks for Tailscale CGNAT (100.64.0.0/10) or ZeroTier interfaces for direct mesh access without shared Wi-Fi.
func detectVPNURL(port int) string {
	_, cgNet, _ := net.ParseCIDR("100.64.0.0/10")
	ifaces, err := net.Interfaces()
	if err != nil {
		return ""
	}
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		name := strings.ToLower(iface.Name)
		isVPNName := strings.Contains(name, "tailscale") || strings.Contains(name, "zerotier") || strings.Contains(name, "wg")
		addrs, _ := iface.Addrs()
		for _, a := range addrs {
			ipNet, ok := a.(*net.IPNet)
			if !ok {
				continue
			}
			ip4 := ipNet.IP.To4()
			if ip4 == nil || ip4.IsLoopback() || ip4.IsLinkLocalUnicast() {
				continue
			}
			if (cgNet != nil && cgNet.Contains(ip4)) || isVPNName {
				return fmt.Sprintf("http://%s:%d", ip4.String(), port)
			}
		}
	}
	return ""
}
