import React from "react";
import {
  Archive,
  Bell,
  BellOff,
  BookOpen,
  ChevronRight,
  Cpu,
  Layers,
  Shield,
  User,
  UserPlus
} from "lucide-react";
import { ModelStatus } from "../api";

export interface ThemeOption {
  id: string;
  label: string;
}

interface Props {
  nickname: string;
  fingerprint: string;
  modelStatus: ModelStatus;
  modelsCount: number;
  theme: string;
  themes: ThemeOption[];
  soundEnabled: boolean;
  activeSessionName: string;
  onlineCount: number;
  onChangeNickname: (nick: string) => void;
  onChangeTheme: (themeId: string) => void;
  onToggleSound: () => void;
  onOpenSessions: () => void;
  onOpenWizard: () => void;
  onOpenBackup: () => void;
  onOpenGuide: () => void;
  onClose: () => void;
}

export const MobileSettingsSheet: React.FC<Props> = ({
  nickname,
  fingerprint,
  modelStatus,
  modelsCount,
  theme,
  themes,
  soundEnabled,
  activeSessionName,
  onlineCount,
  onChangeNickname,
  onChangeTheme,
  onToggleSound,
  onOpenSessions,
  onOpenWizard,
  onOpenBackup,
  onOpenGuide,
  onClose
}) => {
  return (
    <div className="modal-backdrop" onClick={onClose}>
      <div className="modal-card" onClick={(e) => e.stopPropagation()}>
        <div className="sheet-handle" />
        <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center", gap: 8 }}>
          <h3 style={{ margin: 0, fontSize: 17, fontWeight: 700 }}>Меню и настройки</h3>
          <button className="btn primary sm" type="button" onClick={onClose}>
            Готово
          </button>
        </div>

        {/* Profile & Node Status */}
        <div className="ios-sheet-group">
          <div className="ios-sheet-row">
            <span style={{ display: "inline-flex", alignItems: "center", gap: 8, color: "var(--muted)" }}>
              <User size={15} color="var(--accent)" />
              Никнейм
            </span>
            <input
              className="input"
              style={{ maxWidth: 180, padding: "6px 10px" }}
              value={nickname}
              onChange={(e) => onChangeNickname(e.target.value)}
              placeholder="Ваш никнейм"
              aria-label="Ваш никнейм (мобильный)"
            />
          </div>
          <div className="ios-sheet-row">
            <span style={{ display: "inline-flex", alignItems: "center", gap: 8, color: "var(--muted)" }}>
              <Shield size={15} color="var(--green)" />
              Узел X25519
            </span>
            <span className="mono">{fingerprint || "..."}</span>
          </div>
          <div className="ios-sheet-row">
            <span style={{ display: "inline-flex", alignItems: "center", gap: 8, color: "var(--muted)" }}>
              <Cpu size={15} color={modelStatus.busy ? "var(--amber)" : "var(--green)"} />
              AI Движок
            </span>
            <span style={{ fontSize: 13, fontWeight: 600 }}>
              {modelStatus.busy
                ? `Занята: ${modelStatus.activeUser}`
                : modelsCount > 0
                  ? `Ollama (${modelsCount} мод.)`
                  : "Fallback"}
            </span>
          </div>
        </div>

        {/* Theme & Sound */}
        <div className="ios-sheet-group">
          <div className="ios-sheet-row" style={{ flexDirection: "column", alignItems: "stretch", gap: 8 }}>
            <span style={{ fontSize: 12.5, fontWeight: 600, color: "var(--muted)" }}>Тема оформления</span>
            <div className="profile-group" style={{ width: "100%", justifyContent: "space-between" }}>
              {themes.map((t) => (
                <button
                  key={t.id}
                  type="button"
                  style={{ flex: 1 }}
                  className={`profile-btn ${theme === t.id ? "active" : ""}`}
                  onClick={() => onChangeTheme(t.id)}
                >
                  {t.label}
                </button>
              ))}
            </div>
          </div>
          <button type="button" className="ios-sheet-row" onClick={onToggleSound}>
            <span style={{ display: "inline-flex", alignItems: "center", gap: 8 }}>
              {soundEnabled ? <Bell size={16} color="var(--green)" /> : <BellOff size={16} color="var(--muted)" />}
              Уведомления и звук
            </span>
            <span className={`pill ${soundEnabled ? "green" : ""}`} style={{ padding: "2px 9px", fontSize: 11.5 }}>
              {soundEnabled ? "Вкл" : "Выкл"}
            </span>
          </button>
        </div>

        {/* Quick Actions */}
        <div className="ios-sheet-group">
          <button
            type="button"
            className="ios-sheet-row"
            onClick={() => {
              onClose();
              onOpenSessions();
            }}
          >
            <span style={{ display: "inline-flex", alignItems: "center", gap: 8 }}>
              <Layers size={16} color="var(--accent)" />
              Рабочие сессии ({activeSessionName})
            </span>
            <span style={{ display: "inline-flex", alignItems: "center", gap: 6 }}>
              <span className="session-online-badge">{onlineCount}</span>
              <ChevronRight size={16} color="var(--muted)" />
            </span>
          </button>

          <button
            type="button"
            className="ios-sheet-row"
            onClick={() => {
              onClose();
              onOpenWizard();
            }}
          >
            <span style={{ display: "inline-flex", alignItems: "center", gap: 8 }}>
              <UserPlus size={16} color="var(--accent)" />
              Подключить друга (QR / Код)
            </span>
            <ChevronRight size={16} color="var(--muted)" />
          </button>

          <button
            type="button"
            className="ios-sheet-row"
            onClick={() => {
              onClose();
              onOpenBackup();
            }}
          >
            <span style={{ display: "inline-flex", alignItems: "center", gap: 8 }}>
              <Archive size={16} color="var(--accent)" />
              Бэкап БД и экспорт (.md / .json)
            </span>
            <ChevronRight size={16} color="var(--muted)" />
          </button>

          <button
            type="button"
            className="ios-sheet-row"
            onClick={() => {
              onClose();
              onOpenGuide();
            }}
          >
            <span style={{ display: "inline-flex", alignItems: "center", gap: 8 }}>
              <BookOpen size={16} color="var(--accent)" />
              Инструкции и гайды
            </span>
            <ChevronRight size={16} color="var(--muted)" />
          </button>
        </div>
      </div>
    </div>
  );
};
