import React, { useState } from "react";
import {
  Check,
  Copy,
  Download,
  Globe,
  HardDriveUpload,
  MessageSquare,
  Network,
  ShieldCheck
} from "lucide-react";
import {
  ChatMessage,
  ConnectInfo,
  ModelStatus,
  Peer,
  TunnelStatus,
  VaultFile,
  connectPeer,
  setCustomTunnelUrl,
  startTunnel,
  stopTunnel,
  uploadFile
} from "../api";

interface Props {
  selfNode: Peer;
  lanUrl: string;
  peers: Peer[];
  files: VaultFile[];
  chatLog: ChatMessage[];
  modelStatus: ModelStatus;
  tunnel: TunnelStatus;
  connectInfo?: ConnectInfo | null;
  userName: string;
  activeSessionName: string;
  onSendChat: (text: string) => void;
  onRefresh: () => void;
  onOpenGuide: () => void;
  onOpenWizard?: () => void;
}

export const MeshPeers: React.FC<Props> = ({
  selfNode,
  lanUrl,
  peers,
  files,
  chatLog,
  modelStatus,
  tunnel,
  connectInfo,
  userName,
  activeSessionName,
  onSendChat,
  onRefresh,
  onOpenGuide,
  onOpenWizard
}) => {
  const [peerAddr, setPeerAddr] = useState("");
  const [connectErr, setConnectErr] = useState("");
  const [customUrl, setCustomUrl] = useState("");
  const [tunnelBusy, setTunnelBusy] = useState(false);
  const [copiedUrl, setCopiedUrl] = useState(false);
  const [chatText, setChatText] = useState("");
  const [uploading, setUploading] = useState(false);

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

  const handleUpload = async (file: File | undefined) => {
    if (!file) return;
    setUploading(true);
    try {
      await uploadFile(file, userName || selfNode.name);
      onRefresh();
    } finally {
      setUploading(false);
    }
  };

  const formatSize = (bytes: number) => {
    if (bytes < 1024) return `${bytes} B`;
    if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`;
    return `${(bytes / (1024 * 1024)).toFixed(2)} MB`;
  };

  const remoteInviteUrl = tunnel.publicUrl || tunnel.vpnUrl || lanUrl;

  return (
    <div className="mesh-layout">
      <div style={{ display: "flex", flexDirection: "column", gap: 16 }}>
        <div className="card list-stack">
          <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center", gap: 8, flexWrap: "wrap" }}>
            <h3 style={{ margin: 0, fontSize: 15, display: "flex", alignItems: "center", gap: 8 }}>
              <Globe size={16} color="var(--accent)" />
              Доступ без общего Wi-Fi (WAN / VPN)
            </h3>
            <div className="row-gap">
              {onOpenWizard && (
                <button className="btn sm primary" type="button" onClick={onOpenWizard}>
                  Подключить друга
                </button>
              )}
              <button className="btn sm" type="button" onClick={onOpenGuide}>
                Инструкции
              </button>
              <button className="btn sm" type="button" onClick={() => handleCopy(remoteInviteUrl)}>
                {copiedUrl ? <Check size={13} color="var(--green)" /> : <Copy size={13} />}
                {copiedUrl ? "Скопировано" : "Копировать"}
              </button>
            </div>
          </div>

          <div className="wan-box">
            <div className="mono">LAN: {lanUrl}</div>
            {tunnel.vpnUrl && <div className="mono" style={{ color: "var(--green)" }}>VPN / Tailscale: {tunnel.vpnUrl}</div>}
            {tunnel.publicUrl && (
              <div className="mono" style={{ color: "var(--accent)", fontWeight: 700 }}>
                WAN Туннель ({tunnel.provider}): {tunnel.publicUrl}
              </div>
            )}
            {connectInfo?.inviteCode && (
              <div className="invite-code-box" style={{ marginTop: 4 }}>
                <span>Код приглашения: <strong>{connectInfo.inviteCode}</strong></span>
                <button className="btn btn-xs" type="button" onClick={() => handleCopy(connectInfo.inviteCode)}>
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
                  <div className="progress-fill" style={{ width: `${Math.max(12, tunnel.progressPct)}%` }} />
                </div>
              </div>
            )}
            {tunnel.error && <div style={{ color: "var(--amber)", fontSize: 12 }}>{tunnel.error}</div>}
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
                    : "Включить интернет-доступ (1 клик · 0 ₽)"}
              </button>
            ) : (
              <button className="btn sm" type="button" disabled={tunnelBusy} onClick={handleStopTunnel}>
                Остановить туннель
              </button>
            )}
            <span className="mono">
              {tunnel.cloudflaredInstalled
                ? "cloudflared установлен — готов к запуску"
                : "Нет cloudflared? При нажатии MeshMind сам скачает официальный бинарник в ./data/bin"}
            </span>
          </div>

          <form className="row-gap" onSubmit={handleApplyCustomUrl}>
            <input
              className="input"
              value={customUrl}
              onChange={(e) => setCustomUrl(e.target.value)}
              placeholder="Свой внешний URL (Tailscale / ZeroTier / ngrok / HTTPS)"
            />
            <button className="btn sm" type="submit">
              Указать
            </button>
          </form>
        </div>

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
              <div style={{ fontWeight: 700, fontSize: 13.5 }}>{selfNode.name} (Вы · {userName})</div>
              <div className="mono">
                Port :{selfNode.port} · {selfNode.hasOllama ? `GPU Ollama (${selfNode.models.length})` : "CPU Node"}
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
                <span className="tag">{p.hasOllama ? `GPU (${p.models.length})` : "PEER"}</span>
              </div>
            </div>
          ))}

          <form className="row-gap" onSubmit={handleManualConnect}>
            <input
              className="input"
              value={peerAddr}
              onChange={(e) => setPeerAddr(e.target.value)}
              placeholder="Код MESH-... или адрес: 192.168.1.42:8765 или https://....trycloudflare.com"
            />
            <button className="btn primary" type="submit">
              Добавить
            </button>
          </form>
          {connectErr && <div style={{ color: "var(--red)", fontSize: 12 }}>{connectErr}</div>}
        </div>

        <div className="card list-stack">
          <h3 style={{ margin: 0, fontSize: 15, display: "flex", alignItems: "center", gap: 8 }}>
            <HardDriveUpload size={16} color="var(--green)" />
            Общее хранилище файлов (SHA-256)
          </h3>

          <label className="dropzone">
            <strong>{uploading ? "Передача и хеширование..." : "Загрузить файл в общую комнату"}</strong>
            <div className="mono">Потоковая запись + проверка контрольной суммы SHA-256</div>
            <input type="file" hidden onChange={(e) => handleUpload(e.target.files?.[0])} />
          </label>

          {files.map((f) => (
            <div className="file-card" key={f.id}>
              <div style={{ minWidth: 0 }}>
                <div style={{ fontWeight: 700, fontSize: 13.5, overflow: "hidden", textOverflow: "ellipsis" }}>
                  {f.name}
                </div>
                <div className="mono">
                  {formatSize(f.size)} · {f.uploadedBy} · sha256:{f.sha256.slice(0, 12)}
                </div>
              </div>
              <a className="btn sm" href={`/api/files/${f.id}`}>
                <Download size={13} />
                Скачать
              </a>
            </div>
          ))}
        </div>
      </div>

      <div className="card chat-box mesh-chat-box">
        <h3 style={{ margin: 0, fontSize: 15, display: "flex", alignItems: "center", gap: 8, flexWrap: "wrap" }}>
          <MessageSquare size={16} color="var(--accent-2)" />
          P2P-чат сессии
          <span className="tag">{activeSessionName || "Общая сессия"}</span>
        </h3>

        <div className="chat-messages">
          {chatLog.map((m) => (
            <div className={`msg ${m.sender === (userName || selfNode.name) ? "user" : "assistant"}`} key={m.id}>
              <div className="msg-author">{m.sender}</div>
              <div>{m.text}</div>
            </div>
          ))}
        </div>

        <form
          className="row-gap"
          onSubmit={(e) => {
            e.preventDefault();
            if (!chatText.trim()) return;
            onSendChat(chatText.trim());
            setChatText("");
          }}
        >
          <input
            className="input"
            value={chatText}
            onChange={(e) => setChatText(e.target.value)}
            placeholder="Написать в комнату (LAN / WAN)..."
          />
          <button className="btn primary" type="submit">
            Отправить
          </button>
        </form>
      </div>
    </div>
  );
};
