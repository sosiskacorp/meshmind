import React, { useState } from "react";
import { Download, HardDriveUpload, MessageSquare, Network, ShieldCheck } from "lucide-react";
import { ChatMessage, Peer, VaultFile, connectPeer, uploadFile } from "../api";

interface Props {
  selfNode: Peer;
  peers: Peer[];
  files: VaultFile[];
  chatLog: ChatMessage[];
  onSendChat: (text: string) => void;
  onRefresh: () => void;
}

export const MeshPeers: React.FC<Props> = ({
  selfNode,
  peers,
  files,
  chatLog,
  onSendChat,
  onRefresh
}) => {
  const [peerAddr, setPeerAddr] = useState("");
  const [connectErr, setConnectErr] = useState("");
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

  const handleUpload = async (file: File | undefined) => {
    if (!file) return;
    setUploading(true);
    try {
      await uploadFile(file, selfNode.name);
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

  return (
    <div className="mesh-layout">
      {/* Left: LAN Peers + E2EE + File Vault */}
      <div style={{ display: "flex", flexDirection: "column", gap: 16 }}>
        <div className="card list-stack">
          <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center" }}>
            <h3 style={{ margin: 0, fontSize: 15, display: "flex", alignItems: "center", gap: 8 }}>
              <Network size={16} color="#38bdf8" />
              Узлы в LAN ({peers.length + 1})
            </h3>
            <span className="pill green">
              <ShieldCheck size={13} />
              X25519: {selfNode.fingerprint}
            </span>
          </div>

          <div className="peer-card">
            <div>
              <div style={{ fontWeight: 700, fontSize: 13.5 }}>{selfNode.name} (Вы)</div>
              <div className="mono">
                Port :{selfNode.port} · {selfNode.hasOllama ? `GPU Ollama (${selfNode.models.length})` : "CPU Node"}
              </div>
            </div>
            <span className="tag">LOCAL</span>
          </div>

          {peers.map((p) => (
            <div className="peer-card" key={p.id}>
              <div>
                <div style={{ fontWeight: 700, fontSize: 13.5 }}>{p.name}</div>
                <div className="mono">
                  {p.ip}:{p.port} · FP: {p.fingerprint}
                </div>
              </div>
              <span className="tag">{p.hasOllama ? `GPU (${p.models.length})` : "LAN"}</span>
            </div>
          ))}

          <form className="row-gap" onSubmit={handleManualConnect}>
            <input
              className="input"
              value={peerAddr}
              onChange={(e) => setPeerAddr(e.target.value)}
              placeholder="Ручное подключение (например 192.168.1.42:8765)"
            />
            <button className="btn primary" type="submit">
              Добавить
            </button>
          </form>
          {connectErr && <div style={{ color: "#f87171", fontSize: 12 }}>{connectErr}</div>}
        </div>

        <div className="card list-stack">
          <h3 style={{ margin: 0, fontSize: 15, display: "flex", alignItems: "center", gap: 8 }}>
            <HardDriveUpload size={16} color="#34d399" />
            Общее LAN-хранилище файлов (SHA-256)
          </h3>

          <label className="dropzone">
            <strong>{uploading ? "Передача и хеширование..." : "Загрузить файл в общую комнату"}</strong>
            <div className="mono">Потоковая запись + проверка контрольной суммы SHA-256</div>
            <input
              type="file"
              hidden
              onChange={(e) => handleUpload(e.target.files?.[0])}
            />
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

      {/* Right: Live WebSocket Room Chat */}
      <div className="card chat-box" style={{ height: "100%", minHeight: 520 }}>
        <h3 style={{ margin: 0, fontSize: 15, display: "flex", alignItems: "center", gap: 8 }}>
          <MessageSquare size={16} color="#818cf8" />
          Локальный P2P-чат (WebSocket)
        </h3>

        <div className="chat-messages">
          {chatLog.map((m) => (
            <div className={`msg ${m.sender === selfNode.name ? "user" : "assistant"}`} key={m.id}>
              <div style={{ fontSize: 11, opacity: 0.75, marginBottom: 3, fontWeight: 700 }}>{m.sender}</div>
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
            placeholder="Написать в комнату по локальной сети..."
          />
          <button className="btn primary" type="submit">
            Отправить
          </button>
        </form>
      </div>
    </div>
  );
};
