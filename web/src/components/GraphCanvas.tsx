import React, { useEffect, useRef, useState } from "react";
import { GraphData, GraphNode } from "../api";

interface SimNode extends GraphNode {
  x: number;
  y: number;
  vx: number;
  vy: number;
}

interface Props {
  graph: GraphData;
  selectedId: string | null;
  theme: string;
  linkMode: boolean;
  linkSourceId: string | null;
  onSelectNode: (id: string) => void;
  onPickLinkNode: (id: string) => void;
  onDoubleClickEmpty: () => void;
}

interface NodeFileStyle {
  key: string;
  label: string;
  fill: string;
  stroke: string;
  text: string;
}

function getFileTypeStyle(ext?: string): NodeFileStyle {
  const e = (ext || "").toLowerCase();
  if (e === ".md" || e === ".markdown" || e === ".txt" || e === ".rst" || e === "") {
    return { key: "doc", label: "MD / Текст", fill: "#1d4ed8", stroke: "#60a5fa", text: "#eff6ff" };
  }
  if (e === ".go") {
    return { key: "go", label: "Go", fill: "#0e7490", stroke: "#22d3ee", text: "#ecfeff" };
  }
  if (e === ".ts" || e === ".tsx") {
    return { key: "ts", label: "TypeScript", fill: "#4338ca", stroke: "#818cf8", text: "#eef2ff" };
  }
  if (e === ".js" || e === ".jsx" || e === ".mjs" || e === ".cjs") {
    return { key: "js", label: "JavaScript", fill: "#b45309", stroke: "#fbbf24", text: "#fffbeb" };
  }
  if (e === ".py") {
    return { key: "py", label: "Python", fill: "#047857", stroke: "#34d399", text: "#ecfdf5" };
  }
  if (e === ".cs" || e === ".java" || e === ".kt" || e === ".swift" || e === ".dart") {
    return { key: "oop", label: "C# / JVM / Swift", fill: "#7e22ce", stroke: "#c084fc", text: "#faf5ff" };
  }
  if (e === ".rs" || e === ".c" || e === ".h" || e === ".cpp" || e === ".hpp" || e === ".cc") {
    return { key: "sys", label: "C / C++ / Rust", fill: "#c2410c", stroke: "#fb923c", text: "#fff7ed" };
  }
  if (e === ".json" || e === ".yaml" || e === ".yml" || e === ".toml" || e === ".sql" || e === ".xml" || e === ".ini") {
    return { key: "cfg", label: "Конфиг / SQL", fill: "#be185d", stroke: "#f472b6", text: "#fdf2f8" };
  }
  if (e === ".html" || e === ".htm" || e === ".css" || e === ".scss" || e === ".vue" || e === ".svelte") {
    return { key: "web", label: "Web / UI", fill: "#0f766e", stroke: "#2dd4bf", text: "#f0fdfa" };
  }
  return { key: "other", label: "Другое", fill: "#475569", stroke: "#94a3b8", text: "#f8fafc" };
}

