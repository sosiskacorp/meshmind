export interface ModelStatus {
  busy: boolean;
  model?: string;
  activeUser?: string;
  sourceNode?: string;
  startedAt?: string;
  queueLength: number;
  queueUsers?: string[];
}

export interface TunnelStatus {
  active: boolean;
  provider: string;
  publicUrl: string;
  vpnUrl?: string;
  cloudflaredInstalled: boolean;
  error?: string;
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
  tunnel: TunnelStatus;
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
  source: string;
  target: string;
  weight: number;
  sharedTerm?: string;
}

export interface GraphData {
  nodes: GraphNode[];
  edges: GraphEdge[];
}

export interface DocumentDetail {
  id: string;
  name: string;
  relPath: string;
  ext: string;
  content: string;
  hash: string;
  wordCount: number;
  updatedAt: string;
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

export interface AskResponse {
  answer: string;
  provider: string;
  model: string;
  encrypted: boolean;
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
  text: string;
  encrypted: boolean;
  createdAt: string;
}

export async function getStatus(): Promise<StatusResponse> {
  const r = await fetch("/api/status");
  if (!r.ok) throw new Error("Failed to load status");
  return r.json();
}

export async function getGraph(): Promise<GraphData> {
  const r = await fetch("/api/graph");
  if (!r.ok) throw new Error("Failed to load graph");
  return r.json();
}

export async function getDocument(id: string): Promise<DocumentDetail> {
  const r = await fetch(`/api/docs/${encodeURIComponent(id)}`);
  if (!r.ok) throw new Error("Document not found");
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

export async function askRAG(
  question: string,
  model: string,
  peerId: string,
  userName: string
): Promise<AskResponse> {
  const r = await fetch("/api/ai/ask", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ question, model, peerId, userName })
  });
  if (!r.ok) throw new Error("AI request failed");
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

export async function getTunnelStatus(): Promise<TunnelStatus> {
  const r = await fetch("/api/tunnel/status");
  return r.json();
}

export async function startTunnel(): Promise<TunnelStatus> {
  const r = await fetch("/api/tunnel/start", { method: "POST" });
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
