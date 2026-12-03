import React, { useEffect, useState } from "react";
import { Cpu, Lock, Search, Send, Square, User } from "lucide-react";
import {
  AITurn,
  ModelStatus,
  Peer,
  SearchHit,
  askRAG,
  cancelAIRequest,
  searchHybrid
} from "../api";

interface Props {
  models: string[];
  peers: Peer[];
  modelStatus: ModelStatus;
  aiHistory: AITurn[];
  userName: string;
  userId: string;
  initialPrompt?: string;
}

function escapeRegex(s: string): string {
  return s.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
}

function renderHighlightedText(text: string, query: string): React.ReactNode {
  const tokens = query
    .trim()
    .split(/\s+/)
    .map((t) => t.replace(/[^\p{L}\p{N}-]/gu, ""))
    .filter((t) => t.length >= 2);

  if (tokens.length === 0) return text;

  const patterns = tokens.map((tok) => {
    if (tok.length >= 5) {
      const stem = tok.slice(0, tok.length - 2);
      return `${escapeRegex(stem)}[\\p{L}\\p{N}]*`;
    }
    return `${escapeRegex(tok)}[\\p{L}\\p{N}]*`;
  });

  const re = new RegExp(`(${patterns.join("|")})`, "giu");
  const parts = text.split(re);

  return parts.map((part, idx) =>
    idx % 2 === 1 ? (
      <mark className="search-mark" key={idx}>
        {part}
      </mark>
    ) : (
      <React.Fragment key={idx}>{part}</React.Fragment>
    )
  );
}

