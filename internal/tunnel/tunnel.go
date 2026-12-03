package tunnel

import (
	"bufio"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"time"
)

var tryCloudflareRe = regexp.MustCompile(`https://[a-zA-Z0-9-]+\.trycloudflare\.com`)

// Status represents remote WAN / VPN reachability & 1-click tunnel progress.
type Status struct {
	Active               bool   `json:"active"`
	State                string `json:"state"`
	ProgressPct          int    `json:"progressPct"`
	Provider             string `json:"provider"`
	PublicURL            string `json:"publicUrl"`
	VPNURL               string `json:"vpnUrl,omitempty"`
	CloudflaredInstalled bool   `json:"cloudflaredInstalled"`
	Error                string `json:"error,omitempty"`
}

// Manager detects virtual mesh VPNs (Tailscale/ZeroTier), auto-downloads cloudflared if requested,
// and manages a 1-click Cloudflare Quick Tunnel.
type Manager struct {
	mu          sync.RWMutex
	port        int
	binDir      string
	vpnURL      string
	publicURL   string
	provider    string
	state       string
	progressPct int
	lastErr     string
	cmd         *exec.Cmd
	onChange    func(Status)
}

func NewManager(port int, binDir string, onChange func(Status)) *Manager {
	return &Manager{
		port:     port,
		binDir:   binDir,
		vpnURL:   detectVPNURL(port),
		state:    "idle",
		onChange: onChange,
	}
}

func (m *Manager) localBinPath() string {
	name := "cloudflared"
	if runtime.GOOS == "windows" {
		name = "cloudflared.exe"
	}
	if m.binDir == "" {
		return ""
	}
	return filepath.Join(m.binDir, name)
}

func (m *Manager) findBinary() string {
	if lp := m.localBinPath(); lp != "" {
		if info, err := os.Stat(lp); err == nil && !info.IsDir() && info.Size() > 1024*1024 {
			return lp
		}
	}
	if p, err := exec.LookPath("cloudflared"); err == nil {
		return p
	}
	return ""
}

func (m *Manager) Status() Status {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return Status{
		Active:               m.publicURL != "",
		State:                m.state,
		ProgressPct:          m.progressPct,
		Provider:             m.provider,
		PublicURL:            m.publicURL,
		VPNURL:               m.vpnURL,
		CloudflaredInstalled: m.findBinary() != "",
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
		m.state = "active"
		m.progressPct = 100
	} else {
		m.provider = ""
		m.state = "idle"
		m.progressPct = 0
	}
	m.lastErr = ""
	m.mu.Unlock()

	st := m.Status()
	m.emit(st)
	return st, nil
}

// Start launches Cloudflare Quick Tunnel, auto-downloading cloudflared into ./data/bin if missing and autoDownload=true.
func (m *Manager) Start(autoDownload bool) (Status, error) {
	if bin := m.findBinary(); bin != "" {
		return m.launchBinary(bin)
	}

	if !autoDownload {
		msg := "cloudflared не найден. Нажмите кнопку автоустановки или вставьте свой Tailscale/HTTPS URL."
		m.mu.Lock()
		m.state = "error"
		m.lastErr = msg
		m.mu.Unlock()
		st := m.Status()
		m.emit(st)
		return st, fmt.Errorf("%s", msg)
	}

	dlURL := cloudflaredDownloadURL()
	if dlURL == "" {
		msg := "Автоскачивание cloudflared не поддерживается на этой ОС. Используйте Tailscale/ZeroTier или установите cloudflared вручную."
		m.mu.Lock()
		m.state = "error"
		m.lastErr = msg
		m.mu.Unlock()
		st := m.Status()
		m.emit(st)
		return st, fmt.Errorf("%s", msg)
	}

	m.mu.Lock()
	if m.state == "downloading" || m.state == "starting" {
		m.mu.Unlock()
		return m.Status(), nil
	}
	m.state = "downloading"
	m.progressPct = 5
	m.lastErr = ""
	m.provider = "cloudflare"
	m.mu.Unlock()
	m.emit(m.Status())

	go func() {
		binPath, err := m.downloadCloudflared(dlURL)
		if err != nil {
			m.mu.Lock()
			m.state = "error"
			m.progressPct = 0
			m.lastErr = "Ошибка скачивания cloudflared: " + err.Error()
			m.mu.Unlock()
			m.emit(m.Status())
			return
		}
		_, _ = m.launchBinary(binPath)
	}()

	return m.Status(), nil
}

