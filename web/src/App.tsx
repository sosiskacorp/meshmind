import React, { useCallback, useEffect, useRef, useState } from "react";
import {
  Archive,
  Bell,
  BellOff,
  BookOpen,
  Cpu,
  Layers,
  Lock,
  Network,
  Palette,
  Search,
  Share2,
  Shield,
  SlidersHorizontal,
  User,
  UserPlus
} from "lucide-react";
import {
  AITurn,
  ChatMessage,
  ClientSession,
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
  WorkspaceSession,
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
  getSessionToken,
  getSessions,
  getStatus,
  getTaxonomy,
  joinSession,
  setSessionToken,
  switchAIModel,
  unloadAIModels
} from "./api";
import { KnowledgeGraph } from "./components/KnowledgeGraph";
import { RagChat } from "./components/RagChat";
import { MeshPeers } from "./components/MeshPeers";
import { OnboardingModal } from "./components/OnboardingModal";
import { BackupModal } from "./components/BackupModal";
import { ConnectWizardModal } from "./components/ConnectWizardModal";
import { HelpCenterModal } from "./components/HelpCenterModal";
import { SessionManagerModal } from "./components/SessionManagerModal";
import { MobileSettingsSheet } from "./components/MobileSettingsSheet";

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
  const [copiedKey, setCopiedKey] = useState("");
  const [showGuide, setShowGuide] = useState(false);
  const [showBackup, setShowBackup] = useState(false);
  const [ragPrompt, setRagPrompt] = useState<string | undefined>(undefined);
  const wsRef = useRef<WebSocket | null>(null);

  const [sessions, setSessions] = useState<WorkspaceSession[]>([]);
  const [clients, setClients] = useState<ClientSession[]>([]);
  const [onlineCount, setOnlineCount] = useState(0);
  const [myClientId, setMyClientId] = useState("");
  const [activeSessionId, setActiveSessionId] = useState<string>(() => {
    try {
      return localStorage.getItem("meshmind_active_session") || "default";
    } catch {
      return "default";
    }
  });
  const activeSessionRef = useRef(activeSessionId);
  activeSessionRef.current = activeSessionId;
  const [showSessions, setShowSessions] = useState(false);
  const [showMobileMenu, setShowMobileMenu] = useState(false);
  const [pendingPinSessionId, setPendingPinSessionId] = useState("");
  const [unreadBySession, setUnreadBySession] = useState<Record<string, number>>({});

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

  const sendWsPresence = useCallback((type: "hello" | "join_session", sessionId: string, overrideNick?: string, overrideUserId?: string) => {
    if (!wsRef.current || wsRef.current.readyState !== WebSocket.OPEN) return;
    const saved = loadSavedProfile();
    wsRef.current.send(
      JSON.stringify({
        type,
        token: getSessionToken(),
        sessionId,
        userId: overrideUserId || saved?.userId || "local-user",
        nickname: overrideNick || saved?.nickname || "Участник"
      })
    );
  }, []);

  const refreshSessionsState = useCallback(async () => {
    try {
      const res = await getSessions();
      setSessions(res.sessions || []);
      setClients(res.clients || []);
      setOnlineCount(res.onlineCount || 0);
    } catch {
      // ignore
    }
  }, []);

  const loadSessionScopedData = useCallback(async (sid: string) => {
    const [aih, ch] = await Promise.all([
      getAIHistory(sid),
      getChatHistory(sid).catch(() => [])
    ]);
    setAiHistory(aih || []);
    setChatLog(ch || []);
  }, []);

  const loadAll = useCallback(async () => {
    try {
      const saved = loadSavedProfile();
      const desiredSid = activeSessionRef.current || "default";
      let resolvedSid = desiredSid;

      try {
        const joined = await joinSession(desiredSid, {
          userId: saved?.userId || "local-user",
          nickname: saved?.nickname || "Участник"
        });
        setSessionToken(joined.token);
        setMyClientId(joined.clientId);
        resolvedSid = joined.session.id;
      } catch {
        const fallbackJoin = await joinSession("default", {
          userId: saved?.userId || "local-user",
          nickname: saved?.nickname || "Участник"
        }).catch(() => null);
        if (fallbackJoin) {
          setSessionToken(fallbackJoin.token);
          setMyClientId(fallbackJoin.clientId);
        }
        resolvedSid = "default";
        if (desiredSid !== "default") {
          setPendingPinSessionId(desiredSid);
          setShowSessions(true);
        }
      }

      activeSessionRef.current = resolvedSid;
      setActiveSessionId(resolvedSid);
      try {
        localStorage.setItem("meshmind_active_session", resolvedSid);
      } catch {
        // ignore
      }
      sendWsPresence("hello", resolvedSid);

      const [st, pr, ai, aih, fl, ch, rt, ci, sessRes] = await Promise.all([
        getStatus(),
        getPeers(),
        getAIModels(),
        getAIHistory(resolvedSid),
        getFiles(),
        getChatHistory(resolvedSid).catch(() => []),
        getAIRuntime(),
        getConnectInfo().catch(() => null),
        getSessions()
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
      setSessions(sessRes.sessions || []);
      setClients(sessRes.clients || []);
      setOnlineCount(sessRes.onlineCount ?? st.onlineCount ?? 0);
      await loadKB(filtersRef.current);
    } catch {
      // backend still starting
    }
  }, [loadKB, sendWsPresence]);

  const switchToSession = useCallback(
    async (nextSessionId: string, pin?: string) => {
      const saved = loadSavedProfile();
      const joined = await joinSession(nextSessionId, {
        pin,
        userId: saved?.userId || status?.node.id || "local-user",
        nickname: saved?.nickname || status?.node.name || "Участник"
      });
      setSessionToken(joined.token);
      setMyClientId(joined.clientId);
      activeSessionRef.current = joined.session.id;
      setActiveSessionId(joined.session.id);
      try {
        localStorage.setItem("meshmind_active_session", joined.session.id);
      } catch {
        // ignore
      }
      setUnreadBySession((prev) => {
        const next = { ...prev };
        delete next[joined.session.id];
        return next;
      });
      setPendingPinSessionId("");
      sendWsPresence("join_session", joined.session.id);
      await Promise.all([loadSessionScopedData(joined.session.id), refreshSessionsState()]);
    },
    [loadSessionScopedData, refreshSessionsState, sendWsPresence, status?.node.id, status?.node.name]
  );

  useEffect(() => {
    loadKB(filters);
  }, [filters, loadKB]);

  useEffect(() => {
    const params = new URLSearchParams(window.location.search);
    const autoPeer = params.get("peer") || params.get("invite");
    const requestedSession = params.get("session");
    if (requestedSession) {
      activeSessionRef.current = requestedSession;
      setActiveSessionId(requestedSession);
      try {
        localStorage.setItem("meshmind_active_session", requestedSession);
      } catch {
        // ignore
      }
      params.delete("session");
    }
    if (autoPeer) {
      connectPeer(autoPeer)
        .then((p) => {
          notify("Автоподключение", `Узел «${p.name}» добавлен и синхронизирован`);
          loadAll();
        })
        .catch(() => {});
      params.delete("peer");
      params.delete("invite");
    }
    if (autoPeer || requestedSession) {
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

    ws.onopen = () => {
      sendWsPresence("hello", activeSessionRef.current);
    };

    ws.onmessage = (evt) => {
      try {
        const msg = JSON.parse(evt.data);
        if (msg.type === "chat") {
          const cm = msg.payload as ChatMessage;
          const sid = cm.sessionId || "default";
          if (sid === activeSessionRef.current) {
            setChatLog((prev) => [...prev, cm]);
          } else {
            setUnreadBySession((prev) => ({ ...prev, [sid]: (prev[sid] || 0) + 1 }));
          }
          const myNick = loadSavedProfile()?.nickname;
          if (cm.sender !== myNick) {
            if (sid === activeSessionRef.current && tabRef.current !== "mesh") setUnreadMesh((c) => c + 1);
            notify(`Новое сообщение (${cm.sender})`, cm.text);
          }
        } else if (msg.type === "file_added") {
          setFiles((prev) => [msg.payload, ...prev.filter((f) => f.id !== msg.payload.id)]);
          notify("Новый файл в комнате", msg.payload.name);
        } else if (msg.type === "peers_updated") {
          setPeers(msg.payload || []);
        } else if (msg.type === "sessions_updated") {
          const updatedList = (msg.payload?.sessions || []) as WorkspaceSession[];
          refreshSessionsState();
          if (updatedList.length > 0 && !updatedList.some((s) => s.id === activeSessionRef.current)) {
            switchToSession("default").catch(() => {});
            notify("Сессия удалена", "Вы переключены в «Общую сессию»");
          }
        } else if (msg.type === "presence_updated") {
          if (Array.isArray(msg.payload?.clients)) {
            setClients(msg.payload.clients);
          }
          if (typeof msg.payload?.onlineCount === "number") {
            setOnlineCount(msg.payload.onlineCount);
          }
          refreshSessionsState();
        } else if (msg.type === "session_revoked") {
          setSessionToken("");
          setMyClientId("");
          notify("Сессия завершена", msg.payload?.reason || "Вы были отключены от сессии");
          switchToSession("default").catch(() => {});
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
          const sid = turn.sessionId || "default";
          if (sid === activeSessionRef.current) {
            setAiHistory((prev) => [...prev, { ...turn, streaming: true }]);
          }
        } else if (msg.type === "ai_stream") {
          const { id, sessionId, delta } = msg.payload as { id: string; sessionId?: string; delta: string };
          const sid = sessionId || "default";
          if (sid === activeSessionRef.current) {
            setAiHistory((prev) =>
              prev.map((t) => (t.id === id ? { ...t, answer: (t.answer || "") + delta } : t))
            );
          }
        } else if (msg.type === "ai_turn_completed") {
          const turn = msg.payload as AITurn;
          const sid = turn.sessionId || "default";
          if (sid === activeSessionRef.current) {
            setAiHistory((prev) => {
              const exists = prev.some((t) => t.id === turn.id);
              if (exists) {
                return prev.map((t) => (t.id === turn.id ? { ...turn, streaming: false } : t));
              }
              return [...prev, { ...turn, streaming: false }];
            });
            if (tabRef.current !== "rag") setUnreadRag((c) => c + 1);
          } else {
            setUnreadBySession((prev) => ({ ...prev, [sid]: (prev[sid] || 0) + 1 }));
          }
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
  }, [loadAll, loadKB, notify, refreshSessionsState, sendWsPresence, switchToSession]);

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
    sendWsPresence("hello", activeSessionRef.current, clean, next.userId);
  };

  const sendWsChat = (text: string) => {
    if (!wsRef.current || wsRef.current.readyState !== WebSocket.OPEN) return;
    wsRef.current.send(
      JSON.stringify({
        type: "chat",
        sessionId: activeSessionRef.current,
        sender: effectiveName,
        senderId: effectiveUserId,
        text
      })
    );
  };

  const activeSessionObj = sessions.find((s) => s.id === activeSessionId);
  const activeSessionName = activeSessionObj?.name || "Общая сессия";
  const activeSessionHasPin = Boolean(activeSessionObj?.hasPin);

  const handleTabSwitch = (next: TabId) => {
    setTab(next);
    if (next === "rag") setUnreadRag(0);
    if (next === "mesh") setUnreadMesh(0);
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

  const toggleSoundNotifications = () => {
    const next = !soundEnabled;
    setSoundEnabled(next);
    if (next && "Notification" in window && Notification.permission === "default") {
      Notification.requestPermission().catch(() => {});
    }
  };

  return (
    <div className="app-shell">
      <header className="topbar">
        <div className="brand">
          <div className="brand-icon">
            <Share2 size={18} />
          </div>
          <div>
            <div className="brand-title">MeshMind</div>
            <div className="brand-sub desktop-only">
              Локальная P2P-база знаний, граф связей и общий AI
            </div>
          </div>
        </div>

        <div className="status-pills">
          <button
            className="btn sm session-pill-btn"
            type="button"
            onClick={() => setShowSessions(true)}
            title="Переключить рабочую сессию или посмотреть участников онлайн"
          >
            {activeSessionHasPin ? <Lock size={13} color="var(--amber)" /> : <Layers size={13} color="var(--accent)" />}
            <span className="session-pill-name">{activeSessionName}</span>
            <span className="session-online-badge">{onlineCount}</span>
          </button>

          <label className="pill desktop-only" title="Ваш никнейм отображается в базе знаний, чате и при запросах к ИИ">
            <User size={13} color="var(--accent)" />
            <input
              className="name-pill-input"
              value={profile?.nickname || ""}
              onChange={(e) => saveProfileNickname(e.target.value)}
              placeholder="Никнейм"
              aria-label="Ваш никнейм"
            />
          </label>

          <span className="pill desktop-only">
            <Shield size={13} color="var(--green)" />
            {status?.node.fingerprint || "..."}
          </span>

          <span className={`pill desktop-only ${modelStatus.busy ? "amber" : models.length > 0 ? "green" : ""}`}>
            <span className={`pulse-dot ${modelStatus.busy ? "busy" : ""}`} />
            <Cpu size={13} />
            {modelStatus.busy
              ? `Занята: ${modelStatus.activeUser}`
              : models.length > 0
                ? `Ollama: ${models.length} мод.`
                : "Ollama: Fallback"}
          </span>

          <label className="pill desktop-only" style={{ gap: 4, padding: "2px 8px" }}>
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
            className="btn sm desktop-only"
            type="button"
            onClick={toggleSoundNotifications}
            title="Звук и системные уведомления"
          >
            {soundEnabled ? <Bell size={14} color="var(--green)" /> : <BellOff size={14} />}
          </button>

          <button className="btn sm desktop-only" type="button" onClick={() => setShowBackup(true)}>
            <Archive size={14} />
            Бэкап
          </button>

          <button className="btn sm desktop-only" type="button" onClick={() => setShowGuide(true)}>
            <BookOpen size={14} />
            Инструкции
          </button>

          <button className="btn primary sm" type="button" onClick={() => setShowWizard(true)} title="Подключить друга">
            <UserPlus size={14} />
            <span className="btn-label-desktop">Подключить друга</span>
          </button>

          <button
            className="btn sm mobile-only"
            type="button"
            onClick={() => setShowMobileMenu(true)}
            aria-label="Меню и настройки"
            title="Меню и настройки"
          >
            <SlidersHorizontal size={15} />
          </button>
        </div>
      </header>

      <nav className="tabs-nav" aria-label="Разделы MeshMind">
        <button
          className={`tab-btn ${tab === "graph" ? "active" : ""}`}
          type="button"
          onClick={() => handleTabSwitch("graph")}
        >
          <Share2 size={14} />
          <span className="tab-label-full">База знаний и Граф ({materials.length})</span>
          <span className="tab-label-short">Граф ({materials.length})</span>
        </button>
        <button
          className={`tab-btn ${tab === "rag" ? "active" : ""}`}
          type="button"
          onClick={() => handleTabSwitch("rag")}
        >
          <Search size={14} />
          <span className="tab-label-full">Поиск и AI RAG</span>
          <span className="tab-label-short">AI RAG</span>
          {unreadRag > 0 && <span className="unread-badge">{unreadRag}</span>}
        </button>
        <button
          className={`tab-btn ${tab === "mesh" ? "active" : ""}`}
          type="button"
          onClick={() => handleTabSwitch("mesh")}
        >
          <Network size={14} />
          <span className="tab-label-full">Сеть (LAN / WAN), Чат и Файлы ({peers.length + 1})</span>
          <span className="tab-label-short">Сеть ({peers.length + 1})</span>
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
          activeSessionId={activeSessionId}
          activeSessionName={activeSessionName}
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
          activeSessionName={activeSessionName}
          onSendChat={sendWsChat}
          onRefresh={loadAll}
          onOpenGuide={() => setShowGuide(true)}
          onOpenWizard={() => setShowWizard(true)}
        />
      )}

      {!profile && (
        <OnboardingModal
          defaultName={status?.node.name}
          onSave={saveProfileNickname}
        />
      )}

      {showWizard && (
        <ConnectWizardModal
          lanUrl={status?.lanUrl || ""}
          tunnel={tunnel}
          connectInfo={connectInfo}
          activeSessionId={activeSessionId}
          activeSessionName={activeSessionName}
          activeSessionHasPin={activeSessionHasPin}
          copiedKey={copiedKey}
          onCopy={handleCopyText}
          onConnected={loadAll}
          onNotify={notify}
          onClose={() => setShowWizard(false)}
        />
      )}

      {showSessions && (
        <SessionManagerModal
          sessions={sessions}
          clients={clients}
          activeSessionId={activeSessionId}
          myClientId={myClientId}
          userName={effectiveName}
          unreadBySession={unreadBySession}
          pendingPinSessionId={pendingPinSessionId}
          baseInviteUrl={connectInfo?.bestUrl || status?.lanUrl || ""}
          copiedKey={copiedKey}
          onCopy={handleCopyText}
          onSwitchSession={switchToSession}
          onRefreshSessions={refreshSessionsState}
          onNotify={notify}
          onClose={() => {
            setShowSessions(false);
            setPendingPinSessionId("");
          }}
        />
      )}

      {showBackup && (
        <BackupModal
          activeSessionId={activeSessionId}
          activeSessionName={activeSessionName}
          onClose={() => setShowBackup(false)}
          onImported={loadAll}
          onNotify={notify}
        />
      )}

      {showGuide && (
        <HelpCenterModal
          modelsCount={models.length}
          modelRuntime={modelRuntime}
          tunnel={tunnel}
          fingerprint={status?.node.fingerprint || ""}
          copiedKey={copiedKey}
          onCopy={handleCopyText}
          onClose={() => setShowGuide(false)}
        />
      )}

      {showMobileMenu && (
        <MobileSettingsSheet
          nickname={profile?.nickname || ""}
          fingerprint={status?.node.fingerprint || ""}
          modelStatus={modelStatus}
          modelsCount={models.length}
          theme={theme}
          themes={THEMES}
          soundEnabled={soundEnabled}
          activeSessionName={activeSessionName}
          onlineCount={onlineCount}
          onChangeNickname={saveProfileNickname}
          onChangeTheme={(id) => setTheme(id as ThemeId)}
          onToggleSound={toggleSoundNotifications}
          onOpenSessions={() => setShowSessions(true)}
          onOpenWizard={() => setShowWizard(true)}
          onOpenBackup={() => setShowBackup(true)}
          onOpenGuide={() => setShowGuide(true)}
          onClose={() => setShowMobileMenu(false)}
        />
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
