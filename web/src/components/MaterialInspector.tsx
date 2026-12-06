import React, { useState } from "react";
import { Check, Edit3, FileCode2, Sparkles, Trash2, Unlink, X } from "lucide-react";
import { GraphEdge, MaterialView } from "../api";
import { CodeBlockView, MarkdownView } from "./MarkdownView";

interface Props {
  material: MaterialView | null;
  edges: GraphEdge[];
  otherMaterials: MaterialView[];
  titleById: Map<string, string>;
  onEditMaterial: () => void;
  onDeleteMaterial: (id: string) => Promise<void>;
  onCreateEdge: (source: string, target: string, label: string) => Promise<void>;
  onRenameEdge: (id: string, label: string) => Promise<void>;
  onDeleteEdge: (edgeId?: string, source?: string, target?: string) => Promise<void>;
  onAskAboutFile: (fileName: string) => void;
}

function formatDate(iso?: string): string {
  if (!iso) return "—";
  try {
    return new Date(iso).toLocaleString("ru-RU", {
      day: "2-digit",
      month: "2-digit",
      year: "2-digit",
      hour: "2-digit",
      minute: "2-digit"
    });
  } catch {
    return iso;
  }
}

export const MaterialInspector: React.FC<Props> = ({
  material,
  edges,
  otherMaterials,
  titleById,
  onEditMaterial,
  onDeleteMaterial,
  onCreateEdge,
  onRenameEdge,
  onDeleteEdge,
  onAskAboutFile
}) => {
  const [confirmDeleteId, setConfirmDeleteId] = useState<string | null>(null);
  const [editingEdgeId, setEditingEdgeId] = useState<string | null>(null);
  const [editingEdgeLabel, setEditingEdgeLabel] = useState("");
  const [quickTargetId, setQuickTargetId] = useState("");
  const [quickEdgeLabel, setQuickEdgeLabel] = useState("зависит от");
  const [viewMode, setViewMode] = useState<"rich" | "raw">("rich");

  const isMarkdownDoc =
    !material?.ext ||
    [".md", ".markdown", ".txt", ".rst"].includes((material.ext || "").toLowerCase());

  if (!material) {
    return (
      <div className="card doc-drawer">
        <div style={{ color: "var(--muted)", fontSize: 13 }}>Выберите материал из списка или на графе.</div>
      </div>
    );
  }

  return (
    <div className="card doc-drawer">
      <div style={{ display: "flex", justifyContent: "space-between", alignItems: "flex-start", gap: 8 }}>
        <div style={{ minWidth: 0 }}>
          <div style={{ display: "flex", alignItems: "center", gap: 6, fontWeight: 800, fontSize: 15 }}>
            <FileCode2 size={16} color="var(--accent)" />
            <span style={{ overflow: "hidden", textOverflow: "ellipsis" }}>{material.title}</span>
          </div>
          <div className="mono">{material.relPath} · {material.wordCount} слов</div>
        </div>
        <div className="row-gap">
          <button className="btn sm" type="button" onClick={onEditMaterial} title="Редактировать материал">
            <Edit3 size={13} />
          </button>
          {confirmDeleteId === material.id ? (
            <>
              <button
                className="btn-danger btn-xs"
                type="button"
                onClick={async () => {
                  await onDeleteMaterial(material.id);
                  setConfirmDeleteId(null);
                }}
                title="Подтвердить удаление"
              >
                Да, удалить
              </button>
              <button
                className="btn btn-xs"
                type="button"
                onClick={() => setConfirmDeleteId(null)}
                title="Отменить удаление"
              >
                Нет
              </button>
            </>
          ) : (
            <button
              className="btn-danger btn-xs"
              type="button"
              onClick={() => setConfirmDeleteId(material.id)}
              title="Удалить узел из графа"
            >
              <Trash2 size={13} />
            </button>
          )}
          <button className="btn sm primary" type="button" onClick={() => onAskAboutFile(material.name)}>
            <Sparkles size={13} />
            AI
          </button>
        </div>
      </div>

      <div className="tags-row">
        <span className="tag">{material.categoryName || "Категория"}</span>
        <span className="tag">{material.topicName || "Тема"}</span>
        {(material.tags || []).map((t) => (
          <span className="tag-chip" key={t}>
            #{t}
          </span>
        ))}
      </div>

      <div className="meta-grid">
        <div>
          <strong>Автор:</strong> {material.authorName} ({material.authorId}) · {formatDate(material.createdAt)}
        </div>
        <div>
          <strong>Редактор:</strong> {material.lastEditorName} · {formatDate(material.updatedAt)}
        </div>
      </div>

      <div style={{ display: "flex", flexDirection: "column", gap: 6 }}>
        <div style={{ fontSize: 12, fontWeight: 700, color: "var(--muted)" }}>
          Связи узла ({edges.length})
        </div>
        <div className="edge-list">
          {edges.map((edge, idx) => {
            const otherId = edge.source === material.id ? edge.target : edge.source;
            const otherTitle = titleById.get(otherId) || otherId;
            const isEditing = Boolean(edge.id && editingEdgeId === edge.id);
            return (
              <div className="edge-item" key={edge.id || `${edge.source}-${edge.target}-${idx}`}>
                <div style={{ minWidth: 0, flex: 1 }}>
                  <div style={{ fontWeight: 600, overflow: "hidden", textOverflow: "ellipsis", whiteSpace: "nowrap" }}>
                    → {otherTitle}
                  </div>
                  {isEditing ? (
                    <div className="row-gap" style={{ marginTop: 4 }}>
                      <input
                        className="input"
                        style={{ padding: "4px 8px", fontSize: 12 }}
                        value={editingEdgeLabel}
                        onChange={(e) => setEditingEdgeLabel(e.target.value)}
                      />
                      <button
                        className="btn btn-xs primary"
                        type="button"
                        onClick={async () => {
                          if (!edge.id || !editingEdgeLabel.trim()) return;
                          await onRenameEdge(edge.id, editingEdgeLabel.trim());
                          setEditingEdgeId(null);
                          setEditingEdgeLabel("");
                        }}
                        title="Сохранить"
                      >
                        <Check size={12} />
                      </button>
                      <button className="btn btn-xs" type="button" onClick={() => setEditingEdgeId(null)} title="Отмена">
                        <X size={12} />
                      </button>
                    </div>
                  ) : (
                    <div className="row-gap" style={{ marginTop: 2 }}>
                      <span className={`edge-badge ${edge.manual ? "manual" : ""}`}>
                        {edge.manual ? edge.label || "ручная связь" : `авто: ${edge.sharedTerm || "контекст"}`}
                      </span>
                    </div>
                  )}
                </div>
                <div className="row-gap">
                  {edge.manual && edge.id && !isEditing && (
                    <button
                      className="btn btn-xs"
                      type="button"
                      onClick={() => {
                        setEditingEdgeId(edge.id!);
                        setEditingEdgeLabel(edge.label || "связано с");
                      }}
                      title="Переименовать связь"
                    >
                      <Edit3 size={12} />
                    </button>
                  )}
                  <button
                    className="btn-danger btn-xs"
                    type="button"
                    onClick={() => onDeleteEdge(edge.id, edge.source, edge.target)}
                    title={edge.manual ? "Удалить связь" : "Скрыть авто-связь"}
                  >
                    <Unlink size={12} />
                  </button>
                </div>
              </div>
            );
          })}
        </div>

        {otherMaterials.length > 0 && (
          <div className="row-gap wrap" style={{ marginTop: 2 }}>
            <select
              className="select"
              style={{ flex: "1 1 130px", minWidth: 0, fontSize: 12, padding: "6px 8px" }}
              value={quickTargetId || otherMaterials[0].id}
              onChange={(e) => setQuickTargetId(e.target.value)}
              aria-label="Целевой узел для связи"
            >
              {otherMaterials.map((m) => (
                <option key={m.id} value={m.id}>
                  {m.title}
                </option>
              ))}
            </select>
            <input
              className="input"
              style={{ flex: "0 1 115px", minWidth: 90, fontSize: 12, padding: "6px 8px" }}
              value={quickEdgeLabel}
              onChange={(e) => setQuickEdgeLabel(e.target.value)}
              placeholder="тип связи"
            />
            <button
              className="btn btn-xs primary"
              type="button"
              onClick={async () => {
                await onCreateEdge(material.id, quickTargetId || otherMaterials[0].id, quickEdgeLabel);
                setQuickTargetId("");
              }}
            >
              + Связать
            </button>
          </div>
        )}
      </div>

      {isMarkdownDoc ? (
        <div style={{ display: "flex", flexDirection: "column", gap: 6 }}>
          <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center" }}>
            <span style={{ fontSize: 12, fontWeight: 700, color: "var(--muted)" }}>Содержимое</span>
            <div className="seg-inline" role="group" aria-label="Формат просмотра материала">
              <button
                type="button"
                className={`seg-inline-btn ${viewMode === "rich" ? "active" : ""}`}
                onClick={() => setViewMode("rich")}
              >
                Просмотр
              </button>
              <button
                type="button"
                className={`seg-inline-btn ${viewMode === "raw" ? "active" : ""}`}
                onClick={() => setViewMode("raw")}
              >
                Исходник
              </button>
            </div>
          </div>
          {viewMode === "rich" ? (
            <div className="doc-preview-rich">
              <MarkdownView text={material.content} />
            </div>
          ) : (
            <pre className="doc-preview">{material.content}</pre>
          )}
        </div>
      ) : (
        <CodeBlockView
          code={material.content}
          language={(material.ext || "").replace(/^\./, "") || "code"}
        />
      )}
    </div>
  );
};
