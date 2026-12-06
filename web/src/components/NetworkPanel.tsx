import React, { useState } from "react";
import { BookOpen, Check, Copy, Globe, Network, ShieldCheck, UserPlus } from "lucide-react";
import {
  ConnectInfo,
  ModelStatus,
  Peer,
  TunnelStatus,
  connectPeer,
  setCustomTunnelUrl,
  startTunnel,
  stopTunnel
} from "../api";

interface Props {
  selfNode: Peer;
  lanUrl: string;
  peers: Peer[];
  modelStatus: ModelStatus;
  tunnel: TunnelStatus;
  connectInfo?: ConnectInfo | null;
  userName: string;
  onRefresh: () => void;
  onOpenGuide: () => void;
  onOpenWizard: () => void;
}

export const NetworkPanel: React.FC<Props> = ({
  selfNode,
  lanUrl,
  peers,
  modelStatus,
  tunnel,
  connectInfo,
  userName,
  onRefresh,
  onOpenGuide,
  onOpenWizard
}) => {
  const [peerAddr, setPeerAddr] = useState("");
  const [connectErr, setConnectErr] = useState("");
  const [customUrl, setCustomUrl] = useState("");
  const [tunnelBusy, setTunnelBusy] = useState(false);
  const [copiedUrl, setCopiedUrl] = useState(false);

  const handleManualConnect = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!peerAddr.trim()) return;
    setConnectErr("");
    try {
      await connectPeer(peerAddr.trim());
      setPeerAddr("");
      onRefresh();
    } catch (err) {
      setConnectErr(err instanceof Error ? err.message : "Не удалось подключиться");
    }
  };

  const handleStartTunnel = async () => {
    setTunnelBusy(true);
    try {
      await startTunnel(true);
      onRefresh();
    } finally {
      setTunnelBusy(false);
    }
  };

  const handleStopTunnel = async () => {
    setTunnelBusy(true);
    try {
      await stopTunnel();
      onRefresh();
    } finally {
      setTunnelBusy(false);
    }
  };

  const handleApplyCustomUrl = async (e: React.FormEvent) => {
    e.preventDefault();
    await setCustomTunnelUrl(customUrl.trim());
    onRefresh();
  };

  const handleCopy = (val: string) => {
    navigator.clipboard?.writeText(val).catch(() => {});
    setCopiedUrl(true);
    setTimeout(() => setCopiedUrl(false), 1500);
  };

  const remoteInviteUrl = tunnel.publicUrl || tunnel.vpnUrl || lanUrl;

  return (
    <div className="stage-root">
      <div className="stage-header">
        <div style={{ display: "flex", alignItems: "center", gap: 8, minWidth: 0 }}>
          <Network size={16} color="var(--accent)" />
          <strong style={{ fontSize: 14.5 }}>Сеть LAN / WAN и пиры ({peers.length + 1})</strong>
        </div>

        <div className="row-gap">
          <button className="btn sm" type="button" onClick={onOpenGuide}>
            <BookOpen size={13} />
            <span className="btn-label-desktop">Гайды</span>
          </button>
          <button className="btn sm primary" type="button" onClick={onOpenWizard}>
            <UserPlus size={13} />
            <span className="btn-label-desktop">Пригласить (QR / Код)</span>
          </button>
        </div>
      </div>

      <div className="pane-scroll">
        <div className="network-grid">
          {/* Column 1: LAN / WAN Tunnel & Access */}
          <div className="card list-stack">
            <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center", gap: 8, flexWrap: "wrap" }}>
              <h3 style={{ margin: 0, fontSize: 15, display: "flex", alignItems: "center", gap: 8 }}>
                <Globe size={16} color="var(--accent)" />
                Доступ без общего Wi-Fi (WAN / VPN)
              </h3>
              <button className="btn sm" type="button" onClick={() => handleCopy(remoteInviteUrl)}>
                {copiedUrl ? <Check size={13} color="var(--green)" /> : <Copy size={13} />}
                {copiedUrl ? "Скопировано" : "Копировать URL"}
              </button>
            </div>

            <div className="wan-box">
              <div className="mono">LAN: {lanUrl}</div>
              {tunnel.vpnUrl && (
                <div className="mono" style={{ color: "var(--green)" }}>
                  VPN / Tailscale: {tunnel.vpnUrl}
                </div>
              )}
              {tunnel.publicUrl && (
                <div className="mono" style={{ color: "var(--accent)", fontWeight: 700 }}>
                  WAN Туннель ({tunnel.provider}): {tunnel.publicUrl}
                </div>
              )}
              {connectInfo?.inviteCode && (
                <div className="invite-code-box" style={{ marginTop: 4 }}>
                  <span>
                    Код: <strong>{connectInfo.inviteCode}</strong>
                  </span>
                  <button
                    className="btn btn-xs"
                    type="button"
                    onClick={() => handleCopy(connectInfo.inviteCode)}
                  >
                    <Copy size={12} />
                  </button>
                </div>
              )}
              {(tunnel.state === "downloading" || tunnel.state === "starting") && (
                <div style={{ display: "flex", flexDirection: "column", gap: 4, marginTop: 4 }}>
                  <div className="mono">
                    {tunnel.state === "downloading"
                      ? `Автоустановка cloudflared: ${tunnel.progressPct}%`
                      : "Подключение Cloudflare Quick Tunnel..."}
                  </div>
                  <div className="progress-track">
                    <div
                      className="progress-fill"
                      style={{ width: `${Math.max(12, tunnel.progressPct)}%` }}
                    />
                  </div>
                </div>
              )}
              {tunnel.error && (
                <div style={{ color: "var(--amber)", fontSize: 12 }}>{tunnel.error}</div>
              )}
            </div>

            <div className="row-gap" style={{ flexWrap: "wrap" }}>
              {!tunnel.active ? (
                <button
                  className="btn primary sm"
                  type="button"
                  disabled={tunnelBusy || tunnel.state === "downloading" || tunnel.state === "starting"}
                  onClick={handleStartTunnel}
                >
                  {tunnel.state === "downloading"
                    ? `Скачивание cloudflared (${tunnel.progressPct}%)...`
                    : tunnelBusy || tunnel.state === "starting"
                      ? "Запуск туннеля..."
                      : "Включить интернет-доступ (1 клик)"}
                </button>
              ) : (
                <button className="btn sm" type="button" disabled={tunnelBusy} onClick={handleStopTunnel}>
                  Остановить туннель
                </button>
              )}
              <span className="mono">
                {tunnel.cloudflaredInstalled
                  ? "cloudflared установлен"
                  : "cloudflared скачается в ./data/bin автоматически"}
              </span>
            </div>

            <form className="row-gap" onSubmit={handleApplyCustomUrl}>
              <input
                className="input"
                value={customUrl}
                onChange={(e) => setCustomUrl(e.target.value)}
                placeholder="Свой URL (Tailscale / ZeroTier / ngrok)"
              />
              <button className="btn sm" type="submit">
                Указать
              </button>
            </form>
          </div>

          {/* Column 2: Mesh Nodes & Manual Add */}
          <div className="card list-stack">
            <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center", flexWrap: "wrap", gap: 8 }}>
              <h3 style={{ margin: 0, fontSize: 15, display: "flex", alignItems: "center", gap: 8 }}>
                <Network size={16} color="var(--accent)" />
                Узлы сети ({peers.length + 1})
              </h3>
              <span className="pill green">
                <ShieldCheck size={13} />
                X25519: {selfNode.fingerprint}
              </span>
            </div>

            <div className="peer-card">
              <div>
                <div style={{ fontWeight: 700, fontSize: 13.5 }}>
                  {selfNode.name} (Вы · {userName})
                </div>
                <div className="mono">
                  Port :{selfNode.port} ·{" "}
                  {selfNode.hasOllama ? `GPU Ollama (${selfNode.models.length})` : "CPU Node"}
                </div>
                {modelStatus.busy && (
                  <div style={{ fontSize: 11.5, color: "var(--amber)", marginTop: 3, fontWeight: 600 }}>
                    Занята: {modelStatus.model} — {modelStatus.activeUser}
                  </div>
                )}
              </div>
              <span className="tag">LOCAL</span>
            </div>

            {peers.map((p) => (
              <div className="peer-card" key={p.id}>
                <div>
                  <div style={{ fontWeight: 700, fontSize: 13.5 }}>{p.name}</div>
                  <div className="mono">
                    {p.baseUrl || `${p.ip}:${p.port}`} · FP: {p.fingerprint}
                  </div>
                  {p.modelStatus?.busy && (
                    <div style={{ fontSize: 11.5, color: "var(--amber)", marginTop: 3, fontWeight: 600 }}>
                      Занята: {p.modelStatus.model} — {p.modelStatus.activeUser}
                    </div>
                  )}
                </div>
                <div className="row-gap">
                  {p.connectionMode === "wan" && <span className="tag">WAN</span>}
                  <span className="tag">
                    {p.hasOllama ? `GPU (${p.models.length})` : "PEER"}
                  </span>
                </div>
              </div>
            ))}

            <form className="row-gap" onSubmit={handleManualConnect}>
              <input
                className="input"
                value={peerAddr}
                onChange={(e) => setPeerAddr(e.target.value)}
                placeholder="Код MESH-... или адрес 192.168.1.42:8765"
              />
              <button className="btn primary" type="submit">
                Добавить
              </button>
            </form>
            {connectErr && <div style={{ color: "var(--red)", fontSize: 12 }}>{connectErr}</div>}
          </div>
        </div>
      </div>
    </div>
  );
};
