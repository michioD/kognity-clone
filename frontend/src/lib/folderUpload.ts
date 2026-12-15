import type { CourseDocumentOut } from "./api";

type Entry = { path: string; size: number; reuse?: string; packed?: boolean };
type Folder = { manifest: string; payload?: Blob; text?: Blob };
export type TransferProgress = { fraction: number; loaded: number; total: number; bytesPerSecond: number; stalled: boolean };

const memoryLimit = 32 * 1024 * 1024;

// Only read files that have a plausible match. WebCrypto needs a whole
// ArrayBuffer, so bound concurrent reads and stream large files normally.
async function findMatches(files: File[], entries: Entry[], documents: CourseDocumentOut[], signal: AbortSignal) {
  if (!documents.length || !globalThis.crypto?.subtle) return;
  const known = new Map(documents.map(doc => [doc.relative_path, doc]));
  let cursor = 0;
  async function check() {
    while (!signal.aborted && cursor < entries.length) {
      const i = cursor++;
      const entry = entries[i];
      const doc = known.get(entry.path);
      if (!doc?.sha256 || doc.size_bytes !== entry.size || entry.size > memoryLimit) continue;
      const hash = await crypto.subtle.digest("SHA-256", await files[i].arrayBuffer());
      const hex = Array.from(new Uint8Array(hash), b => b.toString(16).padStart(2, "0")).join("");
      if (doc.sha256 === hex) entry.reuse = hex;
    }
  }
  await Promise.all([check(), check()]);
}

// Prepare on selection so file checks and compression overlap filling out the
// form. Blob composition keeps PDFs, archives and media backed by their files.
export async function prepareFolder(files: File[], documents: CourseDocumentOut[], signal: AbortSignal): Promise<Folder | null> {
  if (!files[0]?.webkitRelativePath) return null;
  try {
    const entries: Entry[] = files.map(file => ({ path: file.webkitRelativePath, size: file.size }));
    await findMatches(files, entries, documents, signal);
    if (signal.aborted) return null;

    let text: Blob | undefined;
    if (typeof CompressionStream !== "undefined") {
      const indices: number[] = [];
      let size = 0;
      entries.forEach((entry, i) => {
        if (!entry.reuse && /\.(md|txt)$/i.test(entry.path) && size + entry.size <= memoryLimit) {
          size += entry.size;
          indices.push(i);
        }
      });
      if (size >= 8192) {
        const source = new Blob(indices.map(i => files[i]));
        const stream = source.stream().pipeThrough(new CompressionStream("gzip"), { signal });
        const compressed = await new Response(stream).blob();
        if (compressed.size < size * 0.9) {
          text = compressed;
          for (const i of indices) entries[i].packed = true;
        }
      }
    }
    const raw = files.filter((_, i) => !entries[i].reuse && !entries[i].packed);
    const manifest = JSON.stringify(entries);
    if (new Blob([manifest]).size > 4 * 1024 * 1024) return null;
    return { manifest, payload: raw.length ? new Blob(raw) : undefined, text };
  } catch {
    // Older browsers and files that cannot be read ahead use normal multipart.
    return null;
  }
}

const CHUNK_SIZE = 5 * 1024 * 1024;
const CHUNK_THRESHOLD = 8 * 1024 * 1024;

function sendChunkXHR(
  url: string,
  chunk: Blob,
  onChunkProgress: (loaded: number) => void,
): Promise<void> {
  return new Promise((resolve, reject) => {
    const xhr = new XMLHttpRequest();
    xhr.open("POST", url);
    xhr.responseType = "json";
    xhr.upload.onprogress = e => {
      if (e.lengthComputable) onChunkProgress(e.loaded);
    };
    xhr.onerror = () => reject(new Error("Connection interrupted. Please retry."));
    xhr.onabort = () => reject(new Error("Upload cancelled."));
    xhr.onload = () => {
      if (xhr.status >= 200 && xhr.status < 300) {
        onChunkProgress(chunk.size);
        resolve();
      } else {
        reject(new Error(xhr.response?.detail || `Chunk upload failed (${xhr.status})`));
      }
    };
    xhr.send(chunk);
  });
}

