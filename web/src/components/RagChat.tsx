import React, { useEffect, useState } from "react";
import { Cpu, Flame, Lock, Search, Send, Square, User, Zap } from "lucide-react";
import {
  AITurn,
  ModelRuntime,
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
  modelRuntime: ModelRuntime;
  aiHistory: AITurn[];
  userName: string;
  userId: string;
  activeSessionId: string;
  activeSessionName: string;
  initialPrompt?: string;
  onSwitchModel: (peerId: string, model: string, profile: string) => Promise<void>;
  onUnloadModels: () => Promise<void>;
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
  modelRuntime,
  aiHistory,
  userName,
  userId,
  activeSessionId,
  activeSessionName,
  initialPrompt,
  onSwitchModel,
  onUnloadModels
}) => {
  const [query, setQuery] = useState("X25519 шифрование");
  const [hits, setHits] = useState<SearchHit[]>([]);
  const [question, setQuestion] = useState(initialPrompt || "");
  const [targetPeer, setTargetPeer] = useState(modelRuntime.activePeerId || "local");
  const [selectedModel, setSelectedModel] = useState(modelRuntime.activeModel || models[0] || "");
  const [unloading, setUnloading] = useState(false);
  const [sending, setSending] = useState(false);
  const [myActiveReqId, setMyActiveReqId] = useState("");
  const [elapsedSec, setElapsedSec] = useState(0);

  useEffect(() => {
    if (modelRuntime.activePeerId) {
      setTargetPeer(modelRuntime.activePeerId);
    }
    if (modelRuntime.activeModel) {
      setSelectedModel(modelRuntime.activeModel);
    } else if (!selectedModel && models.length > 0) {
      setSelectedModel(models[0]);
    }
  }, [modelRuntime.activePeerId, modelRuntime.activeModel, models]);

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
  const metaMap = new Map((modelRuntime.availableModels || []).map((m) => [m.name, m]));
  const activeProfile = modelRuntime.profile || "balanced";

  const triggerGlobalSwitch = async (nextPeer: string, nextModel: string, nextProfile: string) => {
    setTargetPeer(nextPeer);
    setSelectedModel(nextModel);
    await onSwitchModel(nextPeer, nextModel, nextProfile);
  };

  const handleUnload = async () => {
    setUnloading(true);
    try {
      await onUnloadModels();
    } finally {
      setUnloading(false);
    }
  };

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
        reqId,
        activeSessionId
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

      {/* Right: Shared AI RAG Chat (Seamless Switcher + Resource Profiles + Who Asked + Cancel) */}
      <div className="card chat-box">
        <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center", gap: 8, flexWrap: "wrap" }}>
          <h3 style={{ margin: 0, fontSize: 15, display: "flex", alignItems: "center", gap: 8, flexWrap: "wrap" }}>
            <Cpu size={16} color="var(--accent-2)" />
            Общий AI RAG Чат
            <span className="tag">{activeSessionName || "Общая сессия"}</span>
          </h3>
          <div className="row-gap wrap">
            <select
              className="select ai-select"
              value={targetPeer}
              onChange={(e) => {
                const nextPeer = e.target.value;
                const peerModels =
                  nextPeer === "local"
                    ? models
                    : gpuPeers.find((p) => p.id === nextPeer)?.models || [];
                const nextModel = peerModels[0] || "";
                triggerGlobalSwitch(nextPeer, nextModel, activeProfile);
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
              className="select ai-select"
              value={selectedModel || availableModels[0] || ""}
              onChange={(e) => triggerGlobalSwitch(targetPeer, e.target.value, activeProfile)}
              aria-label="Модель LLM"
            >
              {availableModels.length > 0 ? (
                availableModels.map((m) => {
                  const meta = metaMap.get(m);
                  const suffix =
                    meta && meta.sizeGb > 0
                      ? ` (${meta.sizeGb.toFixed(1)} ГБ${meta.loaded ? " · В VRAM" : ""})`
                      : "";
                  return (
                    <option key={m} value={m}>
                      {m}
                      {suffix}
                    </option>
                  );
                })
              ) : (
                <option value="">Fallback (без Ollama)</option>
              )}
            </select>
          </div>
        </div>

        {/* Resource Optimization Controls & Live VRAM */}
        <div className="vram-bar">
          <div className="profile-group" role="group" aria-label="Профиль ресурсов">
            {[
              { id: "eco", label: "Эконом 2K", hint: "2048 ctx · 2m · автовыгрузка" },
              { id: "balanced", label: "Баланс 4K", hint: "4096 ctx · 5m · автовыгрузка" },
              { id: "max", label: "Макс 8K", hint: "8192 ctx · 15m · резидентная" }
            ].map((p) => (
              <button
                key={p.id}
                type="button"
                className={`profile-btn ${activeProfile === p.id ? "active" : ""}`}
                title={p.hint}
                onClick={() =>
                  triggerGlobalSwitch(
                    targetPeer,
                    selectedModel || availableModels[0] || "",
                    p.id
                  )
                }
              >
                {p.label}
              </button>
            ))}
          </div>

          <div className="row-gap">
            <span className="pill" style={{ padding: "3px 9px", fontSize: 11.5 }}>
              <Flame size={12} color="var(--amber)" />
              VRAM: {(modelRuntime.totalVramBytes / 1e9).toFixed(1)} ГБ
              {modelRuntime.loadedModels?.length > 0
                ? ` (${modelRuntime.loadedModels.map((m) => m.name).join(", ")})`
                : " (пусто)"}
            </span>
            <button
              className="btn btn-xs"
              type="button"
              onClick={handleUnload}
              disabled={unloading}
              title="Выгрузить все модели из видеопамяти"
            >
              <Zap size={12} />
              {unloading ? "Выгрузка..." : "Освободить VRAM"}
            </button>
          </div>
        </div>

        {modelRuntime.switching && (
          <div className="switch-banner">
            <span className="pulse-dot busy" style={{ color: "var(--accent)" }} />
            <span>{modelRuntime.switchMessage || "Сквозное переключение модели..."}</span>
          </div>
        )}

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