func (m *Manager) downloadCloudflared(dlURL string) (string, error) {
	if err := os.MkdirAll(m.binDir, 0o755); err != nil {
		return "", err
	}
	target := m.localBinPath()
	tmp := target + ".downloading"

	client := &http.Client{Timeout: 5 * time.Minute}
	resp, err := client.Get(dlURL)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("HTTP %d", resp.StatusCode)
	}

	out, err := os.Create(tmp)
	if err != nil {
		return "", err
	}

	total := resp.ContentLength
	var downloaded int64
	buf := make([]byte, 64*1024)
	lastPct := 5

	for {
		n, readErr := resp.Body.Read(buf)
		if n > 0 {
			if _, wErr := out.Write(buf[:n]); wErr != nil {
				_ = out.Close()
				_ = os.Remove(tmp)
				return "", wErr
			}
			downloaded += int64(n)
			if total > 0 {
				pct := int((downloaded * 90) / total) + 5
				if pct > 95 {
					pct = 95
				}
				if pct-lastPct >= 7 {
					lastPct = pct
					m.mu.Lock()
					m.progressPct = pct
					m.mu.Unlock()
					m.emit(m.Status())
				}
			}
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			_ = out.Close()
			_ = os.Remove(tmp)
			return "", readErr
		}
	}
	if err := out.Close(); err != nil {
		_ = os.Remove(tmp)
		return "", err
	}
	_ = os.Chmod(tmp, 0o755)
	if err := os.Rename(tmp, target); err != nil {
		_ = os.Remove(tmp)
		return "", err
	}
	return target, nil
}

func (m *Manager) launchBinary(bin string) (Status, error) {
	m.Stop()

	m.mu.Lock()
	m.state = "starting"
	m.progressPct = 95
	m.provider = "cloudflare"
	m.lastErr = ""
	m.mu.Unlock()
	m.emit(m.Status())

	cmd := exec.Command(bin, "tunnel", "--no-autoupdate", "--url", fmt.Sprintf("http://127.0.0.1:%d", m.port))
	stdout, _ := cmd.StdoutPipe()
	stderr, _ := cmd.StderrPipe()

	if err := cmd.Start(); err != nil {
		m.mu.Lock()
		m.state = "error"
		m.progressPct = 0
		m.lastErr = err.Error()
		m.mu.Unlock()
		st := m.Status()
		m.emit(st)
		return st, err
	}

	m.mu.Lock()
	m.cmd = cmd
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
			if m.state != "error" {
				m.state = "idle"
			}
			m.progressPct = 0
		}
		m.mu.Unlock()
		m.emit(m.Status())
	}()

	go func() {
		select {
		case found := <-urlCh:
			if found != "" {
				m.mu.Lock()
				if m.cmd == cmd {
					m.publicURL = found
					m.state = "active"
					m.progressPct = 100
					m.lastErr = ""
				}
				m.mu.Unlock()
				m.emit(m.Status())
			}
		case <-time.After(25 * time.Second):
			m.mu.Lock()
			if m.cmd == cmd && m.publicURL == "" {
				m.state = "error"
				m.lastErr = "Туннель не выдал URL за 25 сек. Проверьте интернет или используйте Tailscale."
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
	m.state = "idle"
	m.progressPct = 0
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

func cloudflaredDownloadURL() string {
	const base = "https://github.com/cloudflare/cloudflared/releases/latest/download/"
	switch runtime.GOOS {
	case "windows":
		if runtime.GOARCH == "amd64" {
			return base + "cloudflared-windows-amd64.exe"
		}
		if runtime.GOARCH == "386" {
			return base + "cloudflared-windows-386.exe"
		}
	case "linux":
		if runtime.GOARCH == "amd64" {
			return base + "cloudflared-linux-amd64"
		}
		if runtime.GOARCH == "arm64" {
			return base + "cloudflared-linux-arm64"
		}
	}
	return ""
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
