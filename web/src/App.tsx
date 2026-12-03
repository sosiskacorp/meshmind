import React, { useCallback, useEffect, useRef, useState } from "react";
import { Cpu, Network, QrCode, Search, Share2, Shield } from "lucide-react";
import {
  ChatMessage,
  GraphData,
  Peer,
  StatusResponse,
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

export default function App() {
  const [tab, setTab] = useState<TabId>("graph");
  const [status, setStatus] = useState<StatusResponse | null>(null);
  const [graph, setGraph] = useState<GraphData>({ nodes: [], edges: [] });
  const [peers, setPeers] = useState<Peer[]>([]);
  const [models, setModels] = useState<string[]>([]);
  const [files, setFiles] = useState<VaultFile[]>([]);
  const [chatLog, setChatLog] = useState<ChatMessage[]>([]);
  const [showQR, setShowQR] = useState(false);
  const [ragPrompt, setRagPrompt] = useState<string | undefined>(undefined);
  const wsRef = useRef<WebSocket | null>(null);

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
      setFiles(fl || []);
      setChatLog(ch || []);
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

  const sendWsChat = (text: string) => {
    if (!wsRef.current || wsRef.current.readyState !== WebSocket.OPEN) return;
    wsRef.current.send(
      JSON.stringify({
        type: "chat",
        sender: status?.node.name || "Node",
        text
      })
    );
  };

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
                LAN P2P + AI
              </span>
            </div>
            <div className="brand-sub">
              Децентрализованная база знаний, обмен файлами и распределённый Ollama RAG
            </div>
          </div>
        </div>

        <div className="status-pills">
          <span className="pill">
            Узел: <strong>{status?.node.name || "..."}</strong>
          </span>
          <span className="pill">
            <Shield size={13} color="#34d399" />
            {status?.node.fingerprint || "..."}
          </span>
          <span className={`pill ${models.length > 0 ? "green" : ""}`}>
            <Cpu size={13} />
            {models.length > 0 ? `Ollama: ${models.length} мод.` : "Ollama: Fallback"}
          </span>
          <button className="btn primary sm" type="button" onClick={() => setShowQR(true)}>
            <QrCode size={14} />
            QR для телефона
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
          P2P Сеть, Чат и Файлы ({peers.length + 1})
        </button>
      </nav>

      {tab === "graph" && (
        <KnowledgeGraph
          graph={graph}
          onAskAboutFile={(fileName) => {
            setRagPrompt(`Объясни ключевые идеи и архитектуру из файла ${fileName}`);
            setTab("rag");
          }}
        />
      )}

      {tab === "rag" && <RagChat models={models} peers={peers} initialPrompt={ragPrompt} />}

      {tab === "mesh" && status && (
        <MeshPeers
          selfNode={status.node}
          peers={peers}
          files={files}
          chatLog={chatLog}
          onSendChat={sendWsChat}
          onRefresh={loadAll}
        />
      )}

      {showQR && (
        <div className="modal-backdrop" onClick={() => setShowQR(false)}>
          <div className="modal-card" onClick={(e) => e.stopPropagation()}>
            <h3 style={{ margin: 0 }}>Подключение с телефона (LAN)</h3>
            <div style={{ fontSize: 13, color: "#94a3b8" }}>
              Отсканируйте QR-код камерой смартфона в том же Wi-Fi, чтобы открыть базу знаний, чат и обмен файлами без установки приложений.
            </div>
            <img className="qr-img" src="/api/qr.png" alt="QR код для подключения к MeshMind" />
            <div className="mono" style={{ color: "#38bdf8", fontSize: 13 }}>
              {status?.lanUrl}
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
