import React, { useState } from "react";
import { Check, Copy } from "lucide-react";
import { ConnectInfo, TunnelStatus, connectPeer, startTunnel } from "../api";

interface Props {
  lanUrl: string;
  tunnel: TunnelStatus;
  connectInfo: ConnectInfo | null;
  activeSessionId: string;
  activeSessionName: string;
  activeSessionHasPin: boolean;
  copiedKey: string;
  onCopy: (key: string, val: string) => void;
  onConnected: () => Promise<void>;
  onNotify: (title: string, body: string) => void;
  onClose: () => void;
}

export const ConnectWizardModal: React.FC<Props> = ({
  lanUrl,
  tunnel,
  connectInfo,
  activeSessionId,
  activeSessionName,
  activeSessionHasPin,
  copiedKey,
  onCopy,
  onConnected,
  onNotify,
  onClose
}) => {
  const [wizardTab, setWizardTab] = useState<"invite" | "join">("invite");
  const [joinCode, setJoinCode] = useState("");
  const [joinBusy, setJoinBusy] = useState(false);
  const [joinStatus, setJoinStatus] = useState("");

  const handleJoinByCode = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!joinCode.trim()) return;
    setJoinBusy(true);
    setJoinStatus("");
    try {
      const p = await connectPeer(joinCode.trim());
      setJoinCode("");
      setJoinStatus(`Подключено: ${p.name} (${p.baseUrl || `${p.ip}:${p.port}`})`);
      onNotify("Подключение успешно", `Узел «${p.name}» синхронизирован`);
      await onConnected();
    } catch (err) {
      setJoinStatus(err instanceof Error ? `Ошибка: ${err.message}` : "Не удалось подключиться");
    } finally {
      setJoinBusy(false);
    }
  };

  const sessionLinkSuffix =
    activeSessionId && activeSessionId !== "default"
      ? `${connectInfo?.inviteLink?.includes("?") ? "&" : "?"}session=${encodeURIComponent(activeSessionId)}`
      : "";
  const fullInviteLink = connectInfo?.inviteLink ? `${connectInfo.inviteLink}${sessionLinkSuffix}` : "";

  return (
    <div className="modal-backdrop" onClick={onClose}>
      <div className="modal-card wide" onClick={(e) => e.stopPropagation()}>
        <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center" }}>
          <h3 style={{ margin: 0 }}>Подключить друга за 10 секунд</h3>
          <button className="btn sm" type="button" onClick={onClose}>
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
                <span>{connectInfo?.lanUrl || lanUrl}</span>
                <button
                  className="btn btn-xs"
                  type="button"
                  onClick={() => onCopy("lan", connectInfo?.lanUrl || lanUrl)}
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
                    onClick={() => onCopy("code", connectInfo.inviteCode)}
                  >
                    {copiedKey === "code" ? <Check size={12} color="var(--green)" /> : <Copy size={12} />}
                  </button>
                </div>
              )}

              {fullInviteLink && (
                <div className="code-block">
                  <span>{fullInviteLink}</span>
                  <button
                    className="btn btn-xs"
                    type="button"
                    onClick={() => onCopy("invlink", fullInviteLink)}
                  >
                    {copiedKey === "invlink" ? <Check size={12} color="var(--green)" /> : <Copy size={12} />}
                  </button>
                </div>
              )}
              {activeSessionId && activeSessionId !== "default" && (
                <div style={{ fontSize: 12, color: "var(--muted)" }}>
                  Ссылка приведёт сразу в сессию <strong>«{activeSessionName}»</strong>
                  {activeSessionHasPin ? " (понадобится PIN-код)" : ""}.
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
  );
};
