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
  onlineCount?: number;
  sessionCount?: number;
  modelStatus: ModelStatus;
  modelRuntime?: ModelRuntime;
  connectInfo?: ConnectInfo;
  tunnel: TunnelStatus;
}

export interface WorkspaceSession {
  id: string;
  name: string;
  description?: string;
  hasPin: boolean;
  unlocked: boolean;
  canManage?: boolean;
  ownerId?: string;
  createdBy: string;
  createdAt: string;
  updatedAt: string;
  chatCount: number;
  aiCount: number;
  onlineCount: number;
}

export interface ClientSession {
  clientId: string;
  userId: string;
  nickname: string;
  device: string;
  sessionId: string;
  online: boolean;
  connectedAt: string;
  lastSeen: string;
}

export interface SessionsResponse {
  sessions: WorkspaceSession[];
  clients: ClientSession[];
  onlineCount: number;
  isHost?: boolean;
}

export interface JoinSessionResponse {
  token: string;
  clientId: string;
  session: WorkspaceSession;
  client: ClientSession;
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
  sessionId?: string;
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
  sessionId?: string;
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
  sessionId?: string;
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
  sessionId?: string;
  name: string;
  size: number;
  sha256: string;
  uploadedBy: string;
  uploadedAt: string;
}

export interface ChatMessage {
  id: string;
  sessionId?: string;
  sender: string;
  senderId?: string;
  text: string;
  encrypted: boolean;
  createdAt: string;
}

function buildFilterQS(f?: KBFilterParams): string {
  if (!f) return "";
  const p = new URLSearchParams();
  if (f.sessionId) p.set("sessionId", f.sessionId);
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

const SESSION_TOKEN_KEY = "meshmind_session_token";
let activeUserName = "";

export function setActiveUserName(nick: string): void {
  activeUserName = nick.trim();
}

export function getSessionToken(): string {
  try {
    return localStorage.getItem(SESSION_TOKEN_KEY) || "";
  } catch {
    return "";
  }
}

export function setSessionToken(token: string): void {
  try {
    if (token) {
      localStorage.setItem(SESSION_TOKEN_KEY, token);
    } else {
      localStorage.removeItem(SESSION_TOKEN_KEY);
    }
  } catch {
    // ignore storage quota errors
  }
}

function withSessionHeaders(headersInit?: HeadersInit): Headers {
  const h = new Headers(headersInit);
  const tok = getSessionToken();
  if (tok && !h.has("X-Session-Token")) {
    h.set("X-Session-Token", tok);
  }
  if (activeUserName && !h.has("X-User-Name-Uri")) {
    h.set("X-User-Name-Uri", encodeURIComponent(activeUserName));
  }
  return h;
}

export function buildSessionUrl(path: string, sessionId?: string): string {
  const p = new URLSearchParams();
  if (sessionId) p.set("sessionId", sessionId);
  const tok = getSessionToken();
  if (tok) p.set("token", tok);
  const qs = p.toString();
  return qs ? `${path}?${qs}` : path;
}

async function requestJSON<T>(url: string, init?: RequestInit, fallbackError?: string): Promise<T> {
  const r = await fetch(url, { ...init, headers: withSessionHeaders(init?.headers) });
  if (!r.ok) {
    throw new Error(fallbackError || (await r.text()));
  }
  return r.json() as Promise<T>;
}

function sendJSON<T>(url: string, method: "POST" | "PUT" | "DELETE", body?: unknown): Promise<T> {
  const init: RequestInit = { method };
  if (body !== undefined) {
    init.headers = { "Content-Type": "application/json" };
    init.body = typeof body === "string" ? body : JSON.stringify(body);
  }
  return requestJSON<T>(url, init);
}

async function requestOrFallback<T>(url: string, fallback: T, init?: RequestInit): Promise<T> {
  const r = await fetch(url, { ...init, headers: withSessionHeaders(init?.headers) });
  return r.ok ? (r.json() as Promise<T>) : fallback;
}

export const getStatus = (): Promise<StatusResponse> =>
  requestJSON("/api/status", undefined, "Failed to load status");

export const getGraph = (filters?: KBFilterParams): Promise<GraphData> =>
  requestJSON(`/api/graph${buildFilterQS(filters)}`, undefined, "Failed to load graph");

export const getTaxonomy = (sessionId = "default"): Promise<TaxonomyResponse> =>
  requestJSON(`/api/kb/taxonomy?sessionId=${encodeURIComponent(sessionId)}`, undefined, "Failed to load taxonomy");

export const getMaterials = (filters?: KBFilterParams): Promise<MaterialView[]> =>
  requestOrFallback(`/api/kb/materials${buildFilterQS(filters)}`, []);

export const createCategory = (name: string, color = "#38bdf8"): Promise<Category> =>
  sendJSON("/api/kb/categories", "POST", { name, color });

export const createTopic = (name: string, categoryId: string): Promise<Topic> =>
  sendJSON("/api/kb/topics", "POST", { name, categoryId });

export const createMaterial = (payload: {
  sessionId?: string;
  title: string;
  content: string;
  categoryId: string;
  topicId: string;
  tags: string[];
  authorId: string;
  authorName: string;
}): Promise<MaterialView> => sendJSON("/api/kb/materials", "POST", payload);

export const updateMaterial = (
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
): Promise<MaterialView> => sendJSON(`/api/kb/materials/${encodeURIComponent(id)}`, "PUT", payload);

export const deleteMaterial = (id: string): Promise<{ deleted: boolean }> =>
  sendJSON(`/api/kb/materials/${encodeURIComponent(id)}`, "DELETE");

export const createEdge = (
  source: string,
  target: string,
  label: string,
  creator: string
): Promise<CustomEdge> => sendJSON("/api/kb/edges", "POST", { source, target, label, creator });

export const updateEdge = (id: string, label: string): Promise<CustomEdge> =>
  sendJSON(`/api/kb/edges/${encodeURIComponent(id)}`, "PUT", { label });

export function deleteEdge(
  id?: string,
  source?: string,
  target?: string
): Promise<{ deleted: boolean }> {
  const p = new URLSearchParams();
  if (source) p.set("source", source);
  if (target) p.set("target", target);
  const qs = p.toString() ? `?${p.toString()}` : "";
  const url = id ? `/api/kb/edges/${encodeURIComponent(id)}${qs}` : `/api/kb/edges${qs}`;
  return sendJSON(url, "DELETE");
}

export const syncKBWithPeers = (): Promise<{ merged: number }> =>
  requestOrFallback("/api/sync/pull", { merged: 0 }, { method: "POST" });

export const searchHybrid = (q: string, sessionId = "default"): Promise<SearchHit[]> =>
  requestOrFallback(`/api/search?q=${encodeURIComponent(q)}&sessionId=${encodeURIComponent(sessionId)}`, []);

export const getAIModels = (): Promise<{
  available: boolean;
  models: string[];
  peers: Peer[];
  modelStatus: ModelStatus;
}> =>
  requestOrFallback("/api/ai/models", {
    available: false,
    models: [],
    peers: [],
    modelStatus: { busy: false, queueLength: 0 }
  });

export const getAIHistory = (sessionId = "default"): Promise<AITurn[]> =>
  requestOrFallback(`/api/ai/history?sessionId=${encodeURIComponent(sessionId)}`, []);

export const askRAG = (
  question: string,
  model: string,
  peerId: string,
  userName: string,
  userId: string,
  requestId: string,
  sessionId = "default"
): Promise<AskResponse> =>
  requestJSON(
    "/api/ai/ask",
    {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ question, model, peerId, userName, userId, requestId, sessionId })
    },
    "AI request failed"
  );

