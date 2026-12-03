export interface ModelStatus {
  busy: boolean;
  requestId?: string;
  model?: string;
  activeUser?: string;
  sourceNode?: string;
  startedAt?: string;
  queueLength: number;
  queueUsers?: string[];
}

export interface TunnelStatus {
  active: boolean;
  state: "idle" | "downloading" | "starting" | "active" | "error";
  progressPct: number;
  provider: string;
  publicUrl: string;
  vpnUrl?: string;
  cloudflaredInstalled: boolean;
  error?: string;
}

export interface LoadedModelInfo {
  name: string;
  sizeBytes: number;
  sizeVramBytes: number;
  expiresAt: string;
}

export interface ModelMeta {
  name: string;
  sizeBytes: number;
  sizeGb: number;
  loaded: boolean;
}

export interface ModelRuntime {
  activePeerId: string;
  activeModel: string;
  profile: "eco" | "balanced" | "max" | string;
  switching: boolean;
  switchMessage?: string;
  switchedBy?: string;
  loadedModels: LoadedModelInfo[];
  totalVramBytes: number;
  availableModels: ModelMeta[];
}

export interface ConnectInfo {
  lanUrl: string;
  vpnUrl?: string;
  publicUrl: string;
  bestUrl: string;
  inviteCode: string;
  inviteLink: string;
  tunnel: TunnelStatus;
}

export interface Peer {
  id: string;
  name: string;
  ip: string;
  port: number;
  baseUrl?: string;
  connectionMode?: string;
  publicKey: string;
  fingerprint: string;
  hasOllama: boolean;
  models: string[];
  modelStatus?: ModelStatus;
  lastSeen: string;
  manual: boolean;
}

export interface StatusResponse {
  node: Peer;
  lanUrl: string;
  docCount: number;
  chunkCount: number;
  peerCount: number;
  fileCount: number;
  modelStatus: ModelStatus;
  modelRuntime?: ModelRuntime;
  connectInfo?: ConnectInfo;
  tunnel: TunnelStatus;
}

export interface Category {
  id: string;
  name: string;
  color: string;
  createdAt: string;
}

export interface Topic {
  id: string;
  name: string;
  categoryId: string;
  createdAt: string;
}

export interface AuthorSummary {
  id: string;
  name: string;
}

export interface TaxonomyResponse {
  categories: Category[];
  topics: Topic[];
  authors: AuthorSummary[];
  tags: string[];
}

export interface MaterialView {
  id: string;
  title: string;
  name: string;
  relPath: string;
  ext: string;
  content: string;
  hash: string;
  wordCount: number;
  authorId: string;
  authorName: string;
  createdAt: string;
  lastEditorId: string;
  lastEditorName: string;
  updatedAt: string;
  categoryId: string;
  categoryName: string;
  topicId: string;
  topicName: string;
  tags: string[];
}

export interface KBFilterParams {
  q?: string;
  categoryId?: string;
  topicId?: string;
  authorId?: string;
  tags?: string[];
  dateFrom?: string;
  dateTo?: string;
}

export interface GraphNode {
  id: string;
  label: string;
  relPath: string;
  ext: string;
  wordCount: number;
  tags: string[];
}

export interface GraphEdge {
  id?: string;
  source: string;
  target: string;
  weight: number;
  sharedTerm?: string;
  label?: string;
  manual?: boolean;
}

export interface CustomEdge {
  id: string;
  source: string;
  target: string;
  label: string;
  creator: string;
  createdAt: string;
  updatedAt: string;
}

export interface GraphData {
  nodes: GraphNode[];
  edges: GraphEdge[];
}

export interface SearchHit {
  chunk: {
    id: string;
    docId: string;
    docName: string;
    relPath: string;
    startLine: number;
    endLine: number;
    text: string;
  };
  score: number;
  bm25Score: number;
  vectorScore: number;
}

export interface Citation {
  docId: string;
  docName: string;
  relPath: string;
  startLine: number;
  endLine: number;
  score: number;
  snippet: string;
}

export interface AITurn {
  id: string;
  requestId: string;
  askedBy: string;
  askedById: string;
  question: string;
  answer: string;
  provider: string;
  model: string;
  encrypted: boolean;
  cancelled: boolean;
  citations?: Citation[];
  createdAt: string;
  streaming?: boolean;
}

export interface AskResponse {
  requestId: string;
  answer: string;
  provider: string;
  model: string;
  encrypted: boolean;
  cancelled: boolean;
  citations: Citation[];
}

