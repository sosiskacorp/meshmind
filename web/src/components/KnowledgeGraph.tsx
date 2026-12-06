import React, { useEffect, useState } from "react";
import {
  ChevronRight,
  FolderPlus,
  FolderUp,
  Link2,
  PanelRight,
  Plus,
  RefreshCw,
  RotateCcw,
  Search,
  SlidersHorizontal,
  Sparkles,
  X
} from "lucide-react";
import {
  GraphData,
  KBFilterParams,
  MaterialView,
  TaxonomyResponse,
  createCategory,
  createEdge,
  createMaterial,
  createTopic,
  deleteEdge,
  deleteMaterial,
  syncKBWithPeers,
  updateEdge,
  updateMaterial
} from "../api";
import { GraphCanvas } from "./GraphCanvas";
import { MaterialInspector } from "./MaterialInspector";
import { EdgeCreateModal, MaterialEditorModal, TaxonomyModal } from "./KBModals";
import { ProjectImportModal } from "./ProjectImportModal";

interface Props {
  graph: GraphData;
  materials: MaterialView[];
  taxonomy: TaxonomyResponse;
  filters: KBFilterParams;
  theme: string;
  userId: string;
  userName: string;
  activeSessionId: string;
  onFiltersChange: (next: KBFilterParams) => void;
  onReloadKB: () => void;
  onAskAboutFile: (fileName: string) => void;
  onNotify: (title: string, body: string) => void;
}

