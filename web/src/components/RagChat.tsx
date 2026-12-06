import React, { useEffect, useState } from "react";
import {
  Cpu,
  Flame,
  Lock,
  Search,
  Send,
  SlidersHorizontal,
  Square,
  User,
  Zap
} from "lucide-react";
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

  const [mobileView, setMobileView] = useState<"chat" | "search">("chat");
  const [searchPaneOpen, setSearchPaneOpen] = useState(true);
  const [modelDrawerOpen, setModelDrawerOpen] = useState(() =>
    typeof window !== "undefined" ? window.innerWidth >= 1024 : false
  );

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
      setMobileView("chat");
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

  const availableModels = targetPeer === "local" ? models : selectedPeerObj?.models || [];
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
  const activeModelDisplay = selectedModel || availableModels[0] || "Fallback";

  return (
    <div className="stage-root">
      {/* Compact Header */}
      <div className="stage-header">
        <div style={{ display: "flex", alignItems: "center", gap: 8, minWidth: 0 }}>
          <Cpu size={16} color="var(--accent)" />
          <strong style={{ fontSize: 14.5, whiteSpace: "nowrap" }}>AI RAG</strong>
          <span className="tag desktop-only">{activeSessionName || "Общая сессия"}</span>
        </div>

        <div className="seg-inline mobile-only-flex" role="group" aria-label="Режим AI и поиска">
          <button
            type="button"
            className={`seg-inline-btn ${mobileView === "chat" ? "active" : ""}`}
            onClick={() => setMobileView("chat")}
          >
            Чат ИИ
          </button>
          <button
            type="button"
            className={`seg-inline-btn ${mobileView === "search" ? "active" : ""}`}
            onClick={() => setMobileView("search")}
          >
            Поиск ({hits.length})
          </button>
        </div>

        <div className="row-gap">
          <button
            type="button"
            className="btn sm"
            style={
              modelDrawerOpen
                ? { borderColor: "var(--accent)", background: "var(--accent-soft)" }
                : undefined
            }
            onClick={() => setModelDrawerOpen((v) => !v)}
            aria-expanded={modelDrawerOpen}
            title="Настройки модели и VRAM"
          >
            <SlidersHorizontal size={13} />
            <span className="model-chip-label">{activeModelDisplay}</span>
          </button>

          <button
            type="button"
            className="btn sm desktop-only"
            style={searchPaneOpen ? { borderColor: "var(--accent)" } : undefined}
            onClick={() => setSearchPaneOpen((v) => !v)}
            title="Показать / скрыть панель гибридного поиска"
          >
            <Search size={13} />
            <span>Поиск ({hits.length})</span>
          </button>
        </div>
      </div>

      {/* Collapsible Compact Model & VRAM Bar */}
      {modelDrawerOpen && (
        <div className="filter-drawer">
          <div className="rag-controls-row">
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
                      ? ` (${meta.sizeGb.toFixed(1)} ГБ${meta.loaded ? " · VRAM" : ""})`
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

            <div className="row-gap" style={{ marginLeft: "auto" }}>
              <span className="pill" style={{ padding: "4px 9px", fontSize: 11.5 }}>
                <Flame size={12} color="var(--amber)" />
                {(modelRuntime.totalVramBytes / 1e9).toFixed(1)} ГБ
              </span>
              <button
                className="btn sm"
                type="button"
                onClick={handleUnload}
                disabled={unloading}
                title="Выгрузить все модели из VRAM"
              >
                <Zap size={12} />
                {unloading ? "..." : "Освободить VRAM"}
              </button>
            </div>
          </div>

          {modelRuntime.switching && (
            <div className="switch-banner">
              <span className="pulse-dot busy" style={{ color: "var(--accent)" }} />
              <span>{modelRuntime.switchMessage || "Сквозное переключение модели..."}</span>
            </div>
          )}
        </div>
      )}

      {/* Full-Height Split Stage */}
      <div className="split-stage rag-split-stage">
        {/* Main AI Chat Pane */}
        <section className={`pane-col rag-chat-pane ${mobileView === "search" ? "hide-mobile" : ""}`}>
          <div className={`rag-status-strip ${activeStatus.busy ? "busy" : ""}`}>
            <div style={{ display: "flex", alignItems: "center", gap: 7, minWidth: 0 }}>
              <span
                className={`pulse-dot ${activeStatus.busy ? "busy" : ""}`}
                style={{ color: activeStatus.busy ? "var(--amber)" : "var(--green)" }}
              />
              {activeStatus.busy ? (
                <span style={{ overflow: "hidden", textOverflow: "ellipsis", whiteSpace: "nowrap" }}>
                  <strong>{activeStatus.model || "LLM"}</strong> · запросил{" "}
                  <strong>{activeStatus.activeUser}</strong> ({elapsedSec}с)
                </span>
              ) : (
                <span style={{ color: "var(--muted)" }}>
                  Модель свободна · контекст сессии общий для команды
                </span>
              )}
            </div>

            <div className="row-gap">
              {activeStatus.queueLength > 0 && (
                <span className="pill amber" style={{ padding: "2px 8px", fontSize: 11 }}>
                  Очередь: {activeStatus.queueLength}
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

          <div className="chat-stream">
            {aiHistory.length === 0 && (
              <div className="msg assistant">
                История AI в сессии «{activeSessionName}» пока пуста. Задайте вопрос по базе знаний — вся команда увидит запрос и потоковый ответ.
              </div>
            )}

            {aiHistory.map((turn) => (
              <React.Fragment key={turn.id}>
                <div className="msg user">
                  <div className="msg-author">
                    <User size={12} />
                    {turn.askedBy}
                  </div>
                  <div>{turn.question}</div>
                </div>

                <div className="msg assistant">
                  <div>{turn.answer || (turn.streaming ? "Генерация ответа..." : "")}</div>
                  <div className="msg-meta">
                    {turn.encrypted && (
                      <Lock size={11} style={{ verticalAlign: "middle", marginRight: 4 }} />
                    )}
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

          <form className="composer-bar" onSubmit={handleAsk}>
            <input
              className="input"
              value={question}
              onChange={(e) => setQuestion(e.target.value)}
              placeholder="Спросите AI по документам сессии..."
            />
            {canCancel && (
              <button className="btn danger" type="button" onClick={handleCancel}>
                <Square size={13} />
                <span className="btn-label-desktop">Отмена</span>
              </button>
            )}
            <button className="btn primary" type="submit" disabled={sending}>
              <Send size={14} />
              <span className="btn-label-desktop">Спросить</span>
            </button>
          </form>
        </section>

        {/* Right Hybrid Search Pane (always visible on mobile Search tab; toggleable on desktop) */}
        {(searchPaneOpen || mobileView === "search") && (
          <aside className={`pane-col rag-search-pane ${mobileView === "chat" ? "hide-mobile" : ""}`}>
            <div className="pane-subhead">
              <span>Гибридный поиск (BM25 + Vector)</span>
              <span className="tag">{hits.length} совпад.</span>
            </div>

            <div style={{ padding: "10px 12px 0" }}>
              <input
                className="input"
                value={query}
                onChange={(e) => setQuery(e.target.value)}
                placeholder="Поиск по смыслу, терминам и коду..."
              />
            </div>

            <div className="pane-scroll">
              {hits.map((hit) => (
                <div className="hit-card" key={hit.chunk.id}>
                  <div className="hit-head">
                    <span style={{ color: "var(--accent)" }}>
                      {renderHighlightedText(hit.chunk.relPath, query)} : {hit.chunk.startLine}–
                      {hit.chunk.endLine}
                    </span>
                    <span className="mono">
                      RRF {hit.score.toFixed(3)} · BM25 {hit.bm25Score.toFixed(1)} · Vec{" "}
                      {hit.vectorScore.toFixed(2)}
                    </span>
                  </div>
                  <div className="hit-snippet">{renderHighlightedText(hit.chunk.text, query)}</div>
                </div>
              ))}
              {hits.length === 0 && (
                <div style={{ color: "var(--muted)", fontSize: 13 }}>
                  Введите запрос для поиска по чанкам.
                </div>
              )}
            </div>
          </aside>
        )}
      </div>
    </div>
  );
};
