import React, { useRef, useState } from "react";
import { CheckCircle2, FileCode2, FileArchive, FolderUp, Sparkles } from "lucide-react";
import { Category, ImportProjectResult, importProject } from "../api";

interface Props {
  categories: Category[];
  userId: string;
  userName: string;
  onImported: (res: ImportProjectResult, focusGraph: boolean) => void;
  onNotify: (title: string, body: string) => void;
  onClose: () => void;
}

export const ProjectImportModal: React.FC<Props> = ({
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

  const [selectedFiles, setSelectedFiles] = useState<File[]>([]);
  const [selectedPaths, setSelectedPaths] = useState<string[]>([]);
  const [projectName, setProjectName] = useState("");
  const [categoryId, setCategoryId] = useState(categories[0]?.id || "");
  const [tagsRaw, setTagsRaw] = useState("");
  const [busy, setBusy] = useState(false);
  const [errMsg, setErrMsg] = useState("");
  const [result, setResult] = useState<ImportProjectResult | null>(null);

  const acceptPickedFiles = (list: FileList | null, mode: "folder" | "files" | "zip") => {
    if (!list || list.length === 0) return;
    const arr = Array.from(list);
    const paths = arr.map((f) => {
      const rel = (f as File & { webkitRelativePath?: string }).webkitRelativePath;
      return rel && rel.trim() ? rel : f.name;
    });
    setSelectedFiles(arr);
    setSelectedPaths(paths);
    setErrMsg("");
    setResult(null);

    if (!projectName.trim()) {
      if (mode === "folder" && paths[0]?.includes("/")) {
        setProjectName(paths[0].split("/")[0]);
      } else if (mode === "zip") {
        setProjectName(arr[0].name.replace(/\.zip$/i, ""));
      } else if (arr.length === 1) {
        setProjectName(arr[0].name.replace(/\.[^.]+$/, ""));
      } else {
        setProjectName("Проект " + new Date().toLocaleTimeString("ru-RU", { hour: "2-digit", minute: "2-digit" }));
      }
    }
  };

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (selectedFiles.length === 0 || busy) return;
    setBusy(true);
    setErrMsg("");
    try {
      const tags = tagsRaw
        .split(",")
        .map((t) => t.trim())
        .filter(Boolean);
      const res = await importProject({
        files: selectedFiles,
        paths: selectedPaths,
        projectName: projectName.trim(),
        categoryId,
        tags,
        authorId: userId,
        authorName: userName
      });
      setResult(res);
      onImported(res, false);
      onNotify(
        "Проект загружен",
        `Файлов: ${res.importedFiles} · Автосвязей в графе: ${res.autoEdges}`
      );
    } catch (err) {
      setErrMsg(err instanceof Error ? err.message : "Не удалось импортировать проект");
    } finally {
      setBusy(false);
    }
  };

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
          Поддерживаются целые папки (<code>Go, TS/JS, Python, C/C++, Rust, Markdown, TXT, YAML, JSON</code>) и{" "}
          <code>.zip</code> архивы. Служебные папки вроде <code>node_modules</code> и <code>.git</code> пропускаются, а связи (импорты, ссылки, общие символы и темы) выстраиваются в графе автоматически.
        </div>

        {/* Source Pickers */}
        <div style={{ display: "grid", gridTemplateColumns: "repeat(auto-fit, minmax(170px, 1fr))", gap: 8 }}>
          <button
            type="button"
            className="btn"
            onClick={() => folderInputRef.current?.click()}
          >
            <FolderUp size={15} color="var(--accent)" />
            Выбрать папку проекта
          </button>

          <button
            type="button"
            className="btn"
            onClick={() => filesInputRef.current?.click()}
          >
            <FileCode2 size={15} color="var(--green)" />
            Выбрать файлы (код / текст)
          </button>

          <button
            type="button"
            className="btn"
            onClick={() => zipInputRef.current?.click()}
          >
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

          {selectedFiles.length > 0 && (
            <div className="wan-box">
              <div style={{ fontSize: 12.5, fontWeight: 700 }}>
                Выбрано элементов: {selectedFiles.length}
              </div>
              <div className="mono">
                {selectedPaths.slice(0, 5).join(" · ")}
                {selectedPaths.length > 5 ? ` · и ещё ${selectedPaths.length - 5}` : ""}
              </div>
            </div>
          )}

          {errMsg && <div style={{ color: "var(--red)", fontSize: 12.5, fontWeight: 600 }}>{errMsg}</div>}

          {result && (
            <div className="edge-mode-banner">
              <span style={{ display: "inline-flex", alignItems: "center", gap: 7 }}>
                <CheckCircle2 size={16} color="var(--green)" />
                <span>
                  Готово: <strong>{result.projectName}</strong> · импортировано{" "}
                  <strong>{result.importedFiles}</strong> · автосвязей:{" "}
                  <strong>{result.autoEdges}</strong>
                  {result.skippedFiles > 0 ? ` · пропущено: ${result.skippedFiles}` : ""}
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
            <button
              className="btn primary"
              type="submit"
              disabled={busy || selectedFiles.length === 0}
            >
              <FolderUp size={15} />
              {busy ? "Импорт и анализ связей..." : "Загрузить и построить связи"}
            </button>
          </div>
        </form>
      </div>
    </div>
  );
};
