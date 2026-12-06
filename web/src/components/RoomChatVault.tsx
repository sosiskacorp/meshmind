import React, { useState } from "react";
import { Download, HardDriveUpload, Layers, MessageSquare, Send, Trash2 } from "lucide-react";
import { ChatMessage, Peer, VaultFile, deleteFile, uploadFile } from "../api";
import { MarkdownView } from "./MarkdownView";

interface Props {
  selfNode: Peer;
  files: VaultFile[];
  chatLog: ChatMessage[];
  userName: string;
  activeSessionId: string;
  activeSessionName: string;
  canManageSession?: boolean;
  onlineCount: number;
  onSendChat: (text: string) => void;
  onOpenSessions: () => void;
  onClearChat?: () => Promise<void>;
  onClearFiles?: () => Promise<void>;
  onRefresh: () => void;
  onNotify: (title: string, body: string) => void;
}

function formatSize(bytes: number): string {
  if (bytes < 1024) return `${bytes} B`;
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`;
  return `${(bytes / (1024 * 1024)).toFixed(2)} MB`;
}

export const RoomChatVault: React.FC<Props> = ({
  selfNode,
  files,
  chatLog,
  userName,
  activeSessionId,
  activeSessionName,
  canManageSession = false,
  onlineCount,
  onSendChat,
  onOpenSessions,
  onClearChat,
  onClearFiles,
  onRefresh,
  onNotify
}) => {
  const [mobileView, setMobileView] = useState<"chat" | "files">("chat");
  const [chatText, setChatText] = useState("");
  const [uploading, setUploading] = useState(false);
  const [confirmDeleteId, setConfirmDeleteId] = useState<string | null>(null);
  const [deletingId, setDeletingId] = useState<string | null>(null);
  const [confirmClearChat, setConfirmClearChat] = useState(false);
  const [confirmClearFiles, setConfirmClearFiles] = useState(false);

  const handleDeleteFile = async (f: VaultFile) => {
    setDeletingId(f.id);
    try {
      await deleteFile(f.id);
      setConfirmDeleteId(null);
      onRefresh();
      onNotify("Хранилище файлов", `Файл «${f.name}» удалён`);
    } catch {
      onNotify("Ошибка удаления", `Нет прав или не удалось удалить «${f.name}»`);
    } finally {
      setDeletingId(null);
    }
  };

  const handleUpload = async (file: File | undefined) => {
    if (!file) return;
    setUploading(true);
    try {
      await uploadFile(file, userName || selfNode.name, activeSessionId);
      onRefresh();
    } finally {
      setUploading(false);
    }
  };

  return (
    <div className="stage-root">
      {/* Compact Header */}
      <div className="stage-header">
        <div style={{ display: "flex", alignItems: "center", gap: 8, minWidth: 0 }}>
          <MessageSquare size={16} color="var(--accent)" />
          <strong style={{ fontSize: 14.5, whiteSpace: "nowrap" }}>Чат комнаты</strong>
          <button
            type="button"
            className="tag desktop-only"
            style={{ border: 0, cursor: "pointer", display: "inline-flex", alignItems: "center", gap: 5 }}
            onClick={onOpenSessions}
            title="Сменить сессию"
          >
            <Layers size={11} />
            {activeSessionName} · {onlineCount} онлайн
          </button>
        </div>

        <div className="row-gap">
          {canManageSession && onClearChat && chatLog.length > 0 && (
            confirmClearChat ? (
              <>
                <button
                  type="button"
                  className="btn-danger btn-xs"
                  onClick={async () => {
                    await onClearChat();
                    setConfirmClearChat(false);
                  }}
                >
                  Очистить чат ({chatLog.length})
                </button>
                <button
                  type="button"
                  className="btn btn-xs"
                  onClick={() => setConfirmClearChat(false)}
                >
                  Отмена
                </button>
              </>
            ) : (
              <button
                type="button"
                className="btn sm"
                onClick={() => setConfirmClearChat(true)}
                title="Очистить историю чата этой сессии"
              >
                <Trash2 size={13} />
                <span className="btn-label-desktop">Очистить</span>
              </button>
            )
          )}

          <div className="seg-inline mobile-only-flex" role="group" aria-label="Вид чата">
            <button
              type="button"
              className={`seg-inline-btn ${mobileView === "chat" ? "active" : ""}`}
              onClick={() => setMobileView("chat")}
            >
              Сообщения
            </button>
            <button
              type="button"
              className={`seg-inline-btn ${mobileView === "files" ? "active" : ""}`}
              onClick={() => setMobileView("files")}
            >
              Файлы ({files.length})
            </button>
          </div>
        </div>
      </div>

      {/* Split View Stage */}
      <div className="split-stage chat-split-stage">
        {/* Main P2P Chat Pane */}
        <section className={`pane-col chat-main-pane ${mobileView === "files" ? "hide-mobile" : ""}`}>
          <div className="chat-stream">
            {chatLog.length === 0 && (
              <div className="msg assistant">
                В этой сессии пока нет сообщений. Напишите команде ниже.
              </div>
            )}
            {chatLog.map((m) => {
              const isNotice = m.id.startsWith("sys-") || m.id.startsWith("boot-");
              const isSelf = !isNotice && m.sender === (userName || selfNode.name);
              return (
                <div
                  className={`msg ${isNotice ? "system-notice" : isSelf ? "user" : "assistant"}`}
                  key={m.id}
                >
                  {!isNotice && <div className="msg-author">{m.sender}</div>}
                  <MarkdownView text={m.text} compact />
                </div>
              );
            })}
          </div>

          <form
            className="composer-bar"
            onSubmit={(e) => {
              e.preventDefault();
              if (!chatText.trim()) return;
              onSendChat(chatText.trim());
              setChatText("");
            }}
          >
            <input
              className="input"
              value={chatText}
              onChange={(e) => setChatText(e.target.value)}
              placeholder="Написать в комнату (LAN / WAN)..."
            />
            <button className="btn primary" type="submit">
              <Send size={14} />
              <span className="btn-label-desktop">Отправить</span>
            </button>
          </form>
        </section>

        {/* Right File Vault Pane */}
        <aside className={`pane-col chat-files-pane ${mobileView === "chat" ? "hide-mobile" : ""}`}>
          <div className="pane-subhead" style={{ justifyContent: "space-between" }}>
            <span style={{ display: "inline-flex", alignItems: "center", gap: 6 }}>
              <HardDriveUpload size={15} color="var(--green)" />
              <span>Общие файлы ({files.length})</span>
            </span>
            {canManageSession && onClearFiles && files.length > 0 && (
              confirmClearFiles ? (
                <span className="row-gap">
                  <button
                    type="button"
                    className="btn-danger btn-xs"
                    onClick={async () => {
                      await onClearFiles();
                      setConfirmClearFiles(false);
                    }}
                  >
                    Удалить все
                  </button>
                  <button
                    type="button"
                    className="btn btn-xs"
                    onClick={() => setConfirmClearFiles(false)}
                  >
                    Отмена
                  </button>
                </span>
              ) : (
                <button
                  type="button"
                  className="btn btn-xs"
                  onClick={() => setConfirmClearFiles(true)}
                  title="Очистить все файлы этой сессии"
                >
                  <Trash2 size={12} />
                </button>
              )
            )}
          </div>

          <div className="pane-scroll">
            <label className="dropzone">
              <strong>{uploading ? "Загрузка и SHA-256..." : "Загрузить файл в комнату"}</strong>
              <div className="mono">Контрольная сумма SHA-256 проверяется автоматически</div>
              <input type="file" hidden onChange={(e) => handleUpload(e.target.files?.[0])} />
            </label>

            {files.length === 0 && (
              <div style={{ color: "var(--muted)", fontSize: 13 }}>
                Файлы появятся здесь после загрузки.
              </div>
            )}

            {files.map((f) => (
              <div className="file-card" key={f.id}>
                <div style={{ minWidth: 0, flex: 1 }}>
                  <div style={{ fontWeight: 600, fontSize: 13, overflow: "hidden", textOverflow: "ellipsis" }}>
                    {f.name}
                  </div>
                  <div className="mono">
                    {formatSize(f.size)} · {f.uploadedBy} · {f.sha256.slice(0, 10)}
                  </div>
                </div>
                <div className="row-gap">
                  <a className="btn sm" href={`/api/files/${f.id}`} title="Скачать файл">
                    <Download size={13} />
                  </a>
                  {confirmDeleteId === f.id ? (
                    <>
                      <button
                        className="btn-danger btn-xs"
                        type="button"
                        disabled={deletingId === f.id}
                        onClick={() => handleDeleteFile(f)}
                        title="Подтвердить удаление"
                      >
                        Да
                      </button>
                      <button
                        className="btn btn-xs"
                        type="button"
                        onClick={() => setConfirmDeleteId(null)}
                        title="Отмена"
                      >
                        Нет
                      </button>
                    </>
                  ) : (
                    <button
                      className="btn-danger btn-xs"
                      type="button"
                      onClick={() => setConfirmDeleteId(f.id)}
                      title="Удалить файл из хранилища"
                      aria-label={`Удалить ${f.name}`}
                    >
                      <Trash2 size={13} />
                    </button>
                  )}
                </div>
              </div>
            ))}
          </div>
        </aside>
      </div>
    </div>
  );
};
