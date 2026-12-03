import React, { useCallback, useEffect, useRef, useState } from "react";
import {
  Archive,
  Bell,
  BellOff,
  BookOpen,
  Check,
  Copy,
  Cpu,
  Download,
  Network,
  Palette,
  Search,
  Share2,
  Shield,
  User,
  UserPlus
} from "lucide-react";
import {
  AITurn,
  ChatMessage,
  ConnectInfo,
  GraphData,
  KBFilterParams,
  MaterialView,
  ModelRuntime,
  ModelStatus,
  Peer,
  StatusResponse,
  TaxonomyResponse,
  TunnelStatus,
  VaultFile,
  connectPeer,
  getAIHistory,
  getAIModels,
  getAIRuntime,
  getChatHistory,
  getConnectInfo,
  getFiles,
  getGraph,
  getMaterials,
  getPeers,
  getStatus,
  getTaxonomy,
  importBackupDB,
  startTunnel,
  switchAIModel,
  unloadAIModels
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
  const [modelRuntime, setModelRuntime] = useState<ModelRuntime>({
    activePeerId: "local",
    activeModel: "",
    profile: "balanced",
    switching: false,
    loadedModels: [],
    totalVramBytes: 0,
    availableModels: []
  });
  const [connectInfo, setConnectInfo] = useState<ConnectInfo | null>(null);
  const [aiHistory, setAiHistory] = useState<AITurn[]>([]);
  const [tunnel, setTunnel] = useState<TunnelStatus>({
    active: false,
    state: "idle",
    progressPct: 0,
    provider: "",
    publicUrl: "",
    cloudflaredInstalled: false
  });
  const [files, setFiles] = useState<VaultFile[]>([]);
  const [chatLog, setChatLog] = useState<ChatMessage[]>([]);

  const [showWizard, setShowWizard] = useState(false);
  const [wizardTab, setWizardTab] = useState<"invite" | "join">("invite");
  const [joinCode, setJoinCode] = useState("");
  const [joinBusy, setJoinBusy] = useState(false);
  const [joinStatus, setJoinStatus] = useState("");
  const [copiedKey, setCopiedKey] = useState("");

  const [showGuide, setShowGuide] = useState(false);
  const [guideSection, setGuideSection] = useState<"start" | "graph" | "ai" | "wan" | "backup">("start");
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
      const [st, pr, ai, aih, fl, ch, rt, ci] = await Promise.all([
        getStatus(),
        getPeers(),
        getAIModels(),
        getAIHistory(),
        getFiles(),
        getChatHistory(),
        getAIRuntime(),
        getConnectInfo().catch(() => null)
      ]);
      setStatus(st);
      setPeers(pr.peers || []);
      setModels(ai.models || []);
      setModelStatus(st.modelStatus || ai.modelStatus || { busy: false, queueLength: 0 });
      setModelRuntime(st.modelRuntime || rt);
      if (ci || st.connectInfo) setConnectInfo(ci || st.connectInfo || null);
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
    const params = new URLSearchParams(window.location.search);
    const autoPeer = params.get("peer") || params.get("invite");
    if (autoPeer) {
      connectPeer(autoPeer)
        .then((p) => {
          notify("Автоподключение", `Узел «${p.name}» добавлен и синхронизирован`);
          loadAll();
        })
        .catch(() => {});
      params.delete("peer");
      params.delete("invite");
      const cleanUrl = params.toString()
        ? `${window.location.pathname}?${params.toString()}`
        : window.location.pathname;
      window.history.replaceState({}, "", cleanUrl);
    }
  }, [loadAll, notify]);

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
        } else if (msg.type === "model_runtime") {
          const rt = msg.payload as ModelRuntime;
          setModelRuntime(rt);
          if (!rt.switching && rt.switchedBy && rt.activeModel) {
            notify("Сквозное переключение ИИ", `${rt.switchedBy}: ${rt.activeModel} (${rt.profile})`);
          }
        } else if (msg.type === "tunnel_updated") {
          setTunnel(msg.payload);
          getConnectInfo().then(setConnectInfo).catch(() => {});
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

  const handleSwitchModel = async (peerId: string, model: string, prof: string) => {
    const rt = await switchAIModel(peerId, model, prof, effectiveName);
    setModelRuntime(rt);
  };

  const handleUnloadModels = async () => {
    const rt = await unloadAIModels();
    setModelRuntime(rt);
    notify("Память GPU очищена", "Все модели выгружены из VRAM");
  };

  const handleCopyText = (key: string, val: string) => {
    navigator.clipboard?.writeText(val).catch(() => {});
    setCopiedKey(key);
    setTimeout(() => setCopiedKey(""), 1600);
  };

  const handleJoinByCode = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!joinCode.trim()) return;
    setJoinBusy(true);
    setJoinStatus("");
    try {
      const p = await connectPeer(joinCode.trim());
      setJoinCode("");
      setJoinStatus(`Подключено: ${p.name} (${p.baseUrl || `${p.ip}:${p.port}`})`);
      notify("Подключение успешно", `Узел «${p.name}» синхронизирован`);
      await loadAll();
    } catch (err) {
      setJoinStatus(err instanceof Error ? `Ошибка: ${err.message}` : "Не удалось подключиться");
    } finally {
      setJoinBusy(false);
    }
  };

  const hasRemoteUrl = Boolean(tunnel.publicUrl || tunnel.vpnUrl);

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
                v4 · Граф CRUD + P2P + AI
              </span>
            </div>
            <div className="brand-sub">
              Кроссплатформенная база знаний, 1-клик подключение и оптимизация VRAM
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
            Инструкции
          </button>

          <button className="btn primary sm" type="button" onClick={() => setShowWizard(true)}>
            <UserPlus size={14} />
            Подключить друга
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
          modelRuntime={modelRuntime}
          aiHistory={aiHistory}
          userName={effectiveName}
          userId={effectiveUserId}
          initialPrompt={ragPrompt}
          onSwitchModel={handleSwitchModel}
          onUnloadModels={handleUnloadModels}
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
          connectInfo={connectInfo}
          userName={effectiveName}
          onSendChat={sendWsChat}
          onRefresh={loadAll}
          onOpenGuide={() => setShowGuide(true)}
          onOpenWizard={() => setShowWizard(true)}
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

      {/* 2-Tab Connect Wizard Modal */}
      {showWizard && (
        <div className="modal-backdrop" onClick={() => setShowWizard(false)}>
          <div className="modal-card wide" onClick={(e) => e.stopPropagation()}>
            <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center" }}>
              <h3 style={{ margin: 0 }}>Подключить друга за 10 секунд</h3>
              <button className="btn sm" type="button" onClick={() => setShowWizard(false)}>
                Закрыть
              </button>
            </div>

            <div className="wizard-tabs">
              <button
                type="button"
                className={`wizard-tab ${wizardTab === "invite" ? "active" : ""}`}
                onClick={() => setWizardTab("invite")}
              >
                1. Я хочу пригласить к себе
              </button>
              <button
                type="button"
                className={`wizard-tab ${wizardTab === "join" ? "active" : ""}`}
                onClick={() => setWizardTab("join")}
              >
                2. У меня есть код / ссылка
              </button>
            </div>

            {wizardTab === "invite" ? (
              <div className="invite-grid">
                <div className="invite-card">
                  <strong>Вариант А: В одном Wi-Fi / Локальной сети</strong>
                  <div style={{ fontSize: 12.5, color: "var(--muted)" }}>
                    Отсканируйте QR-код с телефона или откройте эту ссылку на соседнем ноутбуке:
                  </div>
                  <div style={{ display: "flex", justifyContent: "center" }}>
                    <img className="qr-img" src="/api/qr.png" alt="LAN QR код MeshMind" />
                  </div>
                  <div className="code-block">
                    <span>{connectInfo?.lanUrl || status?.lanUrl}</span>
                    <button
                      className="btn btn-xs"
                      type="button"
                      onClick={() => handleCopyText("lan", connectInfo?.lanUrl || status?.lanUrl || "")}
                    >
                      {copiedKey === "lan" ? <Check size={12} color="var(--green)" /> : <Copy size={12} />}
                    </button>
                  </div>
                </div>

                <div className="invite-card">
                  <strong>Вариант Б: Через Интернет (разные Wi-Fi / города)</strong>
                  <div style={{ fontSize: 12.5, color: "var(--muted)" }}>
                    Бесплатно и без регистрации: MeshMind сам скачает Cloudflare Quick Tunnel в{" "}
                    <code>./data/bin</code> и выдаст короткий код-приглашение.
                  </div>

                  {!tunnel.active ? (
                    <button
                      className="btn primary"
                      type="button"
                      disabled={tunnel.state === "downloading" || tunnel.state === "starting"}
                      onClick={() => startTunnel(true)}
                    >
                      {tunnel.state === "downloading"
                        ? `Скачивание cloudflared (${tunnel.progressPct}%)...`
                        : tunnel.state === "starting"
                          ? "Запуск туннеля..."
                          : "Включить интернет-доступ (1 клик · 0 ₽)"}
                    </button>
                  ) : (
                    <div style={{ display: "flex", justifyContent: "center" }}>
                      <img className="qr-img" src="/api/qr.png?mode=public" alt="WAN QR код MeshMind" />
                    </div>
                  )}

                  {(tunnel.state === "downloading" || tunnel.state === "starting") && (
                    <div className="progress-track">
                      <div className="progress-fill" style={{ width: `${Math.max(12, tunnel.progressPct)}%` }} />
                    </div>
                  )}

                  {connectInfo?.inviteCode && (
                    <div className="invite-code-box">
                      <span>{connectInfo.inviteCode}</span>
                      <button
                        className="btn btn-xs"
                        type="button"
                        onClick={() => handleCopyText("code", connectInfo.inviteCode)}
                      >
                        {copiedKey === "code" ? <Check size={12} color="var(--green)" /> : <Copy size={12} />}
                      </button>
                    </div>
                  )}

                  {connectInfo?.inviteLink && (
                    <div className="code-block">
                      <span>{connectInfo.inviteLink}</span>
                      <button
                        className="btn btn-xs"
                        type="button"
                        onClick={() => handleCopyText("invlink", connectInfo.inviteLink)}
                      >
                        {copiedKey === "invlink" ? <Check size={12} color="var(--green)" /> : <Copy size={12} />}
                      </button>
                    </div>
                  )}
                  {tunnel.error && <div style={{ color: "var(--amber)", fontSize: 12 }}>{tunnel.error}</div>}
                </div>
              </div>
            ) : (
              <form className="invite-card" onSubmit={handleJoinByCode}>
                <strong>Вставьте код-приглашение (MESH-...) или любую ссылку от друга</strong>
                <div style={{ fontSize: 12.5, color: "var(--muted)" }}>
                  Поддерживаются коды <code>MESH-...</code>, ссылки <code>?peer=...</code>, Cloudflare{" "}
                  <code>https://...trycloudflare.com</code> и локальные адреса <code>192.168.1.42:8765</code>.
                </div>
                <input
                  className="input"
                  autoFocus
                  value={joinCode}
                  onChange={(e) => setJoinCode(e.target.value)}
                  placeholder="MESH-... или https://...trycloudflare.com или 192.168.1.42:8765"
                />
                <div className="row-gap">
                  <button className="btn primary" type="submit" disabled={joinBusy}>
                    {joinBusy ? "Подключение..." : "Подключиться и синхронизировать"}
                  </button>
                  {joinStatus && <span className="mono">{joinStatus}</span>}
                </div>
              </form>
            )}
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

      {/* Interactive 5-Section Help Center Modal */}
      {showGuide && (
        <div className="modal-backdrop" onClick={() => setShowGuide(false)}>
          <div className="modal-card wide" onClick={(e) => e.stopPropagation()}>
            <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center", flexWrap: "wrap", gap: 8 }}>
              <h3 style={{ margin: 0 }}>Интерактивный справочник и пошаговые инструкции</h3>
              <button className="btn primary sm" type="button" onClick={() => setShowGuide(false)}>
                Готово
              </button>
            </div>

            <div className="readiness-row">
              <span className={`pill ${models.length > 0 ? "green" : "amber"}`}>
                Ollama: {models.length > 0 ? `${models.length} мод. (${modelRuntime.profile})` : "Fallback"}
              </span>
              <span className={`pill ${tunnel.cloudflaredInstalled ? "green" : ""}`}>
                cloudflared: {tunnel.cloudflaredInstalled ? "готов к работе" : "автоустановка 1-клик"}
              </span>
              <span className="pill green">
                E2EE: X25519 + AES-GCM ({status?.node.fingerprint || "..."})
              </span>
            </div>

            <div className="help-layout">
              <div className="help-sidebar">
                {[
                  { id: "start", title: "1. Быстрый старт" },
                  { id: "graph", title: "2. Граф и CRUD" },
                  { id: "ai", title: "3. ИИ и VRAM" },
                  { id: "wan", title: "4. Без общего Wi-Fi" },
                  { id: "backup", title: "5. Бэкапы и E2EE" }
                ].map((s) => (
                  <button
                    key={s.id}
                    type="button"
                    className={`help-nav-btn ${guideSection === s.id ? "active" : ""}`}
                    onClick={() => setGuideSection(s.id as typeof guideSection)}
                  >
                    {s.title}
                  </button>
                ))}
              </div>

              <div className="help-content">
                {guideSection === "start" && (
                  <>
                    <div className="step-card">
                      <div className="step-num">01</div>
                      <div>
                        <strong>Задайте никнейм</strong>
                        <div className="mono">
                          Никнейм автоматически привязывается к вашим заметкам, сообщениям в P2P-чате и запросам к ИИ. Изменить можно в любой момент в шапке.
                        </div>
                      </div>
                    </div>
                    <div className="step-card">
                      <div className="step-num">02</div>
                      <div>
                        <strong>Откройте «Подключить друга»</strong>
                        <div className="mono">
                          В одном Wi-Fi достаточно показать QR-код. В разных сетях нажмите «Включить интернет-доступ (1 клик)» и перешлите другу короткий код MESH-...
                        </div>
                      </div>
                    </div>
                    <div className="step-card">
                      <div className="step-num">03</div>
                      <div>
                        <strong>Начните работу с графом и AI</strong>
                        <div className="mono">
                          Все материалы, ручные связи, переписки и история ИИ синхронизируются по зашифрованным P2P-каналам автоматически.
                        </div>
                      </div>
                    </div>
                  </>
                )}

                {guideSection === "graph" && (
                  <>
                    <div className="step-card">
                      <div className="step-num">01</div>
                      <div>
                        <strong>Создание и редактирование узлов</strong>
                        <div className="mono">
                          Нажмите «Новый материал» или сделайте двойной клик по пустому месту на графе. Выберите категорию, тему и теги — все фильтры синхронизированы с канвасом.
                        </div>
                      </div>
                    </div>
                    <div className="step-card">
                      <div className="step-num">02</div>
                      <div>
                        <strong>Удаление с P2P-надгробиями (Tombstones)</strong>
                        <div className="mono">
                          Кнопка корзины в инспекторе удаляет узел локально и рассылает отметку удаления по всей P2P-сети, чтобы удалённый материал не возвращался при следующей синхронизации.
                        </div>
                      </div>
                    </div>
                    <div className="step-card">
                      <div className="step-num">03</div>
                      <div>
                        <strong>Полный CRUD связей на графе</strong>
                        <div className="mono">
                          Нажмите «Режим связи» и кликните по двум узлам (или добавьте связь прямо в инспекторе). Подпись ручных связей можно переименовать, а лишние авто-связи — скрыть.
                        </div>
                      </div>
                    </div>
                  </>
                )}

                {guideSection === "ai" && (
                  <>
                    <div className="step-card">
                      <div className="step-num">01</div>
                      <div>
                        <strong>Сквозное переключение моделей</strong>
                        <div className="mono">
                          Выбор модели, GPU-пира или профиля ресурсов синхронизируется с командой по WebSocket: переписка и контекст RAG не сбрасываются.
                        </div>
                      </div>
                    </div>
                    <div className="step-card">
                      <div className="step-num">02</div>
                      <div>
                        <strong>Профили ресурсов под 8 ГБ VRAM</strong>
                        <div className="mono">
                          «Эконом 2K» (2048 ctx, keep_alive 2m), «Баланс 4K» (4096 ctx, 5m) и «Макс 8K» (8192 ctx, 15m). Перед сменой модели старая автоматически выгружается из VRAM.
                        </div>
                      </div>
                    </div>
                    <div className="step-card">
                      <div className="step-num">03</div>
                      <div style={{ width: "100%" }}>
                        <strong>Быстрая лёгкая модель (если мало VRAM)</strong>
                        <div className="code-block" style={{ marginTop: 6 }}>
                          <span>ollama pull qwen2.5:3b</span>
                          <button
                            className="btn btn-xs"
                            type="button"
                            onClick={() => handleCopyText("pull", "ollama pull qwen2.5:3b")}
                          >
                            {copiedKey === "pull" ? <Check size={12} color="var(--green)" /> : <Copy size={12} />}
                          </button>
                        </div>
                      </div>
                    </div>
                  </>
                )}

                {guideSection === "wan" && (
                  <>
                    <div className="step-card">
                      <div className="step-num">01</div>
                      <div>
                        <strong>Автоустановка Cloudflare Quick Tunnel</strong>
                        <div className="mono">
                          MeshMind сам скачает официальный бинарник cloudflared в ./data/bin при первом нажатии «Включить интернет-доступ» и выдаст HTTPS-адрес + код MESH-...
                        </div>
                      </div>
                    </div>
                    <div className="step-card">
                      <div className="step-num">02</div>
                      <div>
                        <strong>Виртуальная локалка Tailscale / ZeroTier</strong>
                        <div className="mono">
                          Если на ПК установлен Tailscale или ZeroTier, MeshMind автоматически определяет VPN-интерфейс и подставляет его адрес в мастер подключения.
                        </div>
                      </div>
                    </div>
                  </>
                )}

                {guideSection === "backup" && (
                  <>
                    <div className="step-card">
                      <div className="step-num">01</div>
                      <div>
                        <strong>Сквозное шифрование (E2EE)</strong>
                        <div className="mono">
                          Сообщения, пересылка файлов и проксирование AI-запросов между пирами защищены ключами X25519 + AES-GCM-256.
                        </div>
                      </div>
                    </div>
                    <div className="step-card">
                      <div className="step-num">02</div>
                      <div>
                        <strong>Экспорт и импорт базы знаний</strong>
                        <div className="mono">
                          В разделе «Бэкап» можно скачать полный дамп базы знаний (.json), переписку (.md) и историю ИИ (.md) или восстановить состояние на новом ПК.
                        </div>
                      </div>
                    </div>
                  </>
                )}
              </div>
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