export interface VaultFile {
  id: string;
  name: string;
  size: number;
  sha256: string;
  uploadedBy: string;
  uploadedAt: string;
}

export interface ChatMessage {
  id: string;
  sender: string;
  senderId?: string;
  text: string;
  encrypted: boolean;
  createdAt: string;
}

function buildFilterQS(f?: KBFilterParams): string {
  if (!f) return "";
  const p = new URLSearchParams();
  if (f.q?.trim()) p.set("q", f.q.trim());
  if (f.categoryId) p.set("categoryId", f.categoryId);
  if (f.topicId) p.set("topicId", f.topicId);
  if (f.authorId) p.set("authorId", f.authorId);
  if (f.tags && f.tags.length > 0) p.set("tags", f.tags.join(","));
  if (f.dateFrom) p.set("dateFrom", f.dateFrom);
  if (f.dateTo) p.set("dateTo", f.dateTo);
  const s = p.toString();
  return s ? `?${s}` : "";
}

export async function getStatus(): Promise<StatusResponse> {
  const r = await fetch("/api/status");
  if (!r.ok) throw new Error("Failed to load status");
  return r.json();
}

export async function getGraph(filters?: KBFilterParams): Promise<GraphData> {
  const r = await fetch(`/api/graph${buildFilterQS(filters)}`);
  if (!r.ok) throw new Error("Failed to load graph");
  return r.json();
}

export async function getTaxonomy(): Promise<TaxonomyResponse> {
  const r = await fetch("/api/kb/taxonomy");
  if (!r.ok) throw new Error("Failed to load taxonomy");
  return r.json();
}

export async function getMaterials(filters?: KBFilterParams): Promise<MaterialView[]> {
  const r = await fetch(`/api/kb/materials${buildFilterQS(filters)}`);
  if (!r.ok) return [];
  return r.json();
}

export async function createCategory(name: string, color = "#38bdf8"): Promise<Category> {
  const r = await fetch("/api/kb/categories", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ name, color })
  });
  if (!r.ok) throw new Error(await r.text());
  return r.json();
}

export async function createTopic(name: string, categoryId: string): Promise<Topic> {
  const r = await fetch("/api/kb/topics", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ name, categoryId })
  });
  if (!r.ok) throw new Error(await r.text());
  return r.json();
}

export async function createMaterial(payload: {
  title: string;
  content: string;
  categoryId: string;
  topicId: string;
  tags: string[];
  authorId: string;
  authorName: string;
}): Promise<MaterialView> {
  const r = await fetch("/api/kb/materials", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(payload)
  });
  if (!r.ok) throw new Error(await r.text());
  return r.json();
}

export async function updateMaterial(
  id: string,
  payload: {
    title: string;
    content: string;
    categoryId: string;
    topicId: string;
    tags: string[];
    editorId: string;
    editorName: string;
  }
): Promise<MaterialView> {
  const r = await fetch(`/api/kb/materials/${encodeURIComponent(id)}`, {
    method: "PUT",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(payload)
  });
  if (!r.ok) throw new Error(await r.text());
  return r.json();
}

export async function deleteMaterial(id: string): Promise<{ deleted: boolean }> {
  const r = await fetch(`/api/kb/materials/${encodeURIComponent(id)}`, {
    method: "DELETE"
  });
  if (!r.ok) throw new Error(await r.text());
  return r.json();
}

export async function createEdge(
  source: string,
  target: string,
  label: string,
  creator: string
): Promise<CustomEdge> {
  const r = await fetch("/api/kb/edges", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ source, target, label, creator })
  });
  if (!r.ok) throw new Error(await r.text());
  return r.json();
}

export async function updateEdge(id: string, label: string): Promise<CustomEdge> {
  const r = await fetch(`/api/kb/edges/${encodeURIComponent(id)}`, {
    method: "PUT",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ label })
  });
  if (!r.ok) throw new Error(await r.text());
  return r.json();
}

export async function deleteEdge(
  id?: string,
  source?: string,
  target?: string
): Promise<{ deleted: boolean }> {
  const p = new URLSearchParams();
  if (source) p.set("source", source);
  if (target) p.set("target", target);
  const qs = p.toString() ? `?${p.toString()}` : "";
  const url = id ? `/api/kb/edges/${encodeURIComponent(id)}${qs}` : `/api/kb/edges${qs}`;
  const r = await fetch(url, { method: "DELETE" });
  if (!r.ok) throw new Error(await r.text());
  return r.json();
}