export const cancelAIRequest = (requestId: string): Promise<{ cancelled: boolean }> =>
  requestOrFallback("/api/ai/cancel", { cancelled: false }, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ requestId })
  });

export const importBackupDB = (jsonText: string): Promise<{ ok: boolean; documents: number }> =>
  sendJSON("/api/import/db", "POST", jsonText);

export const getPeers = (): Promise<{ self: Peer; peers: Peer[] }> => requestJSON("/api/peers");

export const connectPeer = (address: string): Promise<Peer> =>
  sendJSON("/api/peers/connect", "POST", { address });

export async function startTunnel(autoDownload = true): Promise<TunnelStatus> {
  const r = await fetch("/api/tunnel/start", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ autoDownload })
  });
  return r.json();
}

export const getConnectInfo = (): Promise<ConnectInfo> =>
  requestJSON("/api/connect/info", undefined, "Failed to load connect info");

export const getAIRuntime = (): Promise<ModelRuntime> =>
  requestOrFallback("/api/ai/runtime", {
    activePeerId: "local",
    activeModel: "",
    profile: "balanced",
    switching: false,
    loadedModels: [],
    totalVramBytes: 0,
    availableModels: []
  });

export const switchAIModel = (
  peerId: string,
  model: string,
  profile: string,
  switchedBy: string
): Promise<ModelRuntime> =>
  sendJSON("/api/ai/switch", "POST", { peerId, model, profile, switchedBy });

export const unloadAIModels = (): Promise<ModelRuntime> => sendJSON("/api/ai/unload", "POST");

export interface AIPromptPreset {
  id: string;
  label: string;
  description: string;
}

export interface AIPromptConfigResponse {
  preset: string;
  customPrompt: string;
  presets: AIPromptPreset[];
}

