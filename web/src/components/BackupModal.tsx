import React, { useState } from "react";
import { Download } from "lucide-react";
import { buildSessionUrl, importBackupDB } from "../api";

interface Props {
  activeSessionId: string;
  activeSessionName: string;
  onClose: () => void;
  onImported: () => Promise<void>;
  onNotify: (title: string, body: string) => void;
}

export const BackupModal: React.FC<Props> = ({
  activeSessionId,
  activeSessionName,
  onClose,
  onImported,
  onNotify
}) => {
  const [backupMsg, setBackupMsg] = useState("");

  const handleImportBackup = async (file: File | undefined) => {
    if (!file) return;
    setBackupMsg("Восстановление...");
    try {
      const txt = await file.text();
      const res = await importBackupDB(txt);
      await onImported();
      setBackupMsg(`Восстановлено документов: ${res.documents}`);
      onNotify("Бэкап восстановлен", `Импортировано документов: ${res.documents}`);
    } catch (err) {
      setBackupMsg(err instanceof Error ? err.message : "Ошибка импорта");
    }
  };

  return (
    <div className="modal-backdrop" onClick={onClose}>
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
          <a className="btn" href={buildSessionUrl("/api/export/chat", activeSessionId)}>
            <Download size={14} />
            Скачать переписку чата · {activeSessionName} (.md)
          </a>
          <a className="btn" href={buildSessionUrl("/api/export/ai-history", activeSessionId)}>
            <Download size={14} />
            Скачать историю ИИ · {activeSessionName} (.md)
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
        {backupMsg && (
          <div className="mono" style={{ color: "var(--green)" }}>
            {backupMsg}
          </div>
        )}

        <div className="row-gap" style={{ justifyContent: "flex-end" }}>
          <button className="btn" type="button" onClick={onClose}>
            Закрыть
          </button>
        </div>
      </div>
    </div>
  );
};
