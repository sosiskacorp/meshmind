import React, { useCallback, useEffect, useRef, useState } from "react";
import {
  Archive,
  Bell,
  BellOff,
  BookOpen,
  Copy,
  Cpu,
  Download,
  Network,
  Palette,
  QrCode,
  Search,
  Share2,
  Shield,
  User
} from "lucide-react";
import {
  AITurn,
  ChatMessage,
  GraphData,
  KBFilterParams,
  MaterialView,
  ModelStatus,
  Peer,
  StatusResponse,
  TaxonomyResponse,
  TunnelStatus,
  VaultFile,
  getAIHistory,
  getAIModels,
  getChatHistory,
  getFiles,
  getGraph,
  getMaterials,
  getPeers,
  getStatus,
  getTaxonomy,
  importBackupDB
} from "./api";
import { KnowledgeGraph } from "./components/KnowledgeGraph";
import { RagChat } from "./components/RagChat";
import { MeshPeers } from "./components/MeshPeers";

type TabId = "graph" | "rag" | "mesh";
type ThemeId = "midnight" | "nord" | "mocha" | "daylight";

interface UserProfile {
  userId: string;
  nickname: string;
}

interface ToastItem {
  id: string;
  title: string;
  body: string;
}

const THEMES: { id: ThemeId; label: string }[] = [
  { id: "midnight", label: "Midnight" },
  { id: "nord", label: "Nord" },
  { id: "mocha", label: "Mocha" },
  { id: "daylight", label: "Daylight" }
];

function loadSavedProfile(): UserProfile | null {
  try {
    const raw = localStorage.getItem("meshmind_profile");
    if (!raw) return null;
    const p = JSON.parse(raw);
    if (p?.nickname && p?.userId) return p;
  } catch {
    // ignore
  }
  return null;
}

function playNotificationBeep() {
  try {
    const AudioCtx = window.AudioContext || (window as unknown as { webkitAudioContext: typeof AudioContext }).webkitAudioContext;
    if (!AudioCtx) return;
    const ctx = new AudioCtx();
    const osc = ctx.createOscillator();
    const gain = ctx.createGain();
    osc.type = "sine";
    osc.frequency.setValueAtTime(660, ctx.currentTime);
    osc.frequency.exponentialRampToValueAtTime(880, ctx.currentTime + 0.08);
    gain.gain.setValueAtTime(0.05, ctx.currentTime);
    gain.gain.exponentialRampToValueAtTime(0.001, ctx.currentTime + 0.16);
    osc.connect(gain);
    gain.connect(ctx.destination);
    osc.start();
    osc.stop(ctx.currentTime + 0.17);
  } catch {
    // ignore autoplay restriction
  }
}

