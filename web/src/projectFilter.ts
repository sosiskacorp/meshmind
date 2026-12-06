export const MAX_FILE_BYTES = 2 * 1024 * 1024;
export const MAX_IMPORT_FILES = 250;
export const MAX_TOTAL_BYTES = 25 * 1024 * 1024;
export const MAX_ZIP_BYTES = 50 * 1024 * 1024;

const ALLOWED_EXTS = new Set([
  ".md", ".markdown", ".txt", ".rst", ".csv",
  ".go", ".ts", ".tsx", ".js", ".jsx", ".mjs", ".cjs",
  ".py", ".rs", ".java", ".kt", ".c", ".h", ".cpp", ".hpp", ".cc",
  ".cs", ".rb", ".php", ".swift", ".dart", ".lua",
  ".sh", ".bash", ".ps1", ".sql",
  ".json", ".yaml", ".yml", ".toml", ".xml", ".ini",
  ".css", ".scss", ".html", ".htm", ".vue", ".svelte", ".graphql", ".proto"
]);

const ALLOWED_BASENAMES = new Set(["dockerfile", "makefile", "readme", "license", "go.mod"]);

const IGNORED_DIRS = new Set([
  ".git", "node_modules", "dist", "build", "target", "vendor",
  ".venv", "venv", "__pycache__", ".next", ".nuxt", ".idea", ".vscode",
  "bin", "obj", "coverage"
]);

export interface PickedItem {
  file: File;
  path: string;
}

export interface PickStats {
  total: number;
  accepted: number;
  skippedIgnoredDir: number;
  skippedUnsupported: number;
  skippedTooLarge: number;
  skippedLimit: number;
  totalBytes: number;
}

export interface FilteredPick {
  accepted: PickedItem[];
  stats: PickStats;
  inferredProjectName: string;
}

function isAllowedFilename(name: string): boolean {
  const lower = name.toLowerCase();
  if (ALLOWED_BASENAMES.has(lower)) return true;
  const dot = lower.lastIndexOf(".");
  if (dot < 0) return false;
  return ALLOWED_EXTS.has(lower.slice(dot));
}

function hasIgnoredDir(relPath: string): boolean {
  const parts = relPath.replace(/\\/g, "/").split("/").filter(Boolean);
  for (let i = 0; i < parts.length - 1; i++) {
    const seg = parts[i].toLowerCase();
    if (IGNORED_DIRS.has(seg) || seg.startsWith(".")) {
      return true;
    }
  }
  return false;
}

export function filterPickedFiles(
  list: FileList,
  mode: "folder" | "files" | "zip"
): FilteredPick {
  const raw = Array.from(list);
  const stats: PickStats = {
    total: raw.length,
    accepted: 0,
    skippedIgnoredDir: 0,
    skippedUnsupported: 0,
    skippedTooLarge: 0,
    skippedLimit: 0,
    totalBytes: 0
  };
  const accepted: PickedItem[] = [];

  const firstRel = (raw[0] as File & { webkitRelativePath?: string })?.webkitRelativePath || raw[0]?.name || "";
  let inferredProjectName = "";
  if (mode === "folder" && firstRel.includes("/")) {
    inferredProjectName = firstRel.split("/")[0];
  } else if (mode === "zip" && raw[0]) {
    inferredProjectName = raw[0].name.replace(/\.zip$/i, "");
  } else if (raw.length === 1 && raw[0]) {
    inferredProjectName = raw[0].name.replace(/\.[^.]+$/, "");
  }

  for (const f of raw) {
    const rel = ((f as File & { webkitRelativePath?: string }).webkitRelativePath || f.name).replace(/\\/g, "/");
    const isZip = f.name.toLowerCase().endsWith(".zip");

    if (mode === "zip" || isZip) {
      if (f.size > MAX_ZIP_BYTES) {
        stats.skippedTooLarge++;
        continue;
      }
      accepted.push({ file: f, path: f.name });
      stats.totalBytes += f.size;
      continue;
    }

    if (hasIgnoredDir(rel)) {
      stats.skippedIgnoredDir++;
      continue;
    }
    const base = rel.split("/").pop() || f.name;
    if (!isAllowedFilename(base)) {
      stats.skippedUnsupported++;
      continue;
    }
    if (f.size > MAX_FILE_BYTES) {
      stats.skippedTooLarge++;
      continue;
    }
    if (accepted.length >= MAX_IMPORT_FILES || stats.totalBytes + f.size > MAX_TOTAL_BYTES) {
      stats.skippedLimit++;
      continue;
    }

    accepted.push({ file: f, path: rel });
    stats.totalBytes += f.size;
  }

  stats.accepted = accepted.length;
  return { accepted, stats, inferredProjectName };
}

export function formatBytes(bytes: number): string {
  if (bytes < 1024) return `${bytes} Б`;
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} КБ`;
  return `${(bytes / (1024 * 1024)).toFixed(2)} МБ`;
}

export function explainImportError(err: unknown): string {
  const raw = err instanceof Error ? err.message : String(err || "");
  const low = raw.toLowerCase();
  if (low.includes("failed to fetch") || low.includes("networkerror") || low.includes("load failed")) {
    return "Соединение с сервером MeshMind прервано при передаче. Проверьте, что сервер запущен и не превышен лимит размера файлов (до 250 файлов и 25 МБ). Для очень больших проектов загрузите .zip архив.";
  }
  return raw || "Не удалось импортировать проект.";
}