export const GraphCanvas: React.FC<Props> = ({
  graph,
  selectedId,
  theme,
  linkMode,
  linkSourceId,
  onSelectNode,
  onPickLinkNode,
  onDoubleClickEmpty
}) => {
  const canvasRef = useRef<HTMLCanvasElement | null>(null);
  const simNodesRef = useRef<SimNode[]>([]);
  const dragIdxRef = useRef<number>(-1);
  const [hoverId, setHoverId] = useState<string | null>(null);
  const [canvasSize, setCanvasSize] = useState({ width: 620, height: 530 });

  useEffect(() => {
    const canvas = canvasRef.current;
    if (!canvas) return;
    const syncSize = () => {
      const w = canvas.clientWidth || 620;
      const h = canvas.clientHeight || 530;
      setCanvasSize((prev) => (prev.width === w && prev.height === h ? prev : { width: w, height: h }));
    };
    syncSize();
    if (typeof ResizeObserver !== "undefined") {
      const ro = new ResizeObserver(syncSize);
      ro.observe(canvas);
      return () => ro.disconnect();
    }
    window.addEventListener("resize", syncSize);
    return () => window.removeEventListener("resize", syncSize);
  }, []);

  useEffect(() => {
    const canvas = canvasRef.current;
    if (!canvas) return;
    const { width, height } = canvasSize;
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
          ctx.setLineDash(edge.manual ? [] : [4, 4]);
          ctx.moveTo(a.x, a.y);
          ctx.lineTo(b.x, b.y);
          ctx.strokeStyle = edge.manual
            ? active
              ? palette.accent
              : palette.accent2
            : active
              ? palette.accent
              : palette.edgeColor;
          ctx.lineWidth = edge.manual ? (active ? 3 : 2.1) : active ? 2.2 : 1.1;
          ctx.stroke();
          ctx.setLineDash([]);

          if (edge.manual) {
            const dx = b.x - a.x;
            const dy = b.y - a.y;
            const dist = Math.max(1, Math.hypot(dx, dy));
            const targetR = 17 + Math.min(9, Math.sqrt(b.wordCount) * 0.55) + 4;
            const ax = b.x - (dx / dist) * targetR;
            const ay = b.y - (dy / dist) * targetR;
            const ang = Math.atan2(dy, dx);
            ctx.beginPath();
            ctx.moveTo(ax, ay);
            ctx.lineTo(ax - 9 * Math.cos(ang - 0.42), ay - 9 * Math.sin(ang - 0.42));
            ctx.lineTo(ax - 9 * Math.cos(ang + 0.42), ay - 9 * Math.sin(ang + 0.42));
            ctx.closePath();
            ctx.fillStyle = active ? palette.accent : palette.accent2;
            ctx.fill();
          }

          const badgeText = edge.manual
            ? edge.label || "связь"
            : active && edge.sharedTerm
              ? `${edge.sharedTerm} (${Math.round(edge.weight * 100)}%)`
              : "";

          if (badgeText) {
            const mx = (a.x + b.x) / 2;
            const my = (a.y + b.y) / 2;
            ctx.font = "600 10.5px Inter, sans-serif";
            const tw = Math.min(130, ctx.measureText(badgeText).width + 14);
            ctx.fillStyle = palette.surface;
            ctx.fillRect(mx - tw / 2, my - 10, tw, 20);
            if (edge.manual) {
              ctx.strokeStyle = palette.accent2;
              ctx.lineWidth = 1;
              ctx.strokeRect(mx - tw / 2, my - 10, tw, 20);
            }
            ctx.fillStyle = edge.manual ? palette.accent2 : palette.accent;
            ctx.textAlign = "center";
            ctx.fillText(badgeText, mx, my + 3);
          }
        });

        nodes.forEach((n) => {
          const isSelected = n.id === selectedId;
          const isHover = n.id === hoverId;
          const isLinkSource = linkMode && n.id === linkSourceId;
          const r = 17 + Math.min(9, Math.sqrt(n.wordCount) * 0.55);
          const fStyle = getFileTypeStyle(n.ext);

          ctx.beginPath();
          ctx.arc(n.x, n.y, r + (isSelected || isLinkSource ? 6 : 2), 0, Math.PI * 2);
          if (isLinkSource) {
            ctx.fillStyle = "rgba(168, 85, 247, 0.32)";
            ctx.fill();
          } else if (isSelected) {
            ctx.fillStyle = `${fStyle.stroke}44`;
            ctx.fill();
          } else {
            ctx.fillStyle = `${fStyle.stroke}1f`;
            ctx.fill();
          }

          ctx.beginPath();
          ctx.arc(n.x, n.y, r, 0, Math.PI * 2);
          ctx.fillStyle = fStyle.fill;
          ctx.fill();
          ctx.lineWidth = isSelected || isHover || isLinkSource ? 2.8 : 1.7;
          ctx.strokeStyle = isLinkSource
            ? palette.accent2
            : isSelected
              ? "#ffffff"
              : isHover
                ? palette.accent2
                : fStyle.stroke;
          ctx.stroke();

          ctx.fillStyle = fStyle.text;
          ctx.font = "700 10px Inter, sans-serif";
          ctx.textAlign = "center";
          ctx.fillText((n.ext || ".md").toUpperCase().replace(".", ""), n.x, n.y + 4);

          ctx.fillStyle = isSelected ? fStyle.stroke : palette.text;
          ctx.font = "600 11.5px Inter, sans-serif";
          ctx.fillText(n.label, n.x, n.y + r + 15);
        });

        ctx.restore();
      }
      rafId = requestAnimationFrame(step);
    };

    rafId = requestAnimationFrame(step);
    return () => cancelAnimationFrame(rafId);
  }, [graph, hoverId, selectedId, theme, linkMode, linkSourceId, canvasSize]);

  const hitTest = (clientX: number, clientY: number): number => {
    const canvas = canvasRef.current;
    if (!canvas) return -1;
    const rect = canvas.getBoundingClientRect();
    const x = clientX - rect.left;
    const y = clientY - rect.top;
    return simNodesRef.current.findIndex((n) => Math.hypot(n.x - x, n.y - y) <= 28);
  };

  const legendTypes = Array.from(
    new Map(
      graph.nodes.map((n) => {
        const s = getFileTypeStyle(n.ext);
        return [s.key, s];
      })
    ).values()
  );

  return (
    <div className="graph-canvas-wrap">
      <canvas
        ref={canvasRef}
        style={{ cursor: linkMode ? "crosshair" : "grab", touchAction: "none" }}
        onPointerDown={(e) => {
          const idx = hitTest(e.clientX, e.clientY);
          if (idx < 0) return;
          const clickedId = simNodesRef.current[idx].id;
          if (linkMode) {
            onPickLinkNode(clickedId);
            return;
          }
          dragIdxRef.current = idx;
          try {
            e.currentTarget.setPointerCapture(e.pointerId);
          } catch {
            // ignore synthetic pointer events in tests
          }
          onSelectNode(clickedId);
        }}
        onDoubleClick={(e) => {
          if (hitTest(e.clientX, e.clientY) < 0) onDoubleClickEmpty();
        }}
        onPointerMove={(e) => {
          const canvas = canvasRef.current;
          if (!canvas) return;
          if (dragIdxRef.current >= 0) {
            const rect = canvas.getBoundingClientRect();
            simNodesRef.current[dragIdxRef.current].x = e.clientX - rect.left;
            simNodesRef.current[dragIdxRef.current].y = e.clientY - rect.top;
            return;
          }
          if (e.pointerType !== "touch") {
            const idx = hitTest(e.clientX, e.clientY);
            setHoverId(idx >= 0 ? simNodesRef.current[idx].id : null);
          }
        }}
        onPointerUp={() => {
          dragIdxRef.current = -1;
        }}
        onPointerCancel={() => {
          dragIdxRef.current = -1;
        }}
        onPointerLeave={() => {
          if (dragIdxRef.current < 0) setHoverId(null);
        }}
      />
      <div className="graph-legend">
        <span>Узлов: {graph.nodes.length} · Связей: {graph.edges.length}</span>
        {legendTypes.map((lt) => (
          <span key={lt.key} className="graph-legend-item">
            <span className="graph-legend-dot" style={{ background: lt.stroke }} />
            {lt.label}
          </span>
        ))}
        <span className="desktop-only" style={{ opacity: 0.78 }}>· Двойной клик — новый узел</span>
      </div>
    </div>
  );
};