async function sendMaterialsChunked(
  fields: Record<string, string>,
  files: File[],
  folder: Folder | null,
  totalBytes: number,
  onProgress: (progress: TransferProgress) => void,
): Promise<string> {
  const initRes = await fetch("/api/uploads/course/init", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(
      folder
        ? { fields, mode: "folder", folder_manifest: folder.manifest }
        : {
            fields,
            mode: "files",
            paths: files.map(file => file.webkitRelativePath || file.name),
          },
    ),
  });
  const initData = await initRes.json().catch(() => ({}));
  if (!initRes.ok || !initData?.upload_id) {
    throw new Error(initData?.detail || `Upload init failed (${initRes.status})`);
  }
  const uploadId: string = initData.upload_id;

  const parts: Array<{ name: string; blob: Blob }> = [];
  if (folder) {
    if (folder.payload) parts.push({ name: "payload", blob: folder.payload });
    if (folder.text) parts.push({ name: "text_gzip", blob: folder.text });
  } else {
    files.forEach((file, i) => parts.push({ name: `file_${i}`, blob: file }));
  }

  let completedBytes = 0;
  let previousLoaded = 0;
  let previousTime = performance.now();
  let lastProgressTime = previousTime;
  let bytesPerSecond = 0;

  const report = (loaded: number, now: number) => {
    const stalled = now - lastProgressTime > 2500;
    onProgress({
      fraction: totalBytes > 0 ? Math.min(1, loaded / totalBytes) : 1,
      loaded,
      total: totalBytes,
      bytesPerSecond: stalled ? 0 : bytesPerSecond,
      stalled,
    });
  };

  for (const part of parts) {
    const numChunks = Math.max(1, Math.ceil(part.blob.size / CHUNK_SIZE));
    for (let idx = 0; idx < numChunks; idx++) {
      const start = idx * CHUNK_SIZE;
      const end = Math.min(part.blob.size, start + CHUNK_SIZE);
      const slice = part.blob.slice(start, end);
      const url = `/api/uploads/course/chunk?upload_id=${encodeURIComponent(uploadId)}&part=${encodeURIComponent(part.name)}&index=${idx}`;

      let attempt = 0;
      while (true) {
        try {
          await sendChunkXHR(url, slice, chunkLoaded => {
            const loaded = completedBytes + Math.min(slice.size, chunkLoaded);
            const now = performance.now();
            const elapsed = Math.max((now - previousTime) / 1000, 0.001);
            const rate = Math.max(0, (loaded - previousLoaded) / elapsed);
            bytesPerSecond = bytesPerSecond === 0 ? rate : bytesPerSecond * 0.7 + rate * 0.3;
            previousLoaded = loaded;
            previousTime = now;
            lastProgressTime = now;
            report(loaded, now);
          });
          break;
        } catch (err) {
          attempt++;
          if (attempt > 2) throw err;
          await new Promise(r => setTimeout(r, 500 * attempt));
        }
      }
      completedBytes += slice.size;
    }
  }

  const completeRes = await fetch("/api/uploads/course/complete", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ upload_id: uploadId }),
  });
  const completeData = await completeRes.json().catch(() => ({}));
  if (completeRes.status === 412 && folder) {
    return sendMaterials(fields, files, null, onProgress);
  }
  if (!completeRes.ok || !completeData?.job_id) {
    throw new Error(completeData?.detail || `Upload finalize failed (${completeRes.status})`);
  }
  return completeData.job_id;
}

export async function sendMaterials(
  fields: Record<string, string>,
  files: File[],
  folder: Folder | null,
  onProgress: (progress: TransferProgress) => void,
): Promise<string> {
  const totalBytes = folder
    ? (folder.payload?.size ?? 0) + (folder.text?.size ?? 0)
    : files.reduce((sum, file) => sum + file.size, 0);
  if (totalBytes > CHUNK_THRESHOLD) {
    return sendMaterialsChunked(fields, files, folder, totalBytes, onProgress);
  }

  const fd = new FormData();
  for (const [key, value] of Object.entries(fields)) fd.append(key, value);
  if (folder) {
    fd.append("folder", folder.manifest);
    if (folder.payload) fd.append("payload", folder.payload);
    if (folder.text) fd.append("text_gzip", folder.text);
  } else {
    fd.append("paths", JSON.stringify(files.map(file => file.webkitRelativePath || file.name)));
    for (const file of files) fd.append("files", file);
  }

  return new Promise((resolve, reject) => {
    const xhr = new XMLHttpRequest();
    let previousLoaded = 0;
    let previousTime = performance.now();
    let lastProgressTime = previousTime;
    let bytesPerSecond = 0;
    const report = (loaded: number, total: number, now: number) => {
      const stalled = now - lastProgressTime > 2500;
      onProgress({ fraction: Math.min(1, loaded / total), loaded, total, bytesPerSecond: stalled ? 0 : bytesPerSecond, stalled });
    };
    const heartbeat = window.setInterval(() => {
      if (xhr.readyState === XMLHttpRequest.OPENED && previousLoaded > 0) report(previousLoaded, lastTotal, performance.now());
    }, 1000);
    let lastTotal = 0;
    xhr.open("POST", "/api/uploads/course");
    xhr.responseType = "json";
    xhr.upload.onprogress = e => {
      if (!e.lengthComputable || e.total <= 0) return;
      const currentTime = performance.now();
      const elapsedSeconds = Math.max((currentTime - previousTime) / 1000, 0.001);
      const currentRate = Math.max(0, (e.loaded - previousLoaded) / elapsedSeconds);
      bytesPerSecond = bytesPerSecond === 0 ? currentRate : bytesPerSecond * 0.7 + currentRate * 0.3;
      previousLoaded = e.loaded;
      previousTime = currentTime;
      lastProgressTime = currentTime;
      lastTotal = e.total;
      report(e.loaded, e.total, currentTime);
    };
    xhr.onerror = () => { window.clearInterval(heartbeat); reject(new Error("Connection interrupted. Please retry.")); };
    xhr.onabort = () => { window.clearInterval(heartbeat); reject(new Error("Upload cancelled.")); };
    xhr.onload = () => {
      window.clearInterval(heartbeat);
      if (xhr.status === 412 && folder) {
        // A stored file changed since the course was opened. The server
        // rejected the whole request before publishing, so retry once.
        resolve(sendMaterials(fields, files, null, onProgress));
      } else if (xhr.response?.job_id) {
        resolve(xhr.response.job_id);
      } else {
        reject(new Error(xhr.response?.detail || `Upload failed (${xhr.status})`));
      }
    };
    xhr.send(fd);
  });
}
