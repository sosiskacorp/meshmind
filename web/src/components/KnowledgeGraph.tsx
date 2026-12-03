import React, { useEffect, useRef, useState } from "react";
import {
  Edit3,
  FileCode2,
  FolderPlus,
  Plus,
  RefreshCw,
  RotateCcw,
  Sparkles
} from "lucide-react";
import {
  GraphData,
  GraphNode,
  KBFilterParams,
  MaterialView,
  TaxonomyResponse,
  createCategory,
  createMaterial,
  createTopic,
  syncKBWithPeers,
  updateMaterial
} from "../api";

interface Props {
  graph: GraphData;
  materials: MaterialView[];
  taxonomy: TaxonomyResponse;
  filters: KBFilterParams;
  theme: string;
  userId: string;
  userName: string;
  onFiltersChange: (next: KBFilterParams) => void;
  onReloadKB: () => void;
  onAskAboutFile: (fileName: string) => void;
  onNotify: (title: string, body: string) => void;
}

interface SimNode extends GraphNode {
  x: number;
  y: number;
  vx: number;
  vy: number;
}

export const KnowledgeGraph: React.FC<Props> = ({
  graph,
  materials,
  taxonomy,
  filters,
  theme,
  userId,
  userName,
  onFiltersChange,
  onReloadKB,
  onAskAboutFile,
  onNotify
}) => {
  const canvasRef = useRef<HTMLCanvasElement | null>(null);
  const simNodesRef = useRef<SimNode[]>([]);
  const [selectedId, setSelectedId] = useState<string | null>(null);
  const [hoverId, setHoverId] = useState<string | null>(null);
  const dragIdxRef = useRef<number>(-1);

  // Modals for Material Create/Edit and Category/Topic Create
  const [editorMode, setEditorMode] = useState<"closed" | "create" | "edit">("closed");
  const [matTitle, setMatTitle] = useState("");
  const [matContent, setMatContent] = useState("");
  const [matCatId, setMatCatId] = useState("");
  const [matTopId, setMatTopId] = useState("");
  const [matTags, setMatTags] = useState("");
  const [saving, setSaving] = useState(false);

  const [taxModal, setTaxModal] = useState(false);
  const [newCatName, setNewCatName] = useState("");
  const [newTopName, setNewTopName] = useState("");
  const [newTopCatId, setNewTopCatId] = useState("");
  const [syncing, setSyncing] = useState(false);

  useEffect(() => {
    if (materials.length === 0) {
      setSelectedId(null);
      return;
    }
    if (!selectedId || !materials.some((m) => m.id === selectedId)) {
      setSelectedId(materials[0].id);
    }
  }, [materials, selectedId]);

  const selectedMat = materials.find((m) => m.id === selectedId) || null;

  useEffect(() => {
    const canvas = canvasRef.current;
    if (!canvas) return;
    const width = canvas.clientWidth || 620;
    const height = 530;
    const dpr = window.devicePixelRatio || 1;
    canvas.width = width * dpr;
    canvas.height = height * dpr;

    const cs = getComputedStyle(document.body);
    const palette = {
      accent: cs.getPropertyValue("--accent").trim() || "#38bdf8",
      accent2: cs.getPropertyValue("--accent-2").trim() || "#818cf8",
      text: cs.getPropertyValue("--text").trim() || "#f1f5f9",
      surface: cs.getPropertyValue("--surface-solid").trim() || "#0f172a",
      nodeBg: cs.getPropertyValue("--node-bg").trim() || "#1e293b",
      nodeCodeBg: cs.getPropertyValue("--node-code-bg").trim() || "#0f766e",
      edgeColor: cs.getPropertyValue("--edge-color").trim() || "rgba(148,163,184,0.25)",
      border: cs.getPropertyValue("--border").trim() || "#475569"
    };

    const prevMap = new Map(simNodesRef.current.map((n) => [n.id, n]));
    const nCount = graph.nodes.length || 1;
    simNodesRef.current = graph.nodes.map((node, i) => {
      const prev = prevMap.get(node.id);
      if (prev) return { ...node, x: prev.x, y: prev.y, vx: prev.vx, vy: prev.vy };
      const angle = (i / nCount) * Math.PI * 2;
      const r = Math.min(width, height) * 0.28;
      return {
        ...node,
        x: width / 2 + Math.cos(angle) * r,
        y: height / 2 + Math.sin(angle) * r,
        vx: 0,
        vy: 0
      };
    });

    let rafId = 0;
    const step = () => {
      const nodes = simNodesRef.current;
      const idxMap = new Map(nodes.map((n, i) => [n.id, i]));

      for (let i = 0; i < nodes.length; i++) {
        if (i === dragIdxRef.current) continue;
        nodes[i].vx += (width / 2 - nodes[i].x) * 0.0028;
        nodes[i].vy += (height / 2 - nodes[i].y) * 0.0028;

        for (let j = i + 1; j < nodes.length; j++) {
          const dx = nodes[i].x - nodes[j].x;
          const dy = nodes[i].y - nodes[j].y;
          const distSq = Math.max(400, dx * dx + dy * dy);
          const force = 2400 / distSq;
          const dist = Math.sqrt(distSq);
          const fx = (dx / dist) * force;
          const fy = (dy / dist) * force;
          nodes[i].vx += fx;
          nodes[i].vy += fy;
          if (j !== dragIdxRef.current) {
            nodes[j].vx -= fx;
            nodes[j].vy -= fy;
          }
        }
      }

      graph.edges.forEach((edge) => {
        const si = idxMap.get(edge.source);
        const ti = idxMap.get(edge.target);
        if (si === undefined || ti === undefined) return;
        const a = nodes[si];
        const b = nodes[ti];
        const dx = b.x - a.x;
        const dy = b.y - a.y;
        const dist = Math.max(1, Math.sqrt(dx * dx + dy * dy));
        const targetDist = 175 - edge.weight * 55;
        const pull = (dist - targetDist) * 0.006 * (0.6 + edge.weight);
        const fx = (dx / dist) * pull;
        const fy = (dy / dist) * pull;
        if (si !== dragIdxRef.current) {
          a.vx += fx;
          a.vy += fy;
        }
        if (ti !== dragIdxRef.current) {
          b.vx -= fx;
          b.vy -= fy;
        }
      });

      nodes.forEach((n, i) => {
        if (i === dragIdxRef.current) return;
        n.vx *= 0.85;
        n.vy *= 0.85;
        n.x = Math.max(55, Math.min(width - 55, n.x + n.vx));
        n.y = Math.max(45, Math.min(height - 55, n.y + n.vy));
      });

      const ctx = canvas.getContext("2d");
      if (ctx) {
        ctx.save();
        ctx.scale(dpr, dpr);
        ctx.clearRect(0, 0, width, height);

        graph.edges.forEach((edge) => {
          const si = idxMap.get(edge.source);
          const ti = idxMap.get(edge.target);
          if (si === undefined || ti === undefined) return;
          const a = nodes[si];
          const b = nodes[ti];
          const active =
            hoverId === a.id || hoverId === b.id || selectedId === a.id || selectedId === b.id;

          ctx.beginPath();
          ctx.moveTo(a.x, a.y);
          ctx.lineTo(b.x, b.y);
          ctx.strokeStyle = active ? palette.accent : palette.edgeColor;
          ctx.lineWidth = active ? 2.4 : 1.2;
          ctx.stroke();

          if (active && edge.sharedTerm) {
            const mx = (a.x + b.x) / 2;
            const my = (a.y + b.y) / 2;
            ctx.fillStyle = palette.surface;
            ctx.fillRect(mx - 42, my - 10, 84, 20);
            ctx.fillStyle = palette.accent;
            ctx.font = "600 10.5px Inter, sans-serif";
            ctx.textAlign = "center";
            ctx.fillText(`${edge.sharedTerm} (${Math.round(edge.weight * 100)}%)`, mx, my + 3);
          }
        });

        nodes.forEach((n) => {
          const isSelected = n.id === selectedId;
          const isHover = n.id === hoverId;
          const r = 17 + Math.min(9, Math.sqrt(n.wordCount) * 0.55);

          ctx.beginPath();
          ctx.arc(n.x, n.y, r + (isSelected ? 5 : 0), 0, Math.PI * 2);
          if (isSelected) {
            ctx.fillStyle = "rgba(56, 189, 248, 0.22)";
            ctx.fill();
          }

          ctx.beginPath();
          ctx.arc(n.x, n.y, r, 0, Math.PI * 2);
          ctx.fillStyle = n.ext === ".go" ? palette.nodeCodeBg : palette.nodeBg;
          ctx.fill();
          ctx.lineWidth = isSelected || isHover ? 2.5 : 1.5;
          ctx.strokeStyle = isSelected ? palette.accent : isHover ? palette.accent2 : palette.border;
          ctx.stroke();

          ctx.fillStyle = palette.text;
          ctx.font = "700 10.5px Inter, sans-serif";
          ctx.textAlign = "center";
          ctx.fillText(n.ext.toUpperCase().replace(".", ""), n.x, n.y + 4);

          ctx.fillStyle = isSelected ? palette.accent : palette.text;
          ctx.font = "600 11.5px Inter, sans-serif";
          ctx.fillText(n.label, n.x, n.y + r + 15);
        });

        ctx.restore();
      }
      rafId = requestAnimationFrame(step);
    };

    rafId = requestAnimationFrame(step);
    return () => cancelAnimationFrame(rafId);
  }, [graph, hoverId, selectedId, theme]);

  const hitTest = (clientX: number, clientY: number): number => {
    const canvas = canvasRef.current;
    if (!canvas) return -1;
    const rect = canvas.getBoundingClientRect();
    const x = clientX - rect.left;
    const y = clientY - rect.top;
    return simNodesRef.current.findIndex((n) => Math.hypot(n.x - x, n.y - y) <= 26);
  };

  const toggleTagFilter = (tag: string) => {
    const current = filters.tags || [];
    const next = current.includes(tag) ? current.filter((t) => t !== tag) : [...current, tag];
    onFiltersChange({ ...filters, tags: next });
  };

  const openCreateMaterial = () => {
    const firstCat = taxonomy.categories[0]?.id || "cat-notes";
    const firstTop =
      taxonomy.topics.find((t) => t.categoryId === firstCat)?.id || taxonomy.topics[0]?.id || "";
    setMatTitle("");
    setMatContent("# Новый материал\n\n");
    setMatCatId(firstCat);
    setMatTopId(firstTop);
    setMatTags("");
    setEditorMode("create");
  };

  const openEditMaterial = () => {
    if (!selectedMat) return;
    setMatTitle(selectedMat.title);
    setMatContent(selectedMat.content);
    setMatCatId(selectedMat.categoryId);
    setMatTopId(selectedMat.topicId);
    setMatTags((selectedMat.tags || []).join(", "));
    setEditorMode("edit");
  };

  const handleSaveMaterial = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!matTitle.trim()) return;
    setSaving(true);
    const parsedTags = matTags
      .split(",")
      .map((s) => s.trim())
      .filter(Boolean);
    try {
      if (editorMode === "create") {
        const created = await createMaterial({
          title: matTitle.trim(),
          content: matContent,
          categoryId: matCatId,
          topicId: matTopId,
          tags: parsedTags,
          authorId: userId,
          authorName: userName
        });
        setSelectedId(created.id);
        onNotify("База знаний", `Материал «${created.title}» создан`);
      } else if (editorMode === "edit" && selectedMat) {
        const updated = await updateMaterial(selectedMat.id, {
          title: matTitle.trim(),
          content: matContent,
          categoryId: matCatId,
          topicId: matTopId,
          tags: parsedTags,
          editorId: userId,
          editorName: userName
        });
        setSelectedId(updated.id);
        onNotify("База знаний", `Материал «${updated.title}» обновлён`);
      }
      setEditorMode("closed");
      onReloadKB();
    } finally {
      setSaving(false);
    }
  };

  const handleCreateCategory = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!newCatName.trim()) return;
    const cat = await createCategory(newCatName.trim());
    setNewCatName("");
    setNewTopCatId(cat.id);
    onReloadKB();
    onNotify("Категории", `Добавлена категория «${cat.name}»`);
  };

  const handleCreateTopic = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!newTopName.trim()) return;
    const catId = newTopCatId || taxonomy.categories[0]?.id || "cat-notes";
    const top = await createTopic(newTopName.trim(), catId);
    setNewTopName("");
    onReloadKB();
    onNotify("Темы", `Добавлена тема «${top.name}»`);
  };

  const handleSyncP2P = async () => {
    setSyncing(true);
    try {
      const res = await syncKBWithPeers();
      onReloadKB();
      onNotify("P2P Синхронизация", `Синхронизация завершена (обновлено материалов: ${res.merged})`);
    } finally {
      setSyncing(false);
    }
  };

  const filteredTopicsForSelect = taxonomy.topics.filter(
    (t) => !filters.categoryId || t.categoryId === filters.categoryId
  );

  const editorTopics = taxonomy.topics.filter((t) => !matCatId || t.categoryId === matCatId);

  const formatDate = (iso?: string) => {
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
  };

  return (
    <div style={{ display: "flex", flexDirection: "column", gap: 14 }}>
      {/* Multi-filter KB Toolbar */}
      <div className="card kb-toolbar">
        <div className="kb-filter-row">
          <input
            className="input"
            value={filters.q || ""}
            onChange={(e) => onFiltersChange({ ...filters, q: e.target.value })}
            placeholder="Поиск по названию и содержимому..."
          />

          <select
            className="select"
            value={filters.categoryId || ""}
            onChange={(e) =>
              onFiltersChange({ ...filters, categoryId: e.target.value, topicId: "" })
            }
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

          <input
            className="input"
            type="date"
            value={filters.dateFrom || ""}
            onChange={(e) => onFiltersChange({ ...filters, dateFrom: e.target.value })}
            title="Дата создания от"
          />

          <input
            className="input"
            type="date"
            value={filters.dateTo || ""}
            onChange={(e) => onFiltersChange({ ...filters, dateTo: e.target.value })}
            title="Дата создания до"
          />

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
            <span className="mono" style={{ fontWeight: 700 }}>Теги:</span>
            {taxonomy.tags.map((tag) => {
              const active = (filters.tags || []).includes(tag);
              return (
                <button
                  key={tag}
                  type="button"
                  className={`tag-chip ${active ? "active" : ""}`}
                  onClick={() => toggleTagFilter(tag)}
                >
                  #{tag}
                </button>
              );
            })}
          </div>

          <div className="row-gap" style={{ flexWrap: "wrap" }}>
            <button className="btn sm primary" type="button" onClick={openCreateMaterial}>
              <Plus size={14} />
              Новый материал
            </button>
            <button
              className="btn sm"
              type="button"
              onClick={() => {
                setNewTopCatId(taxonomy.categories[0]?.id || "");
                setTaxModal(true);
              }}
            >
              <FolderPlus size={14} />
              Категория / Тема
            </button>
            <button className="btn sm" type="button" onClick={handleSyncP2P} disabled={syncing}>
              <RefreshCw size={13} />
              {syncing ? "Синхр..." : "Синхр. P2P"}
            </button>
          </div>
        </div>
      </div>

      {/* 3-Column: Filtered List + Filtered Canvas Graph + Material Inspector */}
      <div className="graph-layout">
        <div className="card mat-list">
          <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center", marginBottom: 4 }}>
            <strong style={{ fontSize: 13.5 }}>Материалы ({materials.length})</strong>
          </div>
          {materials.map((m) => (
            <button
              key={m.id}
              type="button"
              className={`mat-item ${m.id === selectedId ? "active" : ""}`}
              onClick={() => setSelectedId(m.id)}
            >
              <div style={{ fontWeight: 700, fontSize: 13 }}>{m.title || m.name}</div>
              <div className="mono">
                {m.categoryName || "Без кат."} · {m.topicName || "—"}
              </div>
              <div className="mono">Автор: {m.authorName}</div>
            </button>
          ))}
          {materials.length === 0 && (
            <div style={{ color: "var(--muted)", fontSize: 12.5 }}>
              Нет материалов по выбранным фильтрам.
            </div>
          )}
        </div>

        <div className="graph-canvas-wrap">
          <canvas
            ref={canvasRef}
            onMouseDown={(e) => {
              const idx = hitTest(e.clientX, e.clientY);
              if (idx >= 0) {
                dragIdxRef.current = idx;
                setSelectedId(simNodesRef.current[idx].id);
              }
            }}
            onMouseMove={(e) => {
              const canvas = canvasRef.current;
              if (!canvas) return;
              if (dragIdxRef.current >= 0) {
                const rect = canvas.getBoundingClientRect();
                simNodesRef.current[dragIdxRef.current].x = e.clientX - rect.left;
                simNodesRef.current[dragIdxRef.current].y = e.clientY - rect.top;
                return;
              }
              const idx = hitTest(e.clientX, e.clientY);
              setHoverId(idx >= 0 ? simNodesRef.current[idx].id : null);
            }}
            onMouseUp={() => {
              dragIdxRef.current = -1;
            }}
            onMouseLeave={() => {
              dragIdxRef.current = -1;
              setHoverId(null);
            }}
          />
          <div className="graph-legend">
            Узлов на графе: {graph.nodes.length} · Связей: {graph.edges.length} · Фильтры синхронизированы с графом
          </div>
        </div>

        <div className="card doc-drawer">
          {selectedMat ? (
            <>
              <div style={{ display: "flex", justifyContent: "space-between", alignItems: "flex-start", gap: 8 }}>
                <div style={{ minWidth: 0 }}>
                  <div style={{ display: "flex", alignItems: "center", gap: 6, fontWeight: 800, fontSize: 15 }}>
                    <FileCode2 size={16} color="var(--accent)" />
                    <span style={{ overflow: "hidden", textOverflow: "ellipsis" }}>{selectedMat.title}</span>
                  </div>
                  <div className="mono">{selectedMat.relPath} · {selectedMat.wordCount} слов</div>
                </div>
                <div className="row-gap">
                  <button className="btn sm" type="button" onClick={openEditMaterial} title="Редактировать материал">
                    <Edit3 size={13} />
                  </button>
                  <button
                    className="btn sm primary"
                    type="button"
                    onClick={() => onAskAboutFile(selectedMat.name)}
                  >
                    <Sparkles size={13} />
                    AI
                  </button>
                </div>
              </div>

              <div className="tags-row">
                <span className="tag">{selectedMat.categoryName || "Категория"}</span>
                <span className="tag">{selectedMat.topicName || "Тема"}</span>
                {(selectedMat.tags || []).map((t) => (
                  <span className="tag-chip" key={t}>
                    #{t}
                  </span>
                ))}
              </div>

              <div className="meta-grid">
                <div>
                  <strong>Автор:</strong> {selectedMat.authorName} ({selectedMat.authorId}) · {formatDate(selectedMat.createdAt)}
                </div>
                <div>
                  <strong>Редактор:</strong> {selectedMat.lastEditorName} · {formatDate(selectedMat.updatedAt)}
                </div>
              </div>

              <pre className="doc-preview">{selectedMat.content}</pre>
            </>
          ) : (
            <div style={{ color: "var(--muted)", fontSize: 13 }}>Выберите материал из списка или на графе.</div>
          )}
        </div>
      </div>

      {/* Create / Edit Material Modal */}
      {editorMode !== "closed" && (
        <div className="modal-backdrop" onClick={() => setEditorMode("closed")}>
          <form className="modal-card" onClick={(e) => e.stopPropagation()} onSubmit={handleSaveMaterial}>
            <h3 style={{ margin: 0 }}>
              {editorMode === "create" ? "Создать материал в базе знаний" : "Редактировать материал"}
            </h3>
            <div className="mono">
              {editorMode === "create"
                ? `Автор: ${userName} (${userId}) — дата и авторство фиксируются автоматически`
                : `Автор: ${selectedMat?.authorName} (сохраняется) · Редактор: ${userName}`}
            </div>

            <input
              className="input"
              required
              value={matTitle}
              onChange={(e) => setMatTitle(e.target.value)}
              placeholder="Название материала"
            />

            <div className="row-gap">
              <select
                className="select"
                value={matCatId}
                onChange={(e) => {
                  const nextCat = e.target.value;
                  setMatCatId(nextCat);
                  const firstTopic = taxonomy.topics.find((t) => t.categoryId === nextCat);
                  if (firstTopic) setMatTopId(firstTopic.id);
                }}
              >
                {taxonomy.categories.map((c) => (
                  <option key={c.id} value={c.id}>
                    {c.name}
                  </option>
                ))}
              </select>

              <select className="select" value={matTopId} onChange={(e) => setMatTopId(e.target.value)}>
                {editorTopics.map((t) => (
                  <option key={t.id} value={t.id}>
                    {t.name}
                  </option>
                ))}
              </select>
            </div>

            <input
              className="input"
              value={matTags}
              onChange={(e) => setMatTags(e.target.value)}
              placeholder="Теги через запятую (например: go, p2p, security)"
            />

            <textarea
              className="textarea"
              value={matContent}
              onChange={(e) => setMatContent(e.target.value)}
              placeholder="Текст материала в Markdown..."
            />

            <div className="row-gap" style={{ justifyContent: "flex-end" }}>
              <button className="btn" type="button" onClick={() => setEditorMode("closed")}>
                Отмена
              </button>
              <button className="btn primary" type="submit" disabled={saving}>
                {saving ? "Сохранение..." : "Сохранить и синхронизировать"}
              </button>
            </div>
          </form>
        </div>
      )}

      {/* Create Category / Topic Modal */}
      {taxModal && (
        <div className="modal-backdrop" onClick={() => setTaxModal(false)}>
          <div className="modal-card" onClick={(e) => e.stopPropagation()}>
            <h3 style={{ margin: 0 }}>Управление категориями и темами</h3>

            <form className="row-gap" onSubmit={handleCreateCategory}>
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

            <form style={{ display: "flex", flexDirection: "column", gap: 8 }} onSubmit={handleCreateTopic}>
              <select
                className="select"
                value={newTopCatId}
                onChange={(e) => setNewTopCatId(e.target.value)}
              >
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
              <button className="btn" type="button" onClick={() => setTaxModal(false)}>
                Готово
              </button>
            </div>
          </div>
        </div>
      )}
    </div>
  );
};