export const RagChat: React.FC<Props> = ({
  models,
  peers,
  modelStatus,
  aiHistory,
  userName,
  userId,
  initialPrompt
}) => {
  const [query, setQuery] = useState("X25519 шифрование");
  const [hits, setHits] = useState<SearchHit[]>([]);
  const [question, setQuestion] = useState(initialPrompt || "");
  const [targetPeer, setTargetPeer] = useState("local");
  const [selectedModel, setSelectedModel] = useState(models[0] || "");
  const [sending, setSending] = useState(false);
  const [myActiveReqId, setMyActiveReqId] = useState("");
  const [elapsedSec, setElapsedSec] = useState(0);

  useEffect(() => {
    if (!selectedModel && models.length > 0) {
      setSelectedModel(models[0]);
    }
  }, [models, selectedModel]);

  useEffect(() => {
    if (initialPrompt) {
      setQuestion(initialPrompt);
    }
  }, [initialPrompt]);

  useEffect(() => {
    const timer = setTimeout(() => {
      if (query.trim()) {
        searchHybrid(query).then(setHits).catch(() => {});
      } else {
        setHits([]);
      }
    }, 140);
    return () => clearTimeout(timer);
  }, [query]);

  const gpuPeers = peers.filter((p) => p.hasOllama && p.models && p.models.length > 0);
  const selectedPeerObj = gpuPeers.find((p) => p.id === targetPeer);

  const activeStatus: ModelStatus =
    targetPeer === "local"
      ? modelStatus
      : selectedPeerObj?.modelStatus || { busy: false, queueLength: 0 };

  useEffect(() => {
    if (!activeStatus.busy || !activeStatus.startedAt) {
      setElapsedSec(0);
      return;
    }
    const update = () => {
      const diff = Math.max(
        0,
        Math.floor((Date.now() - new Date(activeStatus.startedAt!).getTime()) / 1000)
      );
      setElapsedSec(diff);
    };
    update();
    const id = setInterval(update, 1000);
    return () => clearInterval(id);
  }, [activeStatus.busy, activeStatus.startedAt]);

  const availableModels =
    targetPeer === "local" ? models : selectedPeerObj?.models || [];

  const handleAsk = async (e: React.FormEvent) => {
    e.preventDefault();
    const q = question.trim();
    if (!q || sending) return;
    const reqId = `req-${Date.now()}`;
    setQuestion("");
    setMyActiveReqId(reqId);
    setSending(true);
    try {
      await askRAG(
        q,
        selectedModel || availableModels[0] || "",
        targetPeer,
        userName,
        userId,
        reqId
      );
    } finally {
      setSending(false);
      setMyActiveReqId("");
    }
  };

  const handleCancel = async () => {
    const reqToCancel = myActiveReqId || activeStatus.requestId || "";
    await cancelAIRequest(reqToCancel);
  };

  const canCancel = sending || activeStatus.busy;

  return (
    <div className="rag-layout">
      {/* Left: Hybrid Search with Keyword Highlighting */}
      <div className="card" style={{ display: "flex", flexDirection: "column", gap: 12 }}>
        <div style={{ display: "flex", alignItems: "center", justifyContent: "space-between" }}>
          <h3 style={{ margin: 0, fontSize: 15, display: "flex", alignItems: "center", gap: 8 }}>
            <Search size={16} color="var(--accent)" />
            Гибридный поиск (BM25 + Vector RRF)
          </h3>
          <span className="tag">{hits.length} совпад.</span>
        </div>

        <input
          className="input"
          value={query}
          onChange={(e) => setQuery(e.target.value)}
          placeholder="Поиск по смыслу, терминам и коду..."
        />

        <div className="search-results">
          {hits.map((hit) => (
            <div className="hit-card" key={hit.chunk.id}>
              <div className="hit-head">
                <span style={{ color: "var(--accent)" }}>
                  {renderHighlightedText(hit.chunk.relPath, query)} : {hit.chunk.startLine}–{hit.chunk.endLine}
                </span>
                <span className="mono">
                  RRF {hit.score.toFixed(3)} · BM25 {hit.bm25Score.toFixed(1)} · Vec {hit.vectorScore.toFixed(2)}
                </span>
              </div>
              <div className="hit-snippet">{renderHighlightedText(hit.chunk.text, query)}</div>
            </div>
          ))}
          {hits.length === 0 && (
            <div style={{ color: "var(--muted)", fontSize: 13 }}>Введите запрос для поиска по чанкам.</div>
          )}
        </div>
      </div>

      {/* Right: Shared AI RAG Chat (Streaming + Who Asked + Cancel Button) */}
      <div className="card chat-box">
        <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center", gap: 8, flexWrap: "wrap" }}>
          <h3 style={{ margin: 0, fontSize: 15, display: "flex", alignItems: "center", gap: 8 }}>
            <Cpu size={16} color="var(--accent-2)" />
            Общий AI RAG Чат (потоковый)
          </h3>
          <div className="row-gap">
            <select
              className="select"
              style={{ width: "auto" }}
              value={targetPeer}
              onChange={(e) => {
                setTargetPeer(e.target.value);
                setSelectedModel("");
              }}
              aria-label="Узел вычислений"
            >
              <option value="local">Локальная Ollama ({models.length} мод.)</option>
              {gpuPeers.map((p) => (
                <option key={p.id} value={p.id}>
                  GPU Peer: {p.name} ({p.connectionMode === "wan" ? "WAN" : "LAN"} · E2EE)
                </option>
              ))}
            </select>
            <select
              className="select"
              style={{ width: "auto" }}
              value={selectedModel || availableModels[0] || ""}
              onChange={(e) => setSelectedModel(e.target.value)}
              aria-label="Модель LLM"
            >
              {availableModels.length > 0 ? (
                availableModels.map((m) => (
                  <option key={m} value={m}>
                    {m}
                  </option>
                ))
              ) : (
                <option value="">Fallback (без Ollama)</option>
              )}
            </select>
          </div>
        </div>

        <div className={`model-banner ${activeStatus.busy ? "busy" : "idle"}`}>
          <div style={{ display: "flex", alignItems: "center", gap: 8 }}>
            <span
              className={`pulse-dot ${activeStatus.busy ? "busy" : ""}`}
              style={{ color: activeStatus.busy ? "var(--amber)" : "var(--green)" }}
            />
            {activeStatus.busy ? (
              <span>
                Модель <strong>{activeStatus.model || "LLM"}</strong> работает · запросил:{" "}
                <strong>{activeStatus.activeUser}</strong> ({elapsedSec}с)
              </span>
            ) : (
              <span>Модель свободна · история общая для всех участников</span>
            )}
          </div>

          <div className="row-gap">
            {activeStatus.queueLength > 0 && (
              <span className="pill amber" style={{ padding: "2px 8px", fontSize: 11 }}>
                Очередь: {activeStatus.queueLength} ({activeStatus.queueUsers?.join(", ")})
              </span>
            )}
            {canCancel && (
              <button className="btn sm danger" type="button" onClick={handleCancel}>
                <Square size={11} />
                Отменить
              </button>
            )}
          </div>
        </div>

        <div className="chat-messages">
          {aiHistory.length === 0 && (
            <div className="msg assistant">
              Общая история AI пока пуста. Задайте вопрос по базе знаний — все участники увидят ваш запрос, кто его задал, и потоковый ответ модели.
            </div>
          )}

          {aiHistory.map((turn) => (
            <React.Fragment key={turn.id}>
              <div className="msg user">
                <div className="msg-author">
                  <User size={12} />
                  Спросил: {turn.askedBy}
                </div>
                <div>{turn.question}</div>
              </div>

              <div className="msg assistant">
                <div>{turn.answer || (turn.streaming ? "Генерация ответа..." : "")}</div>
                <div className="msg-meta">
                  {turn.encrypted && <Lock size={11} style={{ verticalAlign: "middle", marginRight: 4 }} />}
                  {turn.provider}
                  {turn.model ? ` · ${turn.model}` : ""}
                  {turn.cancelled ? " · Отменён" : ""}
                  {turn.citations && turn.citations.length > 0
                    ? ` · Источники: ${turn.citations.map((c) => `${c.docName}:${c.startLine}`).join(", ")}`
                    : ""}
                </div>
              </div>
            </React.Fragment>
          ))}
        </div>

        <form className="row-gap" onSubmit={handleAsk}>
          <input
            className="input"
            value={question}
            onChange={(e) => setQuestion(e.target.value)}
            placeholder="Спросите AI по локальным документам..."
          />
          {canCancel && (
            <button className="btn danger" type="button" onClick={handleCancel}>
              <Square size={13} />
              Отмена
            </button>
          )}
          <button className="btn primary" type="submit" disabled={sending}>
            <Send size={14} />
            Спросить
          </button>
        </form>
      </div>
    </div>
  );
};