export const KnowledgeGraph: React.FC<Props> = ({
  graph,
  materials,
  taxonomy,
  filters,
  theme,
  userId,
  userName,
  activeSessionId,
  onFiltersChange,
  onReloadKB,
  onAskAboutFile,
  onNotify
}) => {
  const [selectedId, setSelectedId] = useState<string | null>(null);
  const [editorMode, setEditorMode] = useState<"closed" | "create" | "edit">("closed");
  const [taxModal, setTaxModal] = useState(false);
  const [syncing, setSyncing] = useState(false);
  const [linkMode, setLinkMode] = useState(false);
  const [linkSourceId, setLinkSourceId] = useState<string | null>(null);
  const [linkTargetId, setLinkTargetId] = useState<string | null>(null);

  const [filtersOpen, setFiltersOpen] = useState(false);
  const [importModal, setImportModal] = useState(false);
  const [inspectorOpen, setInspectorOpen] = useState(true);
  const [mobileView, setMobileView] = useState<"graph" | "list">("graph");
  const [mobileInspectorOpen, setMobileInspectorOpen] = useState(false);

  useEffect(() => {
    if (materials.length === 0) {
      setSelectedId(null);
      return;
    }
    if (!selectedId || !materials.some((m) => m.id === selectedId)) {
      setSelectedId(materials[0].id);
    }
  }, [materials, selectedId]);

  const activeFilterCount =
    (filters.categoryId ? 1 : 0) +
    (filters.topicId ? 1 : 0) +
    (filters.authorId ? 1 : 0) +
    (filters.dateFrom ? 1 : 0) +
    (filters.dateTo ? 1 : 0) +
    (filters.tags?.length || 0);

  const selectedMat = materials.find((m) => m.id === selectedId) || null;
  const nodeEdges = selectedMat
    ? graph.edges.filter((e) => e.source === selectedMat.id || e.target === selectedMat.id)
    : [];
  const otherMaterials = materials.filter((m) => m.id !== selectedMat?.id);
  const titleById = new Map(materials.map((m) => [m.id, m.title || m.name]));
  const filteredTopicsForSelect = taxonomy.topics.filter(
    (t) => !filters.categoryId || t.categoryId === filters.categoryId
  );

  const toggleTagFilter = (tag: string) => {
    const current = filters.tags || [];
    const next = current.includes(tag) ? current.filter((t) => t !== tag) : [...current, tag];
    onFiltersChange({ ...filters, tags: next });
  };

  const handleSaveMaterial = async (data: {
    title: string;
    content: string;
    categoryId: string;
    topicId: string;
    tags: string[];
  }) => {
    if (editorMode === "create") {
      const created = await createMaterial({
        ...data,
        sessionId: activeSessionId,
        authorId: userId,
        authorName: userName
      });
      setSelectedId(created.id);
      onNotify("База знаний", `Материал «${created.title}» создан`);
    } else if (editorMode === "edit" && selectedMat) {
      const updated = await updateMaterial(selectedMat.id, {
        ...data,
        editorId: userId,
        editorName: userName
      });
      setSelectedId(updated.id);
      onNotify("База знаний", `Материал «${updated.title}» обновлён`);
    }
    setEditorMode("closed");
    onReloadKB();
  };

  const handleCreateManualEdge = async (source: string, target: string, label: string) => {
    if (!source || !target || source === target) return;
    const cleanLabel = label.trim() || "связано с";
    await createEdge(source, target, cleanLabel, userName);
    setLinkSourceId(null);
    setLinkTargetId(null);
    setLinkMode(false);
    onReloadKB();
    onNotify("Связи графа", `Связь «${cleanLabel}» добавлена`);
  };

  const renderInspectorContent = () => (
    <MaterialInspector
      material={selectedMat}
      edges={nodeEdges}
      otherMaterials={otherMaterials}
      titleById={titleById}
      onEditMaterial={() => {
        setMobileInspectorOpen(false);
        setEditorMode("edit");
      }}
      onDeleteMaterial={async (id) => {
        const deletedTitle = selectedMat?.title || id;
        await deleteMaterial(id);
        setMobileInspectorOpen(false);
        onReloadKB();
        onNotify("Граф знаний", `Узел «${deletedTitle}» удалён`);
      }}
      onCreateEdge={handleCreateManualEdge}
      onRenameEdge={async (id, label) => {
        await updateEdge(id, label);
        onReloadKB();
        onNotify("Связи графа", "Подпись связи обновлена");
      }}
      onDeleteEdge={async (edgeId, source, target) => {
        await deleteEdge(edgeId, source, target);
        onReloadKB();
        onNotify("Связи графа", edgeId ? "Связь удалена" : "Авто-связь скрыта");
      }}
      onAskAboutFile={(fileName) => {
        setMobileInspectorOpen(false);
        onAskAboutFile(fileName);
      }}
    />
  );

  return (
    <div className="stage-root">
      {/* Compact Single-Row App Header */}
      <div className="stage-header">
        <div className="search-field">
          <Search size={15} className="search-field-icon" />
          <input
            className="input"
            value={filters.q || ""}
            onChange={(e) => onFiltersChange({ ...filters, q: e.target.value })}
            placeholder="Поиск материалов..."
          />
          {filters.q && (
            <button
              type="button"
              className="search-clear-btn"
              onClick={() => onFiltersChange({ ...filters, q: "" })}
              aria-label="Очистить поиск"
            >
              <X size={12} />
            </button>
          )}
        </div>

        <div className="seg-inline mobile-only-flex" role="group" aria-label="Режим базы знаний">
          <button
            type="button"
            className={`seg-inline-btn ${mobileView === "graph" ? "active" : ""}`}
            onClick={() => setMobileView("graph")}
          >
            Граф
          </button>
          <button
            type="button"
            className={`seg-inline-btn ${mobileView === "list" ? "active" : ""}`}
            onClick={() => setMobileView("list")}
          >
            Список ({materials.length})
          </button>
        </div>

        <div className="row-gap">
          <button
            className="btn sm"
            style={
              filtersOpen || activeFilterCount > 0
                ? { borderColor: "var(--accent)", background: "var(--accent-soft)" }
                : undefined
            }
            type="button"
            aria-expanded={filtersOpen}
            onClick={() => setFiltersOpen((v) => !v)}
            title="Фильтры и инструменты базы знаний"
          >
            <SlidersHorizontal size={14} />
            <span className="btn-label-desktop">Фильтры</span>
            {activeFilterCount > 0 && <span className="filter-count-pill">{activeFilterCount}</span>}
          </button>

          <button
            className={`btn sm desktop-only ${linkMode ? "primary" : ""}`}
            type="button"
            onClick={() => {
              setLinkMode((v) => !v);
              setLinkSourceId(null);
              setLinkTargetId(null);
            }}
            title="Соединить два узла на графе"
          >
            <Link2 size={14} />
            <span>{linkMode ? "Отм. связь" : "Связь"}</span>
          </button>

          <button
            className="btn sm desktop-only"
            style={inspectorOpen ? { borderColor: "var(--accent)" } : undefined}
            type="button"
            onClick={() => setInspectorOpen((v) => !v)}
            title="Показать / скрыть инспектор"
          >
            <PanelRight size={14} />
          </button>

          <button
            className="btn sm desktop-only"
            type="button"
            onClick={() => setImportModal(true)}
            title="Загрузить проект, папку, ZIP или набор файлов"
          >
            <FolderUp size={14} />
            <span>Импорт</span>
          </button>

          <button className="btn sm primary" type="button" onClick={() => setEditorMode("create")}>
            <Plus size={14} />
            <span className="btn-label-desktop">Новый материал</span>
          </button>
        </div>
      </div>

      {/* Collapsible Filter Drawer */}
      {filtersOpen && (
        <div className="filter-drawer">
          <div className="kb-filter-row">
            <select
              className="select"
              value={filters.categoryId || ""}
              onChange={(e) => onFiltersChange({ ...filters, categoryId: e.target.value, topicId: "" })}
              aria-label="Фильтр по категории"
            >
              <option value="">Все категории</option>
              {taxonomy.categories.map((c) => (
                <option key={c.id} value={c.id}>
                  {c.name}
                </option>
              ))}
            </select>

            <select
              className="select"
              value={filters.topicId || ""}
              onChange={(e) => onFiltersChange({ ...filters, topicId: e.target.value })}
              aria-label="Фильтр по теме"
            >
              <option value="">Все темы</option>
              {filteredTopicsForSelect.map((t) => (
                <option key={t.id} value={t.id}>
                  {t.name}
                </option>
              ))}
            </select>

            <select
              className="select"
              value={filters.authorId || ""}
              onChange={(e) => onFiltersChange({ ...filters, authorId: e.target.value })}
              aria-label="Фильтр по автору"
            >
              <option value="">Все авторы</option>
              {taxonomy.authors.map((a) => (
                <option key={a.id} value={a.id}>
                  {a.name}
                </option>
              ))}
            </select>

            <label className="date-field" title="Дата создания от">
              <span className="date-field-label">От</span>
              <input
                className="date-input"
                type="date"
                value={filters.dateFrom || ""}
                onChange={(e) => onFiltersChange({ ...filters, dateFrom: e.target.value })}
                aria-label="Дата создания от"
              />
            </label>

            <label className="date-field" title="Дата создания до">
              <span className="date-field-label">До</span>
              <input
                className="date-input"
                type="date"
                value={filters.dateTo || ""}
                onChange={(e) => onFiltersChange({ ...filters, dateTo: e.target.value })}
                aria-label="Дата создания до"
              />
            </label>

            <button
              className="btn sm"
              type="button"
              onClick={() => onFiltersChange({})}
              title="Сбросить все фильтры"
            >
              <RotateCcw size={13} />
              Сброс
            </button>
          </div>

          <div className="kb-actions-row">
            <div className="tags-row">
              <span className="mono" style={{ fontWeight: 700, flexShrink: 0 }}>
                Теги:
              </span>
              {taxonomy.tags.map((tag) => (
                <button
                  key={tag}
                  type="button"
                  className={`tag-chip ${(filters.tags || []).includes(tag) ? "active" : ""}`}
                  onClick={() => toggleTagFilter(tag)}
                >
                  #{tag}
                </button>
              ))}
            </div>

            <div className="row-gap" style={{ flexWrap: "wrap" }}>
              <button
                className={`btn sm mobile-only-flex ${linkMode ? "primary" : ""}`}
                type="button"
                onClick={() => {
                  setLinkMode((v) => !v);
                  setLinkSourceId(null);
                  setLinkTargetId(null);
                }}
              >
                <Link2 size={14} />
                {linkMode ? "Отм. связь" : "Режим связи"}
              </button>
              <button className="btn sm" type="button" onClick={() => setImportModal(true)}>
                <FolderUp size={14} />
                Импорт проекта / файлов
              </button>
              <button className="btn sm" type="button" onClick={() => setTaxModal(true)}>
                <FolderPlus size={14} />
                Категория / Тема
              </button>
              <button
                className="btn sm"
                type="button"
                disabled={syncing}
                onClick={async () => {
                  setSyncing(true);
                  try {
                    const res = await syncKBWithPeers();
                    onReloadKB();
                    onNotify("P2P Синхронизация", `Синхронизация завершена (обновлено материалов: ${res.merged})`);
                  } finally {
                    setSyncing(false);
                  }
                }}
              >
                <RefreshCw size={13} />
                {syncing ? "Синхр..." : "Синхр. P2P"}
              </button>
            </div>
          </div>
        </div>
      )}

      {linkMode && (
        <div className="edge-mode-banner" style={{ margin: "8px 14px 0" }}>
          <span>
            {!linkSourceId
              ? "Режим связи: кликните по 1-му узлу на графе (источник)"
              : `Источник: «${titleById.get(linkSourceId) || linkSourceId}» — кликните по 2-му узлу (цель)`}
          </span>
          <button
            className="btn btn-xs"
            type="button"
            onClick={() => {
              setLinkMode(false);
              setLinkSourceId(null);
              setLinkTargetId(null);
            }}
          >
            Выйти
          </button>
        </div>
      )}

      {/* Full-Height Split Stage */}
      <div className="split-stage kb-split-stage">
        {/* Left Materials Sidebar (Desktop always, Mobile only when mobileView === 'list') */}
        <aside className={`pane-col kb-list-pane ${mobileView === "graph" ? "hide-mobile" : ""}`}>
          <div className="pane-subhead">
            <span>Материалы ({materials.length})</span>
          </div>
          <div className="pane-scroll">
            {materials.map((m) => (
              <button
                key={m.id}
                type="button"
                className={`mat-item ${m.id === selectedId ? "active" : ""}`}
                onClick={() => {
                  setSelectedId(m.id);
                  setMobileInspectorOpen(true);
                }}
              >
                <div style={{ fontWeight: 600, fontSize: 13.5 }}>{m.title || m.name}</div>
                <div className="mono">
                  {m.categoryName || "Без кат."} · {m.topicName || "—"}
                </div>
                <div className="mono">Автор: {m.authorName}</div>
              </button>
            ))}
            {materials.length === 0 && (
              <div style={{ color: "var(--muted)", fontSize: 12.5, lineHeight: 1.5 }}>
                В этой сессии пока нет материалов. Создайте заметку или загрузите проект через кнопку «Импорт».
              </div>
            )}
          </div>
        </aside>

        {/* Center Full-Height Graph Canvas */}
        <section className={`kb-canvas-pane ${mobileView === "list" ? "hide-mobile" : ""}`}>
          <GraphCanvas
            graph={graph}
            selectedId={selectedId}
            theme={theme}
            linkMode={linkMode}
            linkSourceId={linkSourceId}
            onSelectNode={setSelectedId}
            onPickLinkNode={(id) => {
              setSelectedId(id);
              if (!linkSourceId) setLinkSourceId(id);
              else if (linkSourceId !== id) setLinkTargetId(id);
            }}
            onDoubleClickEmpty={() => setEditorMode("create")}
          />

          {/* Mobile / Tablet Floating Node Bar (opens Inspector Bottom Sheet with 1 tap) */}
          {selectedMat && (
            <div className="graph-selection-bar mobile-only-flex">
              <div style={{ minWidth: 0, flex: 1 }}>
                <div
                  style={{
                    fontWeight: 700,
                    fontSize: 13.5,
                    overflow: "hidden",
                    textOverflow: "ellipsis",
                    whiteSpace: "nowrap"
                  }}
                >
                  {selectedMat.title}
                </div>
                <div className="mono" style={{ whiteSpace: "nowrap", overflow: "hidden", textOverflow: "ellipsis" }}>
                  {selectedMat.categoryName || "Без кат."} · {nodeEdges.length} связ.
                </div>
              </div>
              <button
                className="btn sm"
                type="button"
                onClick={() => onAskAboutFile(selectedMat.name)}
                title="Спросить AI о материале"
              >
                <Sparkles size={13} color="var(--accent)" />
              </button>
              <button
                className="btn sm primary"
                type="button"
                onClick={() => setMobileInspectorOpen(true)}
              >
                Открыть
                <ChevronRight size={14} />
              </button>
            </div>
          )}
        </section>

        {/* Right Desktop Inspector Pane */}
        {inspectorOpen && (
          <aside className="pane-col kb-inspector-pane desktop-only-flex">
            {renderInspectorContent()}
          </aside>
        )}
      </div>

      {/* Mobile / Tablet Inspector Bottom Sheet */}
      {mobileInspectorOpen && selectedMat && (
        <div
          className="modal-backdrop mobile-only-grid"
          onClick={() => setMobileInspectorOpen(false)}
        >
          <div className="modal-card" onClick={(e) => e.stopPropagation()}>
            <div className="sheet-handle" />
            <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center" }}>
              <strong style={{ fontSize: 14, color: "var(--muted)" }}>Инспектор материала</strong>
              <button
                className="btn sm"
                type="button"
                onClick={() => setMobileInspectorOpen(false)}
              >
                Закрыть
              </button>
            </div>
            <div className="inspector-sheet-body">{renderInspectorContent()}</div>
          </div>
        </div>
      )}

      {editorMode !== "closed" && (
        <MaterialEditorModal
          mode={editorMode}
          selectedMat={selectedMat}
          taxonomy={taxonomy}
          userId={userId}
          userName={userName}
          onSave={handleSaveMaterial}
          onClose={() => setEditorMode("closed")}
        />
      )}

      {taxModal && (
        <TaxonomyModal
          taxonomy={taxonomy}
          onCreateCategory={async (name) => {
            const cat = await createCategory(name);
            onReloadKB();
            onNotify("Категории", `Добавлена категория «${cat.name}»`);
            return cat.id;
          }}
          onCreateTopic={async (name, categoryId) => {
            const top = await createTopic(name, categoryId);
            onReloadKB();
            onNotify("Темы", `Добавлена тема «${top.name}»`);
          }}
          onClose={() => setTaxModal(false)}
        />
      )}

      {linkSourceId && linkTargetId && (
        <EdgeCreateModal
          sourceLabel={titleById.get(linkSourceId) || linkSourceId}
          targetLabel={titleById.get(linkTargetId) || linkTargetId}
          onCreate={(label) => handleCreateManualEdge(linkSourceId, linkTargetId, label)}
          onClose={() => {
            setLinkSourceId(null);
            setLinkTargetId(null);
          }}
        />
      )}

      {importModal && (
        <ProjectImportModal
          activeSessionId={activeSessionId}
          categories={taxonomy.categories}
          userId={userId}
          userName={userName}
          onImported={(res, focusGraph) => {
            if (focusGraph) {
              onFiltersChange({ topicId: res.topicId });
            } else {
              onReloadKB();
            }
          }}
          onNotify={onNotify}
          onClose={() => setImportModal(false)}
        />
      )}
    </div>
  );
};
