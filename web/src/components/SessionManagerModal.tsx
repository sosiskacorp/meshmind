import React, { useEffect, useState } from "react";
import {
  Check,
  Download,
  Edit3,
  KeyRound,
  Layers,
  Link2,
  Lock,
  LockOpen,
  Plus,
  ShieldCheck,
  Trash2,
  UserX,
  Users
} from "lucide-react";
import {
  ClientSession,
  WorkspaceSession,
  createSession,
  deleteSession,
  revokeClientSession,
  updateSession
} from "../api";

interface Props {
  sessions: WorkspaceSession[];
  clients: ClientSession[];
  activeSessionId: string;
  activeSessionName: string;
  myClientId: string;
  userId: string;
  userName: string;
  isHost: boolean;
  canManageActiveSession: boolean;
  chatCount: number;
  aiCount: number;
  fileCount: number;
  materialCount: number;
  unreadBySession: Record<string, number>;
  pendingPinSessionId?: string;
  baseInviteUrl: string;
  copiedKey: string;
  onCopy: (key: string, val: string) => void;
  onSwitchSession: (sessionId: string, pin?: string) => Promise<void>;
  onRefreshSessions: () => Promise<void>;
  onClearChat: () => Promise<void>;
  onClearAI: () => Promise<void>;
  onClearFiles: () => Promise<void>;
  onClearKB: () => Promise<void>;
  onDeleteAllSessions: () => Promise<void>;
  onNotify: (title: string, body: string) => void;
  onClose: () => void;
}