export async function syncKBWithPeers(): Promise<{ merged: number }> {
  const r = await fetch("/api/sync/pull", { method: "POST" });
  if (!r.ok) return { merged: 0 };
  return r.json();
}

export async function searchHybrid(q: string): Promise<SearchHit[]> {
  const r = await fetch(`/api/search?q=${encodeURIComponent(q)}`);
  if (!r.ok) return [];
  return r.json();
}

export async function getAIModels(): Promise<{
  available: boolean;
  models: string[];
  peers: Peer[];
  modelStatus: ModelStatus;
}> {
  const r = await fetch("/api/ai/models");
  if (!r.ok) return { available: false, models: [], peers: [], modelStatus: { busy: false, queueLength: 0 } };
  return r.json();
}

export async function getAIHistory(): Promise<AITurn[]> {
  const r = await fetch("/api/ai/history");
  if (!r.ok) return [];
  return r.json();
}

export async function askRAG(
  question: string,
  model: string,
  peerId: string,
  userName: string,
  userId: string,
  requestId: string
): Promise<AskResponse> {
  const r = await fetch("/api/ai/ask", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ question, model, peerId, userName, userId, requestId })
  });
  if (!r.ok) throw new Error("AI request failed");
  return r.json();
}

export async function cancelAIRequest(requestId: string): Promise<{ cancelled: boolean }> {
  const r = await fetch("/api/ai/cancel", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ requestId })
  });
  if (!r.ok) return { cancelled: false };
  return r.json();
}

export async function importBackupDB(jsonText: string): Promise<{ ok: boolean; documents: number }> {
  const r = await fetch("/api/import/db", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: jsonText
  });
  if (!r.ok) throw new Error(await r.text());
  return r.json();
}

export async function getPeers(): Promise<{ self: Peer; peers: Peer[] }> {
  const r = await fetch("/api/peers");
  return r.json();
}

export async function connectPeer(address: string): Promise<Peer> {
  const r = await fetch("/api/peers/connect", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ address })
  });
  if (!r.ok) throw new Error(await r.text());
  return r.json();
}

export async function startTunnel(autoDownload = true): Promise<TunnelStatus> {
  const r = await fetch("/api/tunnel/start", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ autoDownload })
  });
  return r.json();
}

export async function getConnectInfo(): Promise<ConnectInfo> {
  const r = await fetch("/api/connect/info");
  if (!r.ok) throw new Error("Failed to load connect info");
  return r.json();
}

export async function getAIRuntime(): Promise<ModelRuntime> {
  const r = await fetch("/api/ai/runtime");
  if (!r.ok) {
    return {
      activePeerId: "local",
      activeModel: "",
      profile: "balanced",
      switching: false,
      loadedModels: [],
      totalVramBytes: 0,
      availableModels: []
    };
  }
  return r.json();
}

export async function switchAIModel(
  peerId: string,
  model: string,
  profile: string,
  switchedBy: string
): Promise<ModelRuntime> {
  const r = await fetch("/api/ai/switch", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ peerId, model, profile, switchedBy })
  });
  if (!r.ok) throw new Error(await r.text());
  return r.json();
}

export async function unloadAIModels(): Promise<ModelRuntime> {
  const r = await fetch("/api/ai/unload", { method: "POST" });
  if (!r.ok) throw new Error(await r.text());
  return r.json();
}

export async function stopTunnel(): Promise<TunnelStatus> {
  const r = await fetch("/api/tunnel/stop", { method: "POST" });
  return r.json();
}

export async function setCustomTunnelUrl(url: string): Promise<TunnelStatus> {
  const r = await fetch("/api/tunnel/custom", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ url })
  });
  return r.json();
}

export async function getFiles(): Promise<VaultFile[]> {
  const r = await fetch("/api/files");
  return r.json();
}

export async function uploadFile(file: File, uploader: string): Promise<VaultFile> {
  const fd = new FormData();
  fd.append("file", file);
  fd.append("uploader", uploader);
  const r = await fetch("/api/files/upload", { method: "POST", body: fd });
  if (!r.ok) throw new Error(await r.text());
  return r.json();
}

export async function getChatHistory(): Promise<ChatMessage[]> {
  const r = await fetch("/api/chat");
  return r.json();
}
