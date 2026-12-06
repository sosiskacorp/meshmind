import React, { useState } from "react";
import { MaterialView, TaxonomyResponse } from "../api";

interface EditorModalProps {
  mode: "create" | "edit";
  selectedMat: MaterialView | null;
  taxonomy: TaxonomyResponse;
  userId: string;
  userName: string;
  onSave: (data: { title: string; content: string; categoryId: string; topicId: string; tags: string[] }) => Promise<void>;
  onClose: () => void;
}

export const MaterialEditorModal: React.FC<EditorModalProps> = ({
  mode,
  selectedMat,
  taxonomy,
  userId,
  userName,
  onSave,
  onClose
}) => {
  const initCat =
    mode === "edit" && selectedMat
      ? selectedMat.categoryId
      : taxonomy.categories[0]?.id || "cat-notes";
  const initTop =
    mode === "edit" && selectedMat
      ? selectedMat.topicId
      : taxonomy.topics.find((t) => t.categoryId === initCat)?.id || taxonomy.topics[0]?.id || "";

  const [title, setTitle] = useState(mode === "edit" && selectedMat ? selectedMat.title : "");
  const [content, setContent] = useState(mode === "edit" && selectedMat ? selectedMat.content : "# Новый материал\n\n");
  const [catId, setCatId] = useState(initCat);
  const [topId, setTopId] = useState(initTop);
  const [tagsText, setTagsText] = useState(
    mode === "edit" && selectedMat ? (selectedMat.tags || []).join(", ") : ""
  );
  const [saving, setSaving] = useState(false);

  const editorTopics = taxonomy.topics.filter((t) => !catId || t.categoryId === catId);

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!title.trim()) return;
    setSaving(true);
    try {
      await onSave({
        title: title.trim(),
        content,
        categoryId: catId,
        topicId: topId,
        tags: tagsText.split(",").map((s) => s.trim()).filter(Boolean)
      });
    } finally {
      setSaving(false);
    }
  };

  return (
    <div className="modal-backdrop" onClick={onClose}>
      <form className="modal-card" onClick={(e) => e.stopPropagation()} onSubmit={handleSubmit}>
        <h3 style={{ margin: 0 }}>
          {mode === "create" ? "Создать материал в базе знаний" : "Редактировать материал"}
        </h3>
        <div className="mono">
          {mode === "create"
            ? `Автор: ${userName} (${userId}) — дата и авторство фиксируются автоматически`
            : `Автор: ${selectedMat?.authorName} (сохраняется) · Редактор: ${userName}`}
        </div>

        <input
          className="input"
          required
          value={title}
          onChange={(e) => setTitle(e.target.value)}
          placeholder="Название материала"
        />

        <div className="row-gap">
          <select
            className="select"
            value={catId}
            onChange={(e) => {
              const nextCat = e.target.value;
              setCatId(nextCat);
              const firstTopic = taxonomy.topics.find((t) => t.categoryId === nextCat);
              if (firstTopic) setTopId(firstTopic.id);
            }}
          >
            {taxonomy.categories.map((c) => (
              <option key={c.id} value={c.id}>
                {c.name}
              </option>
            ))}
          </select>

          <select className="select" value={topId} onChange={(e) => setTopId(e.target.value)}>
            {editorTopics.map((t) => (
              <option key={t.id} value={t.id}>
                {t.name}
              </option>
            ))}
          </select>
        </div>

        <input
          className="input"
          value={tagsText}
          onChange={(e) => setTagsText(e.target.value)}
          placeholder="Теги через запятую (например: go, p2p, security)"
        />

        <textarea
          className="textarea"
          value={content}
          onChange={(e) => setContent(e.target.value)}
          placeholder="Текст материала в Markdown..."
        />

        <div className="row-gap" style={{ justifyContent: "flex-end" }}>
          <button className="btn" type="button" onClick={onClose}>
            Отмена
          </button>
          <button className="btn primary" type="submit" disabled={saving}>
            {saving ? "Сохранение..." : "Сохранить и синхронизировать"}
          </button>
        </div>
      </form>
    </div>
  );
};