export const getAIInstructions = (): Promise<AIPromptConfigResponse> =>
  requestOrFallback("/api/ai/instructions", {
    preset: "strict_rag",
    customPrompt: "",
    presets: []
  });

export const updateAIInstructions = (
  preset: string,
  customPrompt: string
): Promise<AIPromptConfigResponse> =>
  sendJSON("/api/ai/instructions", "PUT", { preset, customPrompt });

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

export const getFiles = (sessionId = "default"): Promise<VaultFile[]> =>
  requestOrFallback(`/api/files?sessionId=${encodeURIComponent(sessionId)}`, []);

export function uploadFile(file: File, uploader: string, sessionId = "default"): Promise<VaultFile> {
  const fd = new FormData();
  fd.append("sessionId", sessionId);
  fd.append("file", file);
  fd.append("uploader", uploader);
  return requestJSON("/api/files/upload", { method: "POST", body: fd });
}

export const deleteFile = (id: string): Promise<{ deleted: boolean; id: string }> =>
  sendJSON(`/api/files/${encodeURIComponent(id)}`, "DELETE");

export interface ImportProjectResult {
  projectName: string;
  categoryId: string;
  topicId: string;
  importedFiles: number;
  skippedFiles: number;
  autoEdges: number;
  files: string[];
}

export function importProject(payload: {
  sessionId?: string;
  files: File[];
  paths: string[];
  projectName: string;
  categoryId: string;
  tags: string[];
  authorId: string;
  authorName: string;
  finalize?: boolean;
}): Promise<ImportProjectResult> {
  const fd = new FormData();
  fd.append("sessionId", payload.sessionId || "default");
  fd.append("projectName", payload.projectName);
  fd.append("categoryId", payload.categoryId);
  fd.append("tags", payload.tags.join(","));
  fd.append("authorId", payload.authorId);
  fd.append("authorName", payload.authorName);
  fd.append("finalize", payload.finalize === false ? "false" : "true");
  payload.files.forEach((file, idx) => {
    fd.append("files", file);
    fd.append("paths", payload.paths[idx] || file.name);
  });
  return requestJSON("/api/kb/import-project", { method: "POST", body: fd });
}

export const getChatHistory = (sessionId = "default"): Promise<ChatMessage[]> =>
  requestJSON(`/api/chat?sessionId=${encodeURIComponent(sessionId)}`);

export const clearSessionChat = (sessionId: string): Promise<{ cleared: number; notice?: ChatMessage }> =>
  sendJSON(`/api/chat?sessionId=${encodeURIComponent(sessionId)}`, "DELETE");

export const clearSessionAI = (sessionId: string): Promise<{ cleared: number }> =>
  sendJSON(`/api/ai/history?sessionId=${encodeURIComponent(sessionId)}`, "DELETE");

export const clearSessionFiles = (sessionId: string): Promise<{ cleared: number }> =>
  sendJSON(`/api/files?sessionId=${encodeURIComponent(sessionId)}`, "DELETE");

export const clearSessionKB = (sessionId: string): Promise<{ cleared: number; notice?: ChatMessage }> =>
  sendJSON(`/api/kb/materials?sessionId=${encodeURIComponent(sessionId)}`, "DELETE");

export const getSessions = (): Promise<SessionsResponse> =>
  requestOrFallback("/api/sessions", { sessions: [], clients: [], onlineCount: 0 });

export const createSession = (payload: {
  name: string;
  description?: string;
  pin?: string;
  createdBy: string;
  ownerId?: string;
}): Promise<{ session: WorkspaceSession; token: string }> =>
  sendJSON("/api/sessions", "POST", payload);

export const deleteAllSessions = (): Promise<{ deleted: number; sessionIds: string[] }> =>
  sendJSON("/api/sessions", "DELETE");

export const updateSession = (
  id: string,
  payload: { name?: string; description?: string; pin?: string; clearPin?: boolean }
): Promise<WorkspaceSession> =>
  sendJSON(`/api/sessions/${encodeURIComponent(id)}`, "PUT", payload);

export const deleteSession = (id: string): Promise<{ deleted: boolean }> =>
  sendJSON(`/api/sessions/${encodeURIComponent(id)}`, "DELETE");

export const joinSession = (
  id: string,
  payload: { pin?: string; userId: string; nickname: string; device?: string }
): Promise<JoinSessionResponse> =>
  sendJSON(`/api/sessions/${encodeURIComponent(id)}/join`, "POST", payload);

export const revokeClientSession = (clientId: string): Promise<{ revoked: boolean }> =>
  sendJSON(`/api/sessions/clients/${encodeURIComponent(clientId)}`, "DELETE");
