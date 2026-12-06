import React, { useRef, useState } from "react";
import { AlertCircle, CheckCircle2, FileArchive, FileCode2, FolderUp, Sparkles } from "lucide-react";
import { Category, ImportProjectResult, importProject } from "../api";
import { PickedItem, PickStats, explainImportError, filterPickedFiles, formatBytes } from "../projectFilter";

interface Props {
  activeSessionId: string;
  categories: Category[];
  userId: string;
  userName: string;
  onImported: (res: ImportProjectResult, focusGraph: boolean) => void;
  onNotify: (title: string, body: string) => void;
  onClose: () => void;
}

const BATCH_SIZE = 40;

export const ProjectImportModal: React.FC<Props> = ({
  activeSessionId,
  categories,
  userId,
  userName,
  onImported,
  onNotify,
  onClose
}) => {
  const folderInputRef = useRef<HTMLInputElement | null>(null);
  const filesInputRef = useRef<HTMLInputElement | null>(null);
  const zipInputRef = useRef<HTMLInputElement | null>(null);

  const [picked, setPicked] = useState<PickedItem[]>([]);
  const [pickStats, setPickStats] = useState<PickStats | null>(null);
  const [projectName, setProjectName] = useState("");
  const [categoryId, setCategoryId] = useState(categories[0]?.id || "");
  const [tagsRaw, setTagsRaw] = useState("");
  const [busy, setBusy] = useState(false);
  const [progress, setProgress] = useState<{ sent: number; total: number } | null>(null);
  const [errMsg, setErrMsg] = useState("");
  const [result, setResult] = useState<ImportProjectResult | null>(null);

  const acceptPickedFiles = (list: FileList | null, mode: "folder" | "files" | "zip") => {
    if (!list || list.length === 0) return;
    const filtered = filterPickedFiles(list, mode);
    setPicked(filtered.accepted);
    setPickStats(filtered.stats);
    setErrMsg("");
    setResult(null);
    setProgress(null);

    if (!projectName.trim()) {
      setProjectName(
        filtered.inferredProjectName ||
          "Проект " + new Date().toLocaleTimeString("ru-RU", { hour: "2-digit", minute: "2-digit" })
      );
    }

    if (filtered.accepted.length === 0) {
      setErrMsg(
        `Из ${filtered.stats.total} выбранных файлов ни один не подходит для импорта (служебные папки .git/node_modules, бинарные файлы или превышен лимит 2 МБ на файл).`
      );
    }
  };

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (picked.length === 0 || busy) return;
    setBusy(true);
    setErrMsg("");
    setResult(null);

    try {
      const tags = tagsRaw
        .split(",")
        .map((t) => t.trim())
        .filter(Boolean);

      let totalImported = 0;
      let totalSkipped =
        (pickStats?.skippedIgnoredDir || 0) +
        (pickStats?.skippedUnsupported || 0) +
        (pickStats?.skippedTooLarge || 0) +
        (pickStats?.skippedLimit || 0);
      let finalRes: ImportProjectResult | null = null;
      const allImportedPaths: string[] = [];

      for (let start = 0; start < picked.length; start += BATCH_SIZE) {
        const chunk = picked.slice(start, start + BATCH_SIZE);
        const isLast = start + chunk.length >= picked.length;
        setProgress({ sent: start, total: picked.length });

        const res = await importProject({
          sessionId: activeSessionId,
          files: chunk.map((it) => it.file),
          paths: chunk.map((it) => it.path),
          projectName: projectName.trim(),
          categoryId,
          tags,
          authorId: userId,
          authorName: userName,
          finalize: isLast
        });

        totalImported += res.importedFiles;
        totalSkipped += res.skippedFiles;
        if (res.files) allImportedPaths.push(...res.files);
        finalRes = res;
      }

      if (finalRes) {
        const merged: ImportProjectResult = {
          ...finalRes,
          importedFiles: totalImported,
          skippedFiles: totalSkipped,
          files: allImportedPaths
        };
        setProgress({ sent: picked.length, total: picked.length });
        setResult(merged);
        onImported(merged, false);
        onNotify(
          "Проект загружен",
          `Файлов: ${merged.importedFiles} · Автосвязей в графе: ${merged.autoEdges}`
        );
      }
    } catch (err) {
      setErrMsg(explainImportError(err));
    } finally {
      setBusy(false);
    }
  };

  const skippedDetails = pickStats
    ? [
        pickStats.skippedIgnoredDir > 0 ? `служебные папки (.git/node_modules): ${pickStats.skippedIgnoredDir}` : "",
        pickStats.skippedUnsupported > 0 ? `бинарные / неподдерж.: ${pickStats.skippedUnsupported}` : "",
        pickStats.skippedTooLarge > 0 ? `> 2 МБ: ${pickStats.skippedTooLarge}` : "",
        pickStats.skippedLimit > 0 ? `сверх лимита (250 файлов / 25 МБ): ${pickStats.skippedLimit}` : ""
      ].filter(Boolean)
    : [];

  const progressPct = progress && progress.total > 0 ? Math.max(8, Math.round((progress.sent / progress.total) * 100)) : 0;

  return (
    <div className="modal-backdrop" onClick={onClose}>
      <div className="modal-card wide" onClick={(e) => e.stopPropagation()}>
        <div className="sheet-handle" />
        <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center", gap: 8 }}>
          <h3 style={{ margin: 0, display: "flex", alignItems: "center", gap: 8 }}>
            <FolderUp size={18} color="var(--accent)" />
            Загрузка проекта, кода и текстов
          </h3>
          <button className="btn sm" type="button" onClick={onClose}>
            Закрыть
          </button>
        </div>

        <div style={{ fontSize: 13, color: "var(--muted)" }}>
          Поддерживаются папки (<code>Go, TS/JS, Python, C/C++, Rust, Markdown, TXT, YAML, JSON</code>) и{" "}
          <code>.zip</code> архивы. Служебные каталоги и бинарники автоматически отфильтровываются на клиенте перед отправкой пакетами до 250 файлов (25 МБ).
        </div>

        {/* Source Pickers */}
        <div style={{ display: "grid", gridTemplateColumns: "repeat(auto-fit, minmax(170px, 1fr))", gap: 8 }}>
          <button type="button" className="btn" onClick={() => folderInputRef.current?.click()}>
            <FolderUp size={15} color="var(--accent)" />
            Выбрать папку проекта
          </button>

          <button type="button" className="btn" onClick={() => filesInputRef.current?.click()}>
            <FileCode2 size={15} color="var(--green)" />
            Выбрать файлы (код / текст)
          </button>

          <button type="button" className="btn" onClick={() => zipInputRef.current?.click()}>
            <FileArchive size={15} color="var(--amber)" />
            Загрузить .zip архив
          </button>
        </div>

        <input
          ref={folderInputRef}
          type="file"
          hidden
          multiple
          // @ts-expect-error webkitdirectory is standard in Chromium/Safari/Firefox for folder upload
          webkitdirectory=""
          onChange={(e) => acceptPickedFiles(e.target.files, "folder")}
        />
        <input
          ref={filesInputRef}
          type="file"
          hidden
          multiple
          onChange={(e) => acceptPickedFiles(e.target.files, "files")}
        />
        <input
          ref={zipInputRef}
          type="file"
          hidden
          accept=".zip,application/zip"
          onChange={(e) => acceptPickedFiles(e.target.files, "zip")}
        />

        <form onSubmit={handleSubmit} style={{ display: "flex", flexDirection: "column", gap: 10 }}>
          <div className="session-form-grid">
            <input
              className="input"
              value={projectName}
              onChange={(e) => setProjectName(e.target.value)}
              placeholder="Название проекта (тема в графе)"
            />
            <select
              className="select"
              value={categoryId}
              onChange={(e) => setCategoryId(e.target.value)}
              aria-label="Категория проекта"
            >
              <option value="">Создать / использовать «Проекты»</option>
              {categories.map((c) => (
                <option key={c.id} value={c.id}>
                  {c.name}
                </option>
              ))}
            </select>
          </div>

          <input
            className="input"
            value={tagsRaw}
            onChange={(e) => setTagsRaw(e.target.value)}
            placeholder="Дополнительные теги через запятую (необязательно)"
          />

          {pickStats && (
            <div className="wan-box">
              <div style={{ fontSize: 12.5, fontWeight: 700 }}>
                К загрузке: {picked.length} файл(ов) ({formatBytes(pickStats.totalBytes)}) · всего в выборе: {pickStats.total}
              </div>
              {picked.length > 0 && (
                <div className="mono">
                  {picked.slice(0, 5).map((it) => it.path).join(" · ")}
                  {picked.length > 5 ? ` · и ещё ${picked.length - 5}` : ""}
                </div>
              )}
              {skippedDetails.length > 0 && (
                <div className="mono" style={{ color: "var(--amber)" }}>
                  Отфильтровано: {skippedDetails.join(" · ")}
                </div>
              )}
            </div>
          )}

          {busy && progress && (
            <div style={{ display: "flex", flexDirection: "column", gap: 4 }}>
              <div className="mono">
                Пакетная отправка: {progress.sent} / {progress.total} файлов ({progressPct}%)...
              </div>
              <div className="progress-track">
                <div className="progress-fill" style={{ width: `${progressPct}%` }} />
              </div>
            </div>
          )}

          {errMsg && (
            <div
              style={{
                display: "flex",
                alignItems: "flex-start",
                gap: 8,
                padding: "9px 11px",
                borderRadius: 11,
                background: "rgba(255, 69, 58, 0.12)",
                border: "1px solid rgba(255, 69, 58, 0.35)",
                color: "var(--red)",
                fontSize: 12.5,
                fontWeight: 600
              }}
            >
              <AlertCircle size={16} style={{ flexShrink: 0, marginTop: 1 }} />
              <span>{errMsg}</span>
            </div>
          )}

          {result && (
            <div className="edge-mode-banner">
              <span style={{ display: "inline-flex", alignItems: "center", gap: 7 }}>
                <CheckCircle2 size={16} color="var(--green)" />
                <span>
                  Готово: <strong>{result.projectName}</strong> · импортировано{" "}
                  <strong>{result.importedFiles}</strong> · автосвязей:{" "}
                  <strong>{result.autoEdges}</strong>
                  {result.skippedFiles > 0 ? ` · отфильтровано: ${result.skippedFiles}` : ""}
                </span>
              </span>
              <button
                className="btn sm primary"
                type="button"
                onClick={() => {
                  onImported(result, true);
                  onClose();
                }}
              >
                <Sparkles size={13} />
                Показать проект на графе
              </button>
            </div>
          )}

          <div className="row-gap" style={{ justifyContent: "flex-end" }}>
            <button className="btn primary" type="submit" disabled={busy || picked.length === 0}>
              <FolderUp size={15} />
              {busy ? "Импорт и анализ связей..." : "Загрузить и построить связи"}
            </button>
          </div>
        </form>
      </div>
    </div>
  );
};