export const SessionManagerModal: React.FC<Props> = ({
  sessions,
  clients,
  activeSessionId,
  activeSessionName,
  myClientId,
  userId,
  userName,
  isHost,
  canManageActiveSession,
  chatCount,
  aiCount,
  fileCount,
  materialCount,
  unreadBySession,
  pendingPinSessionId,
  baseInviteUrl,
  copiedKey,
  onCopy,
  onSwitchSession,
  onRefreshSessions,
  onClearChat,
  onClearAI,
  onClearFiles,
  onClearKB,
  onDeleteAllSessions,
  onNotify,
  onClose
}) => {
  const [modalTab, setModalTab] = useState<"rooms" | "clients" | "cleanup">("rooms");
  const [confirmCleanupKey, setConfirmCleanupKey] = useState<string>("");
  const [showCreate, setShowCreate] = useState(false);
  const [newName, setNewName] = useState("");
  const [newDesc, setNewDesc] = useState("");
  const [newPin, setNewPin] = useState("");
  const [busy, setBusy] = useState(false);
  const [errMsg, setErrMsg] = useState("");

  const [pinTargetId, setPinTargetId] = useState(pendingPinSessionId || "");
  const [pinInput, setPinInput] = useState("");
  const [pinErr, setPinErr] = useState("");

  const [editId, setEditId] = useState("");
  const [editName, setEditName] = useState("");
  const [editDesc, setEditDesc] = useState("");
  const [editPin, setEditPin] = useState("");
  const [editClearPin, setEditClearPin] = useState(false);

  useEffect(() => {
    if (pendingPinSessionId) {
      setModalTab("rooms");
      setPinTargetId(pendingPinSessionId);
      setPinInput("");
      setPinErr("Для входа по ссылке введите PIN-код этой сессии");
    }
  }, [pendingPinSessionId]);

  const handleCreate = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!newName.trim() || busy) return;
    setBusy(true);
    setErrMsg("");
    try {
      const res = await createSession({
        name: newName.trim(),
        description: newDesc.trim(),
        pin: newPin.trim(),
        createdBy: userName,
        ownerId: userId
      });
      const createdId = res.session.id;
      const enteredPin = newPin.trim();
      setNewName("");
      setNewDesc("");
      setNewPin("");
      setShowCreate(false);
      await onSwitchSession(createdId, enteredPin || undefined);
      onNotify("Сессия создана", `Активна комната «${res.session.name}»`);
    } catch (err) {
      setErrMsg(err instanceof Error ? err.message : "Не удалось создать сессию");
    } finally {
      setBusy(false);
    }
  };

  const handleEnterSession = async (sess: WorkspaceSession) => {
    if (sess.hasPin && !sess.unlocked) {
      setPinTargetId(sess.id);
      setPinInput("");
      setPinErr("");
      return;
    }
    try {
      await onSwitchSession(sess.id);
      onClose();
    } catch (err) {
      const msg = err instanceof Error ? err.message : "Ошибка входа";
      setPinTargetId(sess.id);
      setPinErr(msg);
    }
  };

  const handlePinSubmit = async (e: React.FormEvent, sessId: string) => {
    e.preventDefault();
    setPinErr("");
    setBusy(true);
    try {
      await onSwitchSession(sessId, pinInput.trim());
      setPinTargetId("");
      setPinInput("");
      onClose();
    } catch (err) {
      setPinErr(err instanceof Error ? err.message : "Неверный PIN-код");
    } finally {
      setBusy(false);
    }
  };

  const startEdit = (s: WorkspaceSession) => {
    setEditId(s.id);
    setEditName(s.name);
    setEditDesc(s.description || "");
    setEditPin("");
    setEditClearPin(false);
  };

  const handleSaveEdit = async (e: React.FormEvent, id: string) => {
    e.preventDefault();
    setBusy(true);
    setErrMsg("");
    try {
      await updateSession(id, {
        name: editName.trim(),
        description: editDesc.trim(),
        pin: editPin.trim() ? editPin.trim() : undefined,
        clearPin: editClearPin
      });
      setEditId("");
      await onRefreshSessions();
      onNotify("Сессия обновлена", editName.trim());
    } catch (err) {
      setErrMsg(err instanceof Error ? err.message : "Ошибка сохранения");
    } finally {
      setBusy(false);
    }
  };

  const handleDelete = async (s: WorkspaceSession) => {
    setBusy(true);
    setErrMsg("");
    try {
      await deleteSession(s.id);
      if (activeSessionId === s.id) {
        await onSwitchSession("default");
      } else {
        await onRefreshSessions();
      }
      onNotify("Сессия удалена", s.name);
    } catch (err) {
      setErrMsg(err instanceof Error ? err.message : "Не удалось удалить сессию");
    } finally {
      setBusy(false);
    }
  };

  const handleRevokeClient = async (client: ClientSession) => {
    try {
      await revokeClientSession(client.clientId);
      await onRefreshSessions();
      onNotify("Клиент отключён", `${client.nickname} (${client.device})`);
    } catch {
      // ignore
    }
  };

  const sessionNameById = new Map(sessions.map((s) => [s.id, s.name]));
  const onlineClientsCount = clients.filter((c) => c.online).length;

  const buildShareLink = (sessionId: string) => {
    const cleanBase = (baseInviteUrl || window.location.origin).replace(/\/+$/, "");
    return sessionId === "default" ? cleanBase : `${cleanBase}/?session=${encodeURIComponent(sessionId)}`;
  };

  return (
    <div className="modal-backdrop" onClick={onClose}>
      <div className="modal-card wide" onClick={(e) => e.stopPropagation()}>
        <div className="sheet-handle" />
        <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center", gap: 8, flexWrap: "wrap" }}>
          <h3 style={{ margin: 0, display: "flex", alignItems: "center", gap: 8 }}>
            <Layers size={18} color="var(--accent)" />
            Сессии и присутствие
          </h3>
          <button className="btn sm" type="button" onClick={onClose}>
            Закрыть
          </button>
        </div>

        <div className="wizard-tabs" style={{ gridTemplateColumns: "repeat(3, minmax(0, 1fr))" }}>
          <button
            type="button"
            className={`wizard-tab ${modalTab === "rooms" ? "active" : ""}`}
            onClick={() => setModalTab("rooms")}
          >
            Сессии ({sessions.length})
          </button>
          <button
            type="button"
            className={`wizard-tab ${modalTab === "clients" ? "active" : ""}`}
            onClick={() => setModalTab("clients")}
          >
            Онлайн ({onlineClientsCount})
          </button>
          <button
            type="button"
            className={`wizard-tab ${modalTab === "cleanup" ? "active" : ""}`}
            onClick={() => setModalTab("cleanup")}
          >
            Очистка
          </button>
        </div>

        {errMsg && (
          <div style={{ color: "var(--red)", fontSize: 12.5, fontWeight: 600 }}>{errMsg}</div>
        )}

        {modalTab === "rooms" ? (
          <div style={{ display: "flex", flexDirection: "column", gap: 10 }}>
            <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center", gap: 8, flexWrap: "wrap" }}>
              <span style={{ fontSize: 12.5, color: "var(--muted)" }}>
                Каждая сессия изолирует переписку чата, историю AI и может защищаться PIN-кодом.
              </span>
              <button
                className="btn primary sm"
                type="button"
                onClick={() => setShowCreate((v) => !v)}
              >
                <Plus size={14} />
                {showCreate ? "Скрыть форму" : "Новая сессия"}
              </button>
            </div>

            {showCreate && (
              <form className="session-card" onSubmit={handleCreate}>
                <strong style={{ fontSize: 13.5 }}>Создать рабочую сессию</strong>
                <div className="session-form-grid">
                  <input
                    className="input"
                    value={newName}
                    onChange={(e) => setNewName(e.target.value)}
                    placeholder="Название (например: Лаба №4 или Хакатон)"
                    required
                  />
                  <input
                    className="input"
                    type="password"
                    value={newPin}
                    onChange={(e) => setNewPin(e.target.value)}
                    placeholder="PIN-код (необязательно)"
                  />
                </div>
                <input
                  className="input"
                  value={newDesc}
                  onChange={(e) => setNewDesc(e.target.value)}
                  placeholder="Краткое описание цели комнаты..."
                />
                <div className="row-gap" style={{ justifyContent: "flex-end" }}>
                  <button className="btn primary sm" type="submit" disabled={busy || !newName.trim()}>
                    Создать и войти
                  </button>
                </div>
              </form>
            )}

            <div className="list-stack">
              {sessions.map((s) => {
                const isActive = s.id === activeSessionId;
                const unread = unreadBySession[s.id] || 0;
                const inviteUrl = buildShareLink(s.id);
                const copyId = `sess-link-${s.id}`;
                return (
                  <div className={`session-card ${isActive ? "active" : ""}`} key={s.id}>
                    <div className="session-card-head">
                      <div style={{ minWidth: 0, flex: "1 1 220px" }}>
                        <div style={{ display: "flex", alignItems: "center", gap: 6, flexWrap: "wrap" }}>
                          <strong style={{ fontSize: 14 }}>{s.name}</strong>
                          {isActive && <span className="pill green" style={{ padding: "1px 8px", fontSize: 11 }}>Активна</span>}
                          {s.hasPin ? (
                            <span className={`pill ${s.unlocked ? "blue" : "amber"}`} style={{ padding: "1px 8px", fontSize: 11 }}>
                              {s.unlocked ? <LockOpen size={11} /> : <Lock size={11} />}
                              {s.unlocked ? "PIN разблокирован" : "Защищена PIN"}
                            </span>
                          ) : (
                            <span className="tag">Открытая</span>
                          )}
                          {unread > 0 && <span className="unread-badge">{unread}</span>}
                        </div>
                        {s.description && (
                          <div style={{ fontSize: 12.5, color: "var(--muted)", marginTop: 3 }}>
                            {s.description}
                          </div>
                        )}
                        <div className="mono" style={{ marginTop: 4 }}>
                          {s.chatCount} сообщ. · {s.aiCount} ИИ · {s.onlineCount} онлайн · создал {s.createdBy}
                        </div>
                      </div>

                      <div className="row-gap wrap">
                        {!isActive && (
                          <button
                            className="btn primary sm"
                            type="button"
                            onClick={() => handleEnterSession(s)}
                          >
                            Войти
                          </button>
                        )}
                        <button
                          className="btn sm"
                          type="button"
                          onClick={() => onCopy(copyId, inviteUrl)}
                          title="Скопировать ссылку-приглашение в эту сессию"
                        >
                          {copiedKey === copyId ? <Check size={13} color="var(--green)" /> : <Link2 size={13} />}
                          {copiedKey === copyId ? "Скопировано" : "Ссылка"}
                        </button>
                        {(isHost || s.canManage) && (!s.hasPin || s.unlocked) && (
                          <button
                            className="btn sm"
                            type="button"
                            onClick={() => (editId === s.id ? setEditId("") : startEdit(s))}
                            title="Переименовать или изменить PIN"
                          >
                            <Edit3 size={13} />
                          </button>
                        )}
                        {s.id !== "default" && (isHost || s.canManage) && (!s.hasPin || s.unlocked) && (
                          <button
                            className="btn sm danger"
                            type="button"
                            disabled={busy}
                            onClick={() => handleDelete(s)}
                            title="Удалить сессию и её историю"
                          >
                            <Trash2 size={13} />
                          </button>
                        )}
                      </div>
                    </div>

                    {pinTargetId === s.id && (
                      <form className="session-pin-row" onSubmit={(e) => handlePinSubmit(e, s.id)}>
                        <KeyRound size={14} color="var(--amber)" />
                        <input
                          className="input"
                          type="password"
                          autoFocus
                          value={pinInput}
                          onChange={(e) => setPinInput(e.target.value)}
                          placeholder="Введите PIN-код для входа..."
                        />
                        <button className="btn primary sm" type="submit" disabled={busy}>
                          Разблокировать
                        </button>
                        {pinErr && <span style={{ color: "var(--red)", fontSize: 12 }}>{pinErr}</span>}
                      </form>
                    )}

                    {editId === s.id && (
                      <form className="session-pin-row" style={{ flexDirection: "column", alignItems: "stretch" }} onSubmit={(e) => handleSaveEdit(e, s.id)}>
                        <div className="session-form-grid">
                          <input
                            className="input"
                            value={editName}
                            onChange={(e) => setEditName(e.target.value)}
                            placeholder="Название сессии"
                            required
                          />
                          <input
                            className="input"
                            type="password"
                            value={editPin}
                            disabled={editClearPin}
                            onChange={(e) => setEditPin(e.target.value)}
                            placeholder="Новый PIN (оставьте пустым, чтобы не менять)"
                          />
                        </div>
                        <input
                          className="input"
                          value={editDesc}
                          onChange={(e) => setEditDesc(e.target.value)}
                          placeholder="Описание"
                        />
                        <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center", gap: 8, flexWrap: "wrap" }}>
                          {s.hasPin ? (
                            <label style={{ display: "inline-flex", alignItems: "center", gap: 6, fontSize: 12.5 }}>
                              <input
                                type="checkbox"
                                checked={editClearPin}
                                onChange={(e) => setEditClearPin(e.target.checked)}
                              />
                              Снять PIN-защиту
                            </label>
                          ) : <span />}
                          <div className="row-gap">
                            <button className="btn sm" type="button" onClick={() => setEditId("")}>
                              Отмена
                            </button>
                            <button className="btn primary sm" type="submit" disabled={busy}>
                              Сохранить
                            </button>
                          </div>
                        </div>
                      </form>
                    )}
                  </div>
                );
              })}
            </div>
          </div>
        ) : (
          <div className="list-stack">
            <div style={{ fontSize: 12.5, color: "var(--muted)" }}>
              Активные браузерные и мобильные клиенты, подключённые к этому узлу. Можно принудительно завершить чужую сессию.
            </div>
            {clients.length === 0 ? (
              <div style={{ color: "var(--muted)", fontSize: 13 }}>Пока нет подключённых клиентов.</div>
            ) : (
              clients.map((c) => {
                const isMe = c.clientId === myClientId;
                return (
                  <div className="client-card" key={c.clientId}>
                    <div style={{ minWidth: 0 }}>
                      <div style={{ display: "flex", alignItems: "center", gap: 7, flexWrap: "wrap" }}>
                        <span className={`online-dot ${c.online ? "on" : "off"}`} />
                        <strong style={{ fontSize: 13.5 }}>{c.nickname}</strong>
                        <span className="tag">{c.device}</span>
                        {isMe && <span className="pill green" style={{ padding: "1px 8px", fontSize: 11 }}>Вы</span>}
                      </div>
                      <div className="mono" style={{ marginTop: 3 }}>
                        Комната: {sessionNameById.get(c.sessionId) || c.sessionId} · ID: {c.clientId} ·{" "}
                        {c.online ? "Онлайн сейчас" : `Был(а) в ${new Date(c.lastSeen).toLocaleTimeString()}`}
                      </div>
                    </div>
                    {!isMe && (
                      <button
                        className="btn sm danger"
                        type="button"
                        onClick={() => handleRevokeClient(c)}
                        title="Завершить клиентскую сессию"
                      >
                        <UserX size={13} />
                        Отключить
                      </button>
                    )}
                  </div>
                );
              })
            )}
            <div className="mono" style={{ display: "flex", alignItems: "center", gap: 6 }}>
              <Users size={13} />
              Всего онлайн: {onlineClientsCount} · Всего активных/недавних клиентов: {clients.length}
            </div>
          </div>
        )}

        {modalTab === "cleanup" && (
          <div style={{ display: "flex", flexDirection: "column", gap: 10 }}>
            <div
              className="wan-box"
              style={{ display: "flex", justifyContent: "space-between", alignItems: "center", gap: 8, flexWrap: "wrap" }}
            >
              <div style={{ display: "flex", flexDirection: "column", gap: 3 }}>
                <span style={{ display: "inline-flex", alignItems: "center", gap: 6, fontSize: 13, fontWeight: 700 }}>
                  <ShieldCheck size={15} color={canManageActiveSession ? "var(--green)" : "var(--amber)"} />
                  {isHost
                    ? "Хост узла — полный контроль очистки"
                    : canManageActiveSession
                      ? `Создатель сессии «${activeSessionName}»`
                      : "Участник — массовая очистка ограничена"}
                </span>
                <span style={{ fontSize: 12, color: "var(--muted)" }}>
                  {canManageActiveSession
                    ? `Операции применяются только к активной сессии «${activeSessionName}». Все участники получат системное уведомление.`
                    : "Чтобы избежать хаоса в общей комнате, массовую очистку может выполнять только хост узла или создатель этой сессии."}
                </span>
              </div>
              <a className="btn sm" href="/api/export/db">
                <Download size={13} />
                Скачать бэкап
              </a>
            </div>

            <div className="cleanup-grid">
              {[
                { key: "chat", title: "История чата", count: chatCount, unit: "сообщ.", run: onClearChat },
                { key: "ai", title: "История AI RAG", count: aiCount, unit: "ответов", run: onClearAI },
                { key: "files", title: "Хранилище файлов", count: fileCount, unit: "файлов", run: onClearFiles },
                { key: "kb", title: "База знаний и граф", count: materialCount, unit: "матер.", run: onClearKB }
              ].map((item) => {
                const isConfirming = confirmCleanupKey === item.key;
                const disabled = busy || !canManageActiveSession || item.count === 0;
                return (
                  <div className="cleanup-card" key={item.key}>
                    <div>
                      <div style={{ fontWeight: 700, fontSize: 13.5 }}>{item.title}</div>
                      <div className="mono">
                        В сессии: {item.count} {item.unit}
                      </div>
                    </div>
                    {isConfirming ? (
                      <div className="row-gap">
                        <button
                          type="button"
                          className="btn-danger btn-xs"
                          disabled={busy}
                          onClick={async () => {
                            setBusy(true);
                            try {
                              await item.run();
                              setConfirmCleanupKey("");
                            } finally {
                              setBusy(false);
                            }
                          }}
                        >
                          Подтвердить
                        </button>
                        <button
                          type="button"
                          className="btn btn-xs"
                          onClick={() => setConfirmCleanupKey("")}
                        >
                          Отмена
                        </button>
                      </div>
                    ) : (
                      <button
                        type="button"
                        className="btn sm danger"
                        disabled={disabled}
                        onClick={() => setConfirmCleanupKey(item.key)}
                      >
                        <Trash2 size={13} />
                        Очистить
                      </button>
                    )}
                  </div>
                );
              })}
            </div>

            {isHost && (
              <div className="cleanup-card danger">
                <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center", gap: 8, flexWrap: "wrap" }}>
                  <div>
                    <div style={{ fontWeight: 700, fontSize: 13.5, color: "var(--red)" }}>
                      Удалить все дополнительные сессии
                    </div>
                    <div className="mono">
                      Дополнительных комнат: {sessions.filter((s) => s.id !== "default").length} · Базовая «Общая сессия» сохранится
                    </div>
                  </div>
                  {confirmCleanupKey === "all_sessions" ? (
                    <div className="row-gap">
                      <button
                        type="button"
                        className="btn-danger btn-xs"
                        disabled={busy}
                        onClick={async () => {
                          setBusy(true);
                          try {
                            await onDeleteAllSessions();
                            setConfirmCleanupKey("");
                          } finally {
                            setBusy(false);
                          }
                        }}
                      >
                        Удалить все сессии
                      </button>
                      <button
                        type="button"
                        className="btn btn-xs"
                        onClick={() => setConfirmCleanupKey("")}
                      >
                        Отмена
                      </button>
                    </div>
                  ) : (
                    <button
                      type="button"
                      className="btn sm danger"
                      disabled={busy || sessions.filter((s) => s.id !== "default").length === 0}
                      onClick={() => setConfirmCleanupKey("all_sessions")}
                    >
                      <Trash2 size={13} />
                      Удалить все доп. сессии
                    </button>
                  )}
                </div>
              </div>
            )}
          </div>
        )}
      </div>
    </div>
  );
};
