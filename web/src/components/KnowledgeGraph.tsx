import React, { useEffect, useRef, useState } from "react";
import { FileCode2, Sparkles } from "lucide-react";
import { DocumentDetail, GraphData, GraphNode, getDocument } from "../api";

interface Props {
  graph: GraphData;
  theme: string;
  onAskAboutFile: (fileName: string) => void;
}

interface SimNode extends GraphNode {
  x: number;
  y: number;
  vx: number;
  vy: number;
}

export const KnowledgeGraph: React.FC<Props> = ({ graph, theme, onAskAboutFile }) => {
  const canvasRef = useRef<HTMLCanvasElement | null>(null);
  const simNodesRef = useRef<SimNode[]>([]);
  const [selectedId, setSelectedId] = useState<string | null>(null);
  const [hoverId, setHoverId] = useState<string | null>(null);
  const [docDetail, setDocDetail] = useState<DocumentDetail | null>(null);
  const dragIdxRef = useRef<number>(-1);

  useEffect(() => {
    if (graph.nodes.length > 0 && !selectedId) {
      setSelectedId(graph.nodes[0].id);
    }
  }, [graph.nodes, selectedId]);

  useEffect(() => {
    if (!selectedId) return;
    getDocument(selectedId).then(setDocDetail).catch(() => {});
  }, [selectedId]);

  useEffect(() => {
    const canvas = canvasRef.current;
    if (!canvas) return;
    const width = canvas.clientWidth || 760;
    const height = 540;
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
          const force = 2600 / distSq;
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
        const targetDist = 185 - edge.weight * 60;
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
        n.x = Math.max(60, Math.min(width - 60, n.x + n.vx));
        n.y = Math.max(50, Math.min(height - 55, n.y + n.vy));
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
            ctx.fillRect(mx - 44, my - 10, 88, 20);
            ctx.fillStyle = palette.accent;
            ctx.font = "600 10.5px Inter, sans-serif";
            ctx.textAlign = "center";
            ctx.fillText(`${edge.sharedTerm} (${Math.round(edge.weight * 100)}%)`, mx, my + 3);
          }
        });

        nodes.forEach((n) => {
          const isSelected = n.id === selectedId;
          const isHover = n.id === hoverId;
          const r = 18 + Math.min(10, Math.sqrt(n.wordCount) * 0.6);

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
          ctx.lineWidth = isSelected || isHover ? 2.6 : 1.5;
          ctx.strokeStyle = isSelected ? palette.accent : isHover ? palette.accent2 : palette.border;
          ctx.stroke();

          ctx.fillStyle = palette.text;
          ctx.font = "700 11px Inter, sans-serif";
          ctx.textAlign = "center";
          ctx.fillText(n.ext.toUpperCase().replace(".", ""), n.x, n.y + 4);

          ctx.fillStyle = isSelected ? palette.accent : palette.text;
          ctx.font = "600 12px Inter, sans-serif";
          ctx.fillText(n.label, n.x, n.y + r + 16);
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
    return simNodesRef.current.findIndex((n) => Math.hypot(n.x - x, n.y - y) <= 28);
  };

  return (
    <div className="graph-layout">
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
          Узлов: {graph.nodes.length} · Связей: {graph.edges.length} · Перетаскивайте узлы мышью
        </div>
      </div>

      <div className="card doc-drawer">
        {docDetail ? (
          <>
            <div style={{ display: "flex", justifyContent: "space-between", alignItems: "flex-start", gap: 8 }}>
              <div>
                <div style={{ display: "flex", alignItems: "center", gap: 6, fontWeight: 800, fontSize: 15 }}>
                  <FileCode2 size={16} color="var(--accent)" />
                  {docDetail.name}
                </div>
                <div className="mono">{docDetail.relPath} · {docDetail.wordCount} слов · sha256:{docDetail.hash}</div>
              </div>
              <button
                className="btn sm primary"
                type="button"
                onClick={() => onAskAboutFile(docDetail.name)}
              >
                <Sparkles size={13} />
                Спросить AI
              </button>
            </div>
            <div className="tags-row">
              {graph.nodes
                .find((n) => n.id === docDetail.id)
                ?.tags.map((t) => (
                  <span className="tag" key={t}>
                    #{t}
                  </span>
                ))}
            </div>
            <pre className="doc-preview">{docDetail.content}</pre>
          </>
        ) : (
          <div style={{ color: "var(--muted)", fontSize: 13 }}>Выберите узел на графе для просмотра содержимого.</div>
        )}
      </div>
    </div>
  );
};
