import React, { useState } from "react";
import { Check, Copy } from "lucide-react";
import { ModelRuntime, TunnelStatus } from "../api";

type GuideSectionId = "start" | "graph" | "ai" | "wan" | "backup";

interface GuideStep {
  num: string;
  title: string;
  body: string;
  command?: { key: string; text: string };
}

const GUIDE_SECTIONS: { id: GuideSectionId; title: string; steps: GuideStep[] }[] = [
  {
    id: "start",
    title: "1. Быстрый старт",
    steps: [
      {
        num: "01",
        title: "Задайте никнейм",
        body: "Никнейм автоматически привязывается к вашим заметкам, сообщениям в P2P-чате и запросам к ИИ. Изменить можно в любой момент в шапке."
      },
      {
        num: "02",
        title: "Откройте «Подключить друга»",
        body: "В одном Wi-Fi достаточно показать QR-код. В разных сетях нажмите «Включить интернет-доступ (1 клик)» и перешлите другу короткий код MESH-..."
      },
      {
        num: "03",
        title: "Начните работу с графом и AI",
        body: "Все материалы, ручные связи, переписки и история ИИ синхронизируются по зашифрованным P2P-каналам автоматически."
      }
    ]
  },
  {
    id: "graph",
    title: "2. Граф и CRUD",
    steps: [
      {
        num: "01",
        title: "Создание и редактирование узлов",
        body: "Нажмите «Новый материал» или сделайте двойной клик по пустому месту на графе. Выберите категорию, тему и теги — все фильтры синхронизированы с канвасом."
      },
      {
        num: "02",
        title: "Удаление с P2P-надгробиями (Tombstones)",
        body: "Кнопка корзины в инспекторе удаляет узел локально и рассылает отметку удаления по всей P2P-сети, чтобы удалённый материал не возвращался при следующей синхронизации."
      },
      {
        num: "03",
        title: "Полный CRUD связей на графе",
        body: "Нажмите «Режим связи» и кликните по двум узлам (или добавьте связь прямо в инспекторе). Подпись ручных связей можно переименовать, а лишние авто-связи — скрыть."
      }
    ]
  },
  {
    id: "ai",
    title: "3. ИИ и VRAM",
    steps: [
      {
        num: "01",
        title: "Сквозное переключение моделей",
        body: "Выбор модели, GPU-пира или профиля ресурсов синхронизируется с командой по WebSocket: переписка и контекст RAG не сбрасываются."
      },
      {
        num: "02",
        title: "Профили ресурсов под 8 ГБ VRAM",
        body: "«Эконом 2K» (2048 ctx, keep_alive 2m), «Баланс 4K» (4096 ctx, 5m) и «Макс 8K» (8192 ctx, 15m). Перед сменой модели старая автоматически выгружается из VRAM."
      },
      {
        num: "03",
        title: "Быстрая лёгкая модель (если мало VRAM)",
        body: "",
        command: { key: "pull", text: "ollama pull qwen2.5:3b" }
      }
    ]
  },
  {
    id: "wan",
    title: "4. Без общего Wi-Fi",
    steps: [
      {
        num: "01",
        title: "Автоустановка Cloudflare Quick Tunnel",
        body: "MeshMind сам скачает официальный бинарник cloudflared в ./data/bin при первом нажатии «Включить интернет-доступ» и выдаст HTTPS-адрес + код MESH-..."
      },
      {
        num: "02",
        title: "Виртуальная локалка Tailscale / ZeroTier",
        body: "Если на ПК установлен Tailscale или ZeroTier, MeshMind автоматически определяет VPN-интерфейс и подставляет его адрес в мастер подключения."
      }
    ]
  },
  {
    id: "backup",
    title: "5. Бэкапы и E2EE",
    steps: [
      {
        num: "01",
        title: "Сквозное шифрование (E2EE)",
        body: "Сообщения, пересылка файлов и проксирование AI-запросов между пирами защищены ключами X25519 + AES-GCM-256."
      },
      {
        num: "02",
        title: "Экспорт и импорт базы знаний",
        body: "В разделе «Бэкап» можно скачать полный дамп базы знаний (.json), переписку (.md) и историю ИИ (.md) или восстановить состояние на новом ПК."
      }
    ]
  }
];

interface Props {
  modelsCount: number;
  modelRuntime: ModelRuntime;
  tunnel: TunnelStatus;
  fingerprint: string;
  copiedKey: string;
  onCopy: (key: string, val: string) => void;
  onClose: () => void;
}

export const HelpCenterModal: React.FC<Props> = ({
  modelsCount,
  modelRuntime,
  tunnel,
  fingerprint,
  copiedKey,
  onCopy,
  onClose
}) => {
  const [section, setSection] = useState<GuideSectionId>("start");
  const current = GUIDE_SECTIONS.find((s) => s.id === section) || GUIDE_SECTIONS[0];

  return (
    <div className="modal-backdrop" onClick={onClose}>
      <div className="modal-card wide" onClick={(e) => e.stopPropagation()}>
        <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center", flexWrap: "wrap", gap: 8 }}>
          <h3 style={{ margin: 0 }}>Интерактивный справочник и пошаговые инструкции</h3>
          <button className="btn primary sm" type="button" onClick={onClose}>
            Готово
          </button>
        </div>

        <div className="readiness-row">
          <span className={`pill ${modelsCount > 0 ? "green" : "amber"}`}>
            Ollama: {modelsCount > 0 ? `${modelsCount} мод. (${modelRuntime.profile})` : "Fallback"}
          </span>
          <span className={`pill ${tunnel.cloudflaredInstalled ? "green" : ""}`}>
            cloudflared: {tunnel.cloudflaredInstalled ? "готов к работе" : "автоустановка 1-клик"}
          </span>
          <span className="pill green">E2EE: X25519 + AES-GCM ({fingerprint || "..."})</span>
        </div>

        <div className="help-layout">
          <div className="help-sidebar">
            {GUIDE_SECTIONS.map((s) => (
              <button
                key={s.id}
                type="button"
                className={`help-nav-btn ${section === s.id ? "active" : ""}`}
                onClick={() => setSection(s.id)}
              >
                {s.title}
              </button>
            ))}
          </div>

          <div className="help-content">
            {current.steps.map((st) => (
              <div className="step-card" key={st.num}>
                <div className="step-num">{st.num}</div>
                <div style={st.command ? { width: "100%" } : undefined}>
                  <strong>{st.title}</strong>
                  {st.body && <div className="mono">{st.body}</div>}
                  {st.command && (
                    <div className="code-block" style={{ marginTop: 6 }}>
                      <span>{st.command.text}</span>
                      <button
                        className="btn btn-xs"
                        type="button"
                        onClick={() => onCopy(st.command!.key, st.command!.text)}
                      >
                        {copiedKey === st.command.key ? (
                          <Check size={12} color="var(--green)" />
                        ) : (
                          <Copy size={12} />
                        )}
                      </button>
                    </div>
                  )}
                </div>
              </div>
            ))}
          </div>
        </div>
      </div>
    </div>
  );
};