interface TaxonomyModalProps {
  taxonomy: TaxonomyResponse;
  onCreateCategory: (name: string) => Promise<string>;
  onCreateTopic: (name: string, categoryId: string) => Promise<void>;
  onClose: () => void;
}

export const TaxonomyModal: React.FC<TaxonomyModalProps> = ({
  taxonomy,
  onCreateCategory,
  onCreateTopic,
  onClose
}) => {
  const [newCatName, setNewCatName] = useState("");
  const [newTopName, setNewTopName] = useState("");
  const [newTopCatId, setNewTopCatId] = useState(taxonomy.categories[0]?.id || "");

  return (
    <div className="modal-backdrop" onClick={onClose}>
      <div className="modal-card" onClick={(e) => e.stopPropagation()}>
        <h3 style={{ margin: 0 }}>Управление категориями и темами</h3>

        <form
          className="row-gap"
          onSubmit={async (e) => {
            e.preventDefault();
            if (!newCatName.trim()) return;
            const catId = await onCreateCategory(newCatName.trim());
            setNewCatName("");
            setNewTopCatId(catId);
          }}
        >
          <input
            className="input"
            value={newCatName}
            onChange={(e) => setNewCatName(e.target.value)}
            placeholder="Новая категория (например: Сети и протоколы)"
          />
          <button className="btn primary" type="submit">
            + Категория
          </button>
        </form>

        <form
          style={{ display: "flex", flexDirection: "column", gap: 8 }}
          onSubmit={async (e) => {
            e.preventDefault();
            if (!newTopName.trim()) return;
            await onCreateTopic(newTopName.trim(), newTopCatId || taxonomy.categories[0]?.id || "cat-notes");
            setNewTopName("");
          }}
        >
          <select className="select" value={newTopCatId} onChange={(e) => setNewTopCatId(e.target.value)}>
            {taxonomy.categories.map((c) => (
              <option key={c.id} value={c.id}>
                В категорию: {c.name}
              </option>
            ))}
          </select>
          <div className="row-gap">
            <input
              className="input"
              value={newTopName}
              onChange={(e) => setNewTopName(e.target.value)}
              placeholder="Новая тема (например: QUIC и WebRTC)"
            />
            <button className="btn primary" type="submit">
              + Тема
            </button>
          </div>
        </form>

        <div className="row-gap" style={{ justifyContent: "flex-end" }}>
          <button className="btn" type="button" onClick={onClose}>
            Готово
          </button>
        </div>
      </div>
    </div>
  );
};

interface EdgeCreateModalProps {
  sourceLabel: string;
  targetLabel: string;
  onCreate: (label: string) => Promise<void>;
  onClose: () => void;
}

export const EdgeCreateModal: React.FC<EdgeCreateModalProps> = ({
  sourceLabel,
  targetLabel,
  onCreate,
  onClose
}) => {
  const [label, setLabel] = useState("связано с");

  return (
    <div className="modal-backdrop" onClick={onClose}>
      <form
        className="modal-card narrow"
        onClick={(e) => e.stopPropagation()}
        onSubmit={async (e) => {
          e.preventDefault();
          await onCreate(label);
        }}
      >
        <h3 style={{ margin: 0 }}>Создать связь в графе</h3>
        <p className="mono" style={{ margin: 0 }}>
          {sourceLabel} → {targetLabel}
        </p>
        <input
          className="input"
          autoFocus
          value={label}
          onChange={(e) => setLabel(e.target.value)}
          placeholder="Название связи (например: зависит от, поясняет)"
        />
        <div className="row-gap" style={{ justifyContent: "center" }}>
          <button className="btn" type="button" onClick={onClose}>
            Отмена
          </button>
          <button className="btn primary" type="submit">
            Создать связь
          </button>
        </div>
      </form>
    </div>
  );
};
