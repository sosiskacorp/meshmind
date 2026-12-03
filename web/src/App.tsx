import React, { useCallback, useEffect, useRef, useState } from "react";
import { Cpu, Network, Palette, QrCode, Search, Share2, Shield, User } from "lucide-react";
import {
  ChatMessage,
  GraphData,
  ModelStatus,
  Peer,
  StatusResponse,
  TunnelStatus,
  VaultFile,
  getAIModels,
  getChatHistory,
  getFiles,
  getGraph,
  getPeers,
  getStatus
} from "./api";
import { KnowledgeGraph } from "./components/KnowledgeGraph";
import { RagChat } from "./components/RagChat";
import { MeshPeers } from "./components/MeshPeers";

type TabId = "graph" | "rag" | "mesh";
type ThemeId = "midnight" | "nord" | "mocha" | "daylight";

const THEMES: { id: ThemeId; label: string }[] = [
  { id: "midnight", label: "Midnight" },
  { id: "nord", label: "Nord" },
  { id: "mocha", label: "Mocha" },
  { id: "daylight", label: "Daylight" }
];

export default function App() {
  const [tab, setTab] = useState<TabId>("graph");
  const [theme, setTheme] = useState<ThemeId>(() => {
    const saved = localStorage.getItem("meshmind_theme") as ThemeId | null;
    return saved && THEMES.some((t) => t.id === saved) ? saved : "midnight";
  });
  const [userName, setUserName] = useState<string>(() => localStorage.getItem("meshmind_user") || "");
  const [status, setStatus] = useState<StatusResponse | null>(null);
  const [graph, setGraph] = useState<GraphData>({ nodes: [], edges: [] });
  const [peers, setPeers] = useState<Peer[]>([]);
  const [models, setModels] = useState<string[]>([]);
  const [modelStatus, setModelStatus] = useState<ModelStatus>({ busy: false, queueLength: 0 });
  const [tunnel, setTunnel] = useState<TunnelStatus>({
    active: false,
    provider: "",
    publicUrl: "",
    cloudflaredInstalled: false
  });
  const [files, setFiles] = useState<VaultFile[]>([]);
  const [chatLog, setChatLog] = useState<ChatMessage[]>([]);
  const [showQR, setShowQR] = useState(false);
  const [qrMode, setQrMode] = useState<"lan" | "public">("lan");
  const [ragPrompt, setRagPrompt] = useState<string | undefined>(undefined);
  const wsRef = useRef<WebSocket | null>(null);

  useEffect(() => {
    document.body.setAttribute("data-theme", theme);
    localStorage.setItem("meshmind_theme", theme);
  }, [theme]);

  useEffect(() => {
    if (userName) {
      localStorage.setItem("meshmind_user", userName);
    }
  }, [userName]);

  const loadAll = useCallback(async () => {
    try {
      const [st, gr, pr, ai, fl, ch] = await Promise.all([
        getStatus(),
        getGraph(),
        getPeers(),
        getAIModels(),
        getFiles(),
        getChatHistory()
      ]);
      setStatus(st);
      setGraph(gr);
      setPeers(pr.peers || []);
      setModels(ai.models || []);
      setModelStatus(st.modelStatus || ai.modelStatus || { busy: false, queueLength: 0 });
      setTunnel(st.tunnel);
      setFiles(fl || []);
      setChatLog(ch || []);
      setUserName((prev) => prev || st.node.name);
    } catch {
      // backend still starting
    }
  }, []);

  useEffect(() => {
    loadAll();
    const proto = window.location.protocol === "https:" ? "wss" : "ws";
    const ws = new WebSocket(`${proto}://${window.location.host}/ws`);
    wsRef.current = ws;

    ws.onmessage = (evt) => {
      try {
        const msg = JSON.parse(evt.data);
        if (msg.type === "chat") {
          setChatLog((prev) => [...prev, msg.payload]);
        } else if (msg.type === "file_added") {
          setFiles((prev) => [msg.payload, ...prev.filter((f) => f.id !== msg.payload.id)]);
        } else if (msg.type === "peers_updated") {
          setPeers(msg.payload || []);
        } else if (msg.type === "model_status") {
          setModelStatus(msg.payload);
        } else if (msg.type === "tunnel_updated") {
          setTunnel(msg.payload);
        } else if (msg.type === "graph_updated") {
          getGraph().then(setGraph).catch(() => {});
        }
      } catch {
        // ignore malformed frame
      }
    };

    return () => {
      ws.close();
    };
  }, [loadAll]);

  const effectiveName = userName.trim() || status?.node.name || "Node";

  const sendWsChat = (text: string) => {
    if (!wsRef.current || wsRef.current.readyState !== WebSocket.OPEN) return;
    wsRef.current.send(
      JSON.stringify({
        type: "chat",
        sender: effectiveName,
        text
      })
    );
  };

  const hasRemoteUrl = Boolean(tunnel.publicUrl || tunnel.vpnUrl);
  const displayedQrUrl =
    qrMode === "public" && hasRemoteUrl
      ? tunnel.publicUrl || tunnel.vpnUrl || status?.lanUrl
      : status?.lanUrl;

  return (
    <div className="app-shell">
      <header className="topbar">
        <div className="brand">
          <div className="brand-icon">
            <Share2 size={20} />
          </div>
          <div>
            <div className="brand-title">
              MeshMind
              <span className="pill blue" style={{ padding: "2px 8px", fontSize: 11 }}>
                LAN / WAN P2P + AI
              </span>
            </div>
            <div className="brand-sub">
              Кроссплатформенная сеть знаний, обмен файлами и распределённый Ollama RAG
            </div>
          </div>
        </div>

        <div className="status-pills">
          <label className="pill" title="Отображаемое имя при запросах к модели и в чате">
            <User size={13} color="var(--accent)" />
            <input
              className="name-pill-input"
              value={userName}
              onChange={(e) => setUserName(e.target.value)}
              placeholder={status?.node.name || "Имя"}
              aria-label="Ваше имя"
            />
          </label>

          <span className="pill">
            <Shield size={13} color="var(--green)" />
            {status?.node.fingerprint || "..."}
          </span>

          <span className={`pill ${modelStatus.busy ? "amber" : models.length > 0 ? "green" : ""}`}>
            <span className={`pulse-dot ${modelStatus.busy ? "busy" : ""}`} />
            <Cpu size={13} />
            {modelStatus.busy
              ? `Занята: ${modelStatus.activeUser}`
              : models.length > 0
                ? `Ollama: ${models.length} мод. (свободна)`
                : "Ollama: Fallback"}
          </span>

          <label className="pill" style={{ gap: 4, padding: "2px 8px" }}>
            <Palette size={13} color="var(--accent)" />
            <select
              className="theme-select"
              style={{ border: "none", background: "transparent", padding: "3px 4px" }}
              value={theme}
              onChange={(e) => setTheme(e.target.value as ThemeId)}
              aria-label="Выбор темы"
            >
              {THEMES.map((t) => (
                <option key={t.id} value={t.id} style={{ color: "#0f172a" }}>
                  {t.label}
                </option>
              ))}
            </select>
          </label>

          <button className="btn primary sm" type="button" onClick={() => setShowQR(true)}>
            <QrCode size={14} />
            QR-доступ
          </button>
        </div>
      </header>

      <nav className="tabs-nav" aria-label="Разделы MeshMind">
        <button
          className={`tab-btn ${tab === "graph" ? "active" : ""}`}
          type="button"
          onClick={() => setTab("graph")}
        >
          <Share2 size={15} />
          Граф знаний ({graph.nodes.length})
        </button>
        <button
          className={`tab-btn ${tab === "rag" ? "active" : ""}`}
          type="button"
          onClick={() => setTab("rag")}
        >
          <Search size={15} />
          Поиск и AI RAG
        </button>
        <button
          className={`tab-btn ${tab === "mesh" ? "active" : ""}`}
          type="button"
          onClick={() => setTab("mesh")}
        >
          <Network size={15} />
          Сеть (LAN / WAN), Чат и Файлы ({peers.length + 1})
        </button>
      </nav>

      {tab === "graph" && (
        <KnowledgeGraph
          graph={graph}
          theme={theme}
          onAskAboutFile={(fileName) => {
            setRagPrompt(`Объясни ключевые идеи и архитектуру из файла ${fileName}`);
            setTab("rag");
          }}
        />
      )}

      {tab === "rag" && (
        <RagChat
          models={models}
          peers={peers}
          modelStatus={modelStatus}
          userName={effectiveName}
          initialPrompt={ragPrompt}
        />
      )}

      {tab === "mesh" && status && (
        <MeshPeers
          selfNode={status.node}
          lanUrl={status.lanUrl}
          peers={peers}
          files={files}
          chatLog={chatLog}
          modelStatus={modelStatus}
          tunnel={tunnel}
          userName={effectiveName}
          onSendChat={sendWsChat}
          onRefresh={loadAll}
        />
      )}

      {showQR && (
        <div className="modal-backdrop" onClick={() => setShowQR(false)}>
          <div className="modal-card" onClick={(e) => e.stopPropagation()}>
            <h3 style={{ margin: 0 }}>Подключение к MeshMind</h3>
            {hasRemoteUrl && (
              <div className="row-gap">
                <button
                  className={`btn sm ${qrMode === "lan" ? "primary" : ""}`}
                  type="button"
                  onClick={() => setQrMode("lan")}
                >
                  LAN Wi-Fi
                </button>
                <button
                  className={`btn sm ${qrMode === "public" ? "primary" : ""}`}
                  type="button"
                  onClick={() => setQrMode("public")}
                >
                  Интернет / VPN
                </button>
              </div>
            )}
            <div style={{ fontSize: 13, color: "var(--muted)" }}>
              {qrMode === "public" && hasRemoteUrl
                ? "Отсканируйте с любого устройства через интернет или VPN (без общего Wi-Fi)."
                : "Отсканируйте камерой смартфона в том же Wi-Fi."}
            </div>
            <img
              className="qr-img"
              src={qrMode === "public" && hasRemoteUrl ? "/api/qr.png?mode=public" : "/api/qr.png"}
              alt="QR код для подключения к MeshMind"
            />
            <div className="mono" style={{ color: "var(--accent)", fontSize: 12.5, wordBreak: "break-all" }}>
              {displayedQrUrl}
            </div>
            <button className="btn primary" type="button" onClick={() => setShowQR(false)}>
              Закрыть
            </button>
          </div>
        </div>
      )}
    </div>
  );
}
