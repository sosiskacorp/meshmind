import React, { useEffect, useState } from "react";
import { Cpu, Lock, Search, Send } from "lucide-react";
import { Citation, Peer, SearchHit, askRAG, searchHybrid } from "../api";

interface Props {
  models: string[];
  peers: Peer[];
  initialPrompt?: string;
}

interface ChatTurn {
  role: "user" | "assistant";
  text: string;
  provider?: string;
  model?: string;
  encrypted?: boolean;
  citations?: Citation[];
}

export const RagChat: React.FC<Props> = ({ models, peers, initialPrompt }) => {
  const [query, setQuery] = useState("X25519 шифрование");
  const [hits, setHits] = useState<SearchHit[]>([]);
  const [question, setQuestion] = useState(initialPrompt || "");
  const [targetPeer, setTargetPeer] = useState("local");
  const [selectedModel, setSelectedModel] = useState(models[0] || "");
  const [loading, setLoading] = useState(false);
  const [turns, setTurns] = useState<ChatTurn[]>([
    {
      role: "assistant",
      text: "Задайте вопрос по базе знаний. Гибридный поиск (BM25 + Vector RRF) найдёт точные строки, а ответ сгенерирует локальная Ollama или GPU-узел в LAN (по X25519 E2EE).",
      provider: "MeshMind RAG"
    }
  ]);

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
    }, 150);
    return () => clearTimeout(timer);
  }, [query]);

  const gpuPeers = peers.filter((p) => p.hasOllama && p.models && p.models.length > 0);

  const availableModels =
    targetPeer === "local"
      ? models
      : gpuPeers.find((p) => p.id === targetPeer)?.models || [];

  const handleAsk = async (e: React.FormEvent) => {
    e.preventDefault();
    const q = question.trim();
    if (!q || loading) return;
    setQuestion("");
    setTurns((prev) => [...prev, { role: "user", text: q }]);
    setLoading(true);
    try {
      const res = await askRAG(q, selectedModel || availableModels[0] || "", targetPeer);
      setTurns((prev) => [
        ...prev,
        {
          role: "assistant",
          text: res.answer,
          provider: res.provider,
          model: res.model,
          encrypted: res.encrypted,
          citations: res.citations
        }
      ]);
    } catch {
      setTurns((prev) => [
        ...prev,
        { role: "assistant", text: "Ошибка при обращении к RAG-движку." }
      ]);
    } finally {
      setLoading(false);
    }
  };

  return (
    <div className="rag-layout">
      {/* Left: Instant Hybrid Search */}
      <div className="card" style={{ display: "flex", flexDirection: "column", gap: 12 }}>
        <div style={{ display: "flex", alignItems: "center", justifyContent: "space-between" }}>
          <h3 style={{ margin: 0, fontSize: 15, display: "flex", alignItems: "center", gap: 8 }}>
            <Search size={16} color="#38bdf8" />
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
                <span style={{ color: "#38bdf8" }}>
                  {hit.chunk.relPath} : {hit.chunk.startLine}–{hit.chunk.endLine}
                </span>
                <span className="mono">
                  RRF {hit.score.toFixed(3)} · BM25 {hit.bm25Score.toFixed(1)} · Vec {hit.vectorScore.toFixed(2)}
                </span>
              </div>
              <div className="hit-snippet">{hit.chunk.text}</div>
            </div>
          ))}
          {hits.length === 0 && (
            <div style={{ color: "#94a3b8", fontSize: 13 }}>Введите запрос для поиска по чанкам.</div>
          )}
        </div>
      </div>

      {/* Right: RAG AI Chat with Local/LAN Compute Selector */}
      <div className="card chat-box">
        <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center", gap: 8, flexWrap: "wrap" }}>
          <h3 style={{ margin: 0, fontSize: 15, display: "flex", alignItems: "center", gap: 8 }}>
            <Cpu size={16} color="#818cf8" />
            AI RAG Чат (Compute Sharing)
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
                  LAN GPU: {p.name} (E2EE)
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

        <div className="chat-messages">
          {turns.map((turn, idx) => (
            <div className={`msg ${turn.role}`} key={idx}>
              <div>{turn.text}</div>
              {turn.provider && (
                <div className="msg-meta">
                  {turn.encrypted && <Lock size={11} style={{ verticalAlign: "middle", marginRight: 4 }} />}
                  {turn.provider}
                  {turn.model ? ` · ${turn.model}` : ""}
                  {turn.citations && turn.citations.length > 0
                    ? ` · Источники: ${turn.citations.map((c) => `${c.docName}:${c.startLine}`).join(", ")}`
                    : ""}
                </div>
              )}
            </div>
          ))}
          {loading && <div className="msg assistant">Выполнение гибридного поиска и генерация ответа...</div>}
        </div>

        <form className="row-gap" onSubmit={handleAsk}>
          <input
            className="input"
            value={question}
            onChange={(e) => setQuestion(e.target.value)}
            placeholder="Спросите AI по локальным документам..."
          />
          <button className="btn primary" type="submit" disabled={loading}>
            <Send size={14} />
            Спросить
          </button>
        </form>
      </div>
    </div>
  );
};