export default function App() {
  const [tab, setTab] = useState<TabId>("graph");
  const tabRef = useRef<TabId>("graph");
  tabRef.current = tab;

  const [theme, setTheme] = useState<ThemeId>(() => {
    const saved = localStorage.getItem("meshmind_theme") as ThemeId | null;
    return saved && THEMES.some((t) => t.id === saved) ? saved : "midnight";
  });

  const [profile, setProfile] = useState<UserProfile | null>(() => loadSavedProfile());
  const [nickInput, setNickInput] = useState("");
  const [soundEnabled, setSoundEnabled] = useState(true);
  const [toasts, setToasts] = useState<ToastItem[]>([]);
  const [unreadRag, setUnreadRag] = useState(0);
  const [unreadMesh, setUnreadMesh] = useState(0);

  const [status, setStatus] = useState<StatusResponse | null>(null);
  const [filters, setFilters] = useState<KBFilterParams>({});
  const filtersRef = useRef<KBFilterParams>({});
  filtersRef.current = filters;

  const [graph, setGraph] = useState<GraphData>({ nodes: [], edges: [] });
  const [materials, setMaterials] = useState<MaterialView[]>([]);
  const [taxonomy, setTaxonomy] = useState<TaxonomyResponse>({
    categories: [],
    topics: [],
    authors: [],
    tags: []
  });

  const [peers, setPeers] = useState<Peer[]>([]);
  const [models, setModels] = useState<string[]>([]);
  const [modelStatus, setModelStatus] = useState<ModelStatus>({ busy: false, queueLength: 0 });
  const [aiHistory, setAiHistory] = useState<AITurn[]>([]);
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
  const [showGuide, setShowGuide] = useState(false);
  const [showBackup, setShowBackup] = useState(false);
  const [backupMsg, setBackupMsg] = useState("");
  const [ragPrompt, setRagPrompt] = useState<string | undefined>(undefined);
  const wsRef = useRef<WebSocket | null>(null);

  useEffect(() => {
    document.body.setAttribute("data-theme", theme);
    localStorage.setItem("meshmind_theme", theme);
  }, [theme]);

  const notify = useCallback(
    (title: string, body: string) => {
      const id = `${Date.now()}-${Math.random()}`;
      setToasts((prev) => [...prev.slice(-3), { id, title, body }]);
      setTimeout(() => {
        setToasts((prev) => prev.filter((t) => t.id !== id));
      }, 4500);

      if (soundEnabled) {
        playNotificationBeep();
      }
      if (
        document.hidden &&
        "Notification" in window &&
        Notification.permission === "granted"
      ) {
        try {
          new Notification(title, { body });
        } catch {
          // ignore
        }
      }
    },
    [soundEnabled]
  );

  const loadKB = useCallback(async (activeFilters?: KBFilterParams) => {
    const f = activeFilters ?? filtersRef.current;
    try {
      const [gr, mats, tax] = await Promise.all([
        getGraph(f),
        getMaterials(f),
        getTaxonomy()
      ]);
      setGraph(gr);
      setMaterials(mats);
      setTaxonomy(tax);
    } catch {
      // ignore
    }
  }, []);

  const loadAll = useCallback(async () => {
    try {
      const [st, pr, ai, aih, fl, ch] = await Promise.all([
        getStatus(),
        getPeers(),
        getAIModels(),
        getAIHistory(),
        getFiles(),
        getChatHistory()
      ]);
      setStatus(st);
      setPeers(pr.peers || []);
      setModels(ai.models || []);
      setModelStatus(st.modelStatus || ai.modelStatus || { busy: false, queueLength: 0 });
      setAiHistory(aih || []);
      setTunnel(st.tunnel);
      setFiles(fl || []);
      setChatLog(ch || []);
      await loadKB(filtersRef.current);
    } catch {
      // backend still starting
    }
  }, [loadKB]);

  useEffect(() => {
    loadKB(filters);
  }, [filters, loadKB]);

  useEffect(() => {
    loadAll();
    const proto = window.location.protocol === "https:" ? "wss" : "ws";
    const ws = new WebSocket(`${proto}://${window.location.host}/ws`);
    wsRef.current = ws;

    ws.onmessage = (evt) => {
      try {
        const msg = JSON.parse(evt.data);
        if (msg.type === "chat") {
          const cm = msg.payload as ChatMessage;
          setChatLog((prev) => [...prev, cm]);
          const myNick = loadSavedProfile()?.nickname;
          if (cm.sender !== myNick) {
            if (tabRef.current !== "mesh") setUnreadMesh((c) => c + 1);
            notify(`Новое сообщение: ${cm.sender}`, cm.text);
          }
        } else if (msg.type === "file_added") {
          setFiles((prev) => [msg.payload, ...prev.filter((f) => f.id !== msg.payload.id)]);
          notify("Новый файл в комнате", msg.payload.name);
        } else if (msg.type === "peers_updated") {
          setPeers(msg.payload || []);
        } else if (msg.type === "model_status") {
          setModelStatus(msg.payload);
        } else if (msg.type === "tunnel_updated") {
          setTunnel(msg.payload);
        } else if (msg.type === "ai_turn_started") {
          const turn = msg.payload as AITurn;
          setAiHistory((prev) => [...prev, { ...turn, streaming: true }]);
        } else if (msg.type === "ai_stream") {
          const { id, delta } = msg.payload as { id: string; delta: string };
          setAiHistory((prev) =>
            prev.map((t) => (t.id === id ? { ...t, answer: (t.answer || "") + delta } : t))
          );
        } else if (msg.type === "ai_turn_completed") {
          const turn = msg.payload as AITurn;
          setAiHistory((prev) => {
            const exists = prev.some((t) => t.id === turn.id);
            if (exists) {
              return prev.map((t) => (t.id === turn.id ? { ...turn, streaming: false } : t));
            }
            return [...prev, { ...turn, streaming: false }];
          });
          if (tabRef.current !== "rag") setUnreadRag((c) => c + 1);
          notify(
            turn.cancelled ? "Запрос ИИ отменён" : `Ответ ИИ готов (${turn.askedBy})`,
            turn.question
          );
        } else if (msg.type === "kb_updated" || msg.type === "graph_updated") {
          loadKB(filtersRef.current);
          if (msg.type === "kb_updated" && msg.payload?.kind === "sync") {
            notify("P2P База знаний", "Получены обновления материалов от пира");
          }
        }
      } catch {
        // ignore malformed frame
      }
    };

    return () => {
      ws.close();
    };
  }, [loadAll, loadKB, notify]);

  const effectiveName = profile?.nickname || status?.node.name || "Участник";
  const effectiveUserId = profile?.userId || status?.node.id || "local-user";

  const saveProfileNickname = (nick: string) => {
    const clean = nick.trim();
    if (!clean) return;
    const next: UserProfile = {
      userId: profile?.userId || `u-${Math.random().toString(36).slice(2, 8)}`,
      nickname: clean
    };
    setProfile(next);
    localStorage.setItem("meshmind_profile", JSON.stringify(next));
  };

  const sendWsChat = (text: string) => {
    if (!wsRef.current || wsRef.current.readyState !== WebSocket.OPEN) return;
    wsRef.current.send(
      JSON.stringify({
        type: "chat",
        sender: effectiveName,
        senderId: effectiveUserId,
        text
      })
    );
  };

  const handleTabSwitch = (next: TabId) => {
    setTab(next);
    if (next === "rag") setUnreadRag(0);
    if (next === "mesh") setUnreadMesh(0);
  };

  const handleImportBackup = async (file: File | undefined) => {
    if (!file) return;
    setBackupMsg("Восстановление...");
    try {
      const txt = await file.text();
      const res = await importBackupDB(txt);
      await loadAll();
      setBackupMsg(`Восстановлено документов: ${res.documents}`);
      notify("Бэкап восстановлен", `Импортировано документов: ${res.documents}`);
    } catch (err) {
      setBackupMsg(err instanceof Error ? err.message : "Ошибка импорта");
    }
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
                v3 · LAN / WAN P2P + AI
              </span>
            </div>
            <div className="brand-sub">
              Кроссплатформенная база знаний, обмен файлами и общий Ollama RAG
            </div>
          </div>
        </div>

        <div className="status-pills">
          <label className="pill" title="Ваш никнейм отображается в базе знаний, чате и при запросах к ИИ">
            <User size={13} color="var(--accent)" />
            <input
              className="name-pill-input"
              value={profile?.nickname || ""}
              onChange={(e) => saveProfileNickname(e.target.value)}
              placeholder="Никнейм"
              aria-label="Ваш никнейм"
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
                ? `Ollama: ${models.length} мод.`
                : "Ollama: Fallback"}
          </span>

          <label className="pill" style={{ gap: 4, padding: "2px 8px" }}>
            <Palette size={13} color="var(--accent)" />
            <select
              className="theme-select"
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

          <button
            className="btn sm"
            type="button"
            onClick={() => {
              const next = !soundEnabled;
              setSoundEnabled(next);
              if (next && "Notification" in window && Notification.permission === "default") {
                Notification.requestPermission().catch(() => {});
              }
            }}
            title="Звук и системные уведомления"
          >
            {soundEnabled ? <Bell size={14} color="var(--green)" /> : <BellOff size={14} />}
          </button>

          <button className="btn sm" type="button" onClick={() => setShowBackup(true)}>
            <Archive size={14} />
            Бэкап
          </button>

          <button className="btn sm" type="button" onClick={() => setShowGuide(true)}>
            <BookOpen size={14} />
            Гайд
          </button>

          <button className="btn primary sm" type="button" onClick={() => setShowQR(true)}>
            <QrCode size={14} />
            QR
          </button>
        </div>
      </header>

      <nav className="tabs-nav" aria-label="Разделы MeshMind">
        <button
          className={`tab-btn ${tab === "graph" ? "active" : ""}`}
          type="button"
          onClick={() => handleTabSwitch("graph")}
        >
          <Share2 size={15} />
          База знаний и Граф ({materials.length})
        </button>
        <button
          className={`tab-btn ${tab === "rag" ? "active" : ""}`}
          type="button"
          onClick={() => handleTabSwitch("rag")}
        >
          <Search size={15} />
          Поиск и AI RAG
          {unreadRag > 0 && <span className="unread-badge">{unreadRag}</span>}
        </button>
        <button
          className={`tab-btn ${tab === "mesh" ? "active" : ""}`}
          type="button"
          onClick={() => handleTabSwitch("mesh")}
        >
          <Network size={15} />
          Сеть (LAN / WAN), Чат и Файлы ({peers.length + 1})
          {unreadMesh > 0 && <span className="unread-badge">{unreadMesh}</span>}
        </button>
      </nav>

      {tab === "graph" && (
        <KnowledgeGraph
          graph={graph}
          materials={materials}
          taxonomy={taxonomy}
          filters={filters}
          theme={theme}
          userId={effectiveUserId}
          userName={effectiveName}
          onFiltersChange={setFilters}
          onReloadKB={() => loadKB(filters)}
          onAskAboutFile={(fileName) => {
            setRagPrompt(`Объясни ключевые идеи и структуру файла ${fileName}`);
            handleTabSwitch("rag");
          }}
          onNotify={notify}
        />
      )}

      {tab === "rag" && (
        <RagChat
          models={models}
          peers={peers}
          modelStatus={modelStatus}
          aiHistory={aiHistory}
          userName={effectiveName}
          userId={effectiveUserId}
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
          onOpenGuide={() => setShowGuide(true)}
        />
      )}

      {/* First-Launch Nickname Onboarding Modal */}
      {!profile && (
        <div className="modal-backdrop">
          <form
            className="modal-card narrow"
            onSubmit={(e) => {
              e.preventDefault();
              saveProfileNickname(nickInput || status?.node.name || "Разработчик");
            }}
          >
            <h3 style={{ margin: 0 }}>Добро пожаловать в MeshMind</h3>
            <div style={{ fontSize: 13, color: "var(--muted)" }}>
              Укажите ваш никнейм — он автоматически привяжется к создаваемым материалам, сообщениям чата и запросам к ИИ.
            </div>
            <input
              className="input"
              autoFocus
              required
              value={nickInput}
              onChange={(e) => setNickInput(e.target.value)}
              placeholder="Например: Санёк или Семён"
            />
            <button className="btn primary" type="submit" style={{ width: "100%" }}>
              Войти в MeshMind
            </button>
          </form>
        </div>
      )}

      {/* QR Modal */}
      {showQR && (
        <div className="modal-backdrop" onClick={() => setShowQR(false)}>
          <div className="modal-card narrow" onClick={(e) => e.stopPropagation()}>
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

      {/* Backup & Export Modal */}
      {showBackup && (
        <div className="modal-backdrop" onClick={() => setShowBackup(false)}>
          <div className="modal-card" onClick={(e) => e.stopPropagation()}>
            <h3 style={{ margin: 0 }}>Сохранение БД, переписок и истории ИИ</h3>
            <div style={{ fontSize: 13, color: "var(--muted)" }}>
              Все данные автоматически сохраняются в <code>./data/meshmind_db.json</code>. Вы также можете скачать полную резервную копию или отдельные отчёты.
            </div>

            <div style={{ display: "flex", flexDirection: "column", gap: 8 }}>
              <a className="btn primary" href="/api/export/db">
                <Download size={14} />
                Скачать полный бэкап БД + файлы (.json)
              </a>
              <a className="btn" href="/api/export/chat">
                <Download size={14} />
                Скачать переписку чата (.md)
              </a>
              <a className="btn" href="/api/export/ai-history">
                <Download size={14} />
                Скачать историю общения с ИИ (.md)
              </a>
            </div>

            <label className="dropzone">
              <strong>Восстановить из бэкапа (.json)</strong>
              <div className="mono">Восстанавливает базу знаний, категории, чат и историю ИИ</div>
              <input
                type="file"
                accept=".json"
                hidden
                onChange={(e) => handleImportBackup(e.target.files?.[0])}
              />
            </label>
            {backupMsg && <div className="mono" style={{ color: "var(--green)" }}>{backupMsg}</div>}

            <div className="row-gap" style={{ justifyContent: "flex-end" }}>
              <button className="btn" type="button" onClick={() => setShowBackup(false)}>
                Закрыть
              </button>
            </div>
          </div>
        </div>
      )}

      {/* Setup Guide Modal */}
      {showGuide && (
        <div className="modal-backdrop" onClick={() => setShowGuide(false)}>
          <div className="modal-card" onClick={(e) => e.stopPropagation()}>
            <h3 style={{ margin: 0 }}>Гайд: доступ без одного Wi-Fi и быстрая Ollama</h3>

            <div style={{ fontSize: 13, lineHeight: 1.5 }}>
              <strong>1. Подключение через интернет (Cloudflare Tunnel, 0 ₽, без регистрации):</strong>
              <div className="code-block" style={{ marginTop: 6 }}>
                <span>winget install Cloudflare.cloudflared</span>
                <button
                  className="btn sm"
                  type="button"
                  onClick={() => navigator.clipboard?.writeText("winget install Cloudflare.cloudflared")}
                >
                  <Copy size={12} />
                </button>
              </div>
              <div className="mono" style={{ marginTop: 4 }}>
                После установки перезапустите MeshMind и нажмите «Запустить Cloudflare Tunnel» на вкладке Сеть — получите https://...trycloudflare.com.
              </div>
            </div>

            <div style={{ fontSize: 13, lineHeight: 1.5 }}>
              <strong>2. Виртуальная локалка (если хочется прямой P2P без туннелей):</strong>
              <div className="mono" style={{ marginTop: 4 }}>
                Установите бесплатный <strong>Tailscale</strong> или <strong>ZeroTier</strong> на оба ПК — MeshMind сам определит VPN-интерфейс и покажет адрес.
              </div>
            </div>

            <div style={{ fontSize: 13, lineHeight: 1.5 }}>
              <strong>3. Если локальная Ollama долго думает (холодный старт на 8 ГБ VRAM):</strong>
              <div className="code-block" style={{ marginTop: 6 }}>
                <span>ollama pull qwen2.5:3b</span>
                <button
                  className="btn sm"
                  type="button"
                  onClick={() => navigator.clipboard?.writeText("ollama pull qwen2.5:3b")}
                >
                  <Copy size={12} />
                </button>
              </div>
              <div className="mono" style={{ marginTop: 4 }}>
                Лёгкая модель (~2 ГБ) отвечает за 1–3 секунды. А для 7B–9B моделей MeshMind теперь использует стриминг и <code>num_ctx: 4096</code>, плюс есть кнопка «Отменить».
              </div>
            </div>

            <div className="row-gap" style={{ justifyContent: "flex-end" }}>
              <button className="btn primary" type="button" onClick={() => setShowGuide(false)}>
                Понятно
              </button>
            </div>
          </div>
        </div>
      )}

      {/* Corner Toast Notifications */}
      <div className="toast-stack" aria-live="polite">
        {toasts.map((t) => (
          <div className="toast" key={t.id}>
            <strong style={{ color: "var(--accent)" }}>{t.title}</strong>
            <span>{t.body}</span>
          </div>
        ))}
      </div>
    </div>
  );
}
