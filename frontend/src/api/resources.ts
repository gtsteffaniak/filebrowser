import { notify } from "@/notify/index.ts"
import { getters, mutations, state } from "@/store/index.ts"
import { globalVars } from "@/utils/config/constants.ts"
import { downloadManager, type DownloadFile, type DownloadItem } from "@/utils/transfer/downloadManager.ts"
import {
  notifyDownloadComplete,
  notifyDownloadError,
} from "@/notify/appNotifications.ts"
import { renew } from "@/utils/users/auth.ts"
import { getApiPath, getPublicApiPath } from '@/utils/files/url.ts'
import { adjustedData, BulkActionError, fetchURL, HttpError, type FetchOptions, UploadError } from "./utils.ts"
import type { LocationQueryValue } from "vue-router";
import type { RawListingItem } from "@/types/files.ts";
import type {
  ApiErrorBody, BulkDeleteItem, BulkDeleteResponse, BulkDeleteResult, DirectoryEntry,
  MoveCopyAction, MoveCopyItem, MoveCopyResponse, MoveCopyResult, PreviewSize,
  ResourceResponse, ShareReference,
  UploadHeaders, UploadRequest,
} from "@/types/resources.ts";
import { rememberViewToken } from "./viewToken.ts"
import { isMediaFile } from "@/utils/files/mimetype.ts"
import { isDirectoryItem } from "@/utils/files/files.ts"
import { getObjectProperty } from "@/utils/browser/object.ts"
import { getStreamURL } from "./media.ts"
import {
  invalidateDirMetadataItem,
  markDirMetadataItemChanged,
  removeDirMetadataItem
} from '@/utils/cache/metadataCache.ts'

export { fetchPreviewBlob, fetchPreviewImage } from "@/utils/preview/previewRequests.ts"

type ArchiveFormat = "zip" | "tar.gz";
type QueryValue = LocationQueryValue | LocationQueryValue[] | undefined;

const VIEW_TOKEN_TTL_SECONDS = 15 * 60;
const MOCK_DATA_SOURCE = 'mockData';
const MOCK_DATA_DEFAULT_COUNT = 1000;
const MOCK_DATA_MAX_COUNT = 100_000;

function assertSource(source: string | null | undefined): asserts source is string {
  if (!source) {
    throw new Error('no source provided')
  }
}

function assertHash(hash: string | null | undefined): asserts hash is string {
  if (!hash) {
    throw new Error('no hash provided')
  }
}

function isMockDataSource(source: string): boolean {
  return !!(globalVars.devMode || globalVars.playwrightTest) && source === MOCK_DATA_SOURCE;
}

function parseMockDataCount(value: QueryValue, defaultCount: number): number {
  if (value === undefined || value === null || value === '') {
    return defaultCount;
  }
  const n = Math.trunc(Number(value));
  if (!Number.isFinite(n) || n < 0) {
    return defaultCount;
  }
  return Math.min(n, MOCK_DATA_MAX_COUNT);
}

function getMockDataCounts(): { numDirs: number; numFiles: number; seed: string | undefined } {
  const query = state.route?.query ?? {};
  const seedRaw = query.seed;
  const seed =
    seedRaw === undefined || seedRaw === null || seedRaw === ''
      ? undefined
      : String(seedRaw);
  return {
    numDirs: parseMockDataCount(query.numDirs, MOCK_DATA_DEFAULT_COUNT),
    numFiles: parseMockDataCount(query.numFiles, MOCK_DATA_DEFAULT_COUNT),
    seed,
  };
}

function normalizeMockListing(raw: ResourceResponse): ResourceResponse {
  const data: ResourceResponse = {
    ...raw,
    type: 'directory',
    source: MOCK_DATA_SOURCE,
    path: '/',
    name: MOCK_DATA_SOURCE,
  };
  // The backend already types folder rows as 'directory'; this stays as a
  // defensive default so a partial/older mock payload still renders as folders.
  if (Array.isArray(data.folders)) {
    data.folders = data.folders.map((folder: RawListingItem) => ({
      ...folder,
      type: folder.type || 'directory',
    }));
  }
  return data;
}

async function fetchMockDataListing(numDirs: number, numFiles: number, seed: string | undefined): Promise<ResourceResponse> {
  const apiPath = getApiPath('mock-data', {
    numDirs: String(numDirs),
    numFiles: String(numFiles),
    seed,
  });
  const res = await fetchURL(apiPath);
  return (await res.json()) as ResourceResponse;
}

function onUploadResponse(request: XMLHttpRequest, headers: UploadHeaders, handleResponse: () => void): void {
  if (headers["X-File-Chunk-Offset"] === undefined) {
    request.onload = handleResponse;
    return;
  }
  // A chunk can reach DONE without a load event. Handle the response only once,
  // even when a 401 starts asynchronous session renewal before load fires.
  let handled = false;
  const complete = () => {
    if (handled) return;
    handled = true;
    handleResponse();
  };
  request.onload = complete;
  request.onreadystatechange = () => {
    if (request.readyState === XMLHttpRequest.DONE && request.status !== 0) {
      complete();
    }
  };
}

function chunkUploadApiPath(apiPath: string, headers: UploadHeaders): string {
  if (headers["X-File-Chunk-Offset"] === undefined) {
    return apiPath;
  }
  const sep = apiPath.includes("?") ? "&" : "?";
  return `${apiPath}${sep}_chunkSeq=${headers["X-File-Chunk-Offset"]}`;
}

function createUploadRequest(
  apiPath: string,
  headers: UploadHeaders,
  onupload?: (percent: number) => void,
  onsent?: () => void,
): XMLHttpRequest {
  const request = new XMLHttpRequest();
  request.open("POST", chunkUploadApiPath(apiPath, headers), true);

  for (const [header, value] of Object.entries(headers)) {
    request.setRequestHeader(header, String(value));
  }

  if (onupload) {
    request.upload.onprogress = (event) => {
      if (event.lengthComputable) {
        onupload(Math.round((event.loaded / event.total) * 100));
      }
    };
  }
  if (onsent) {
    request.upload.onload = () => onsent();
  }
  return request;
}

function sendUploadBody(
  request: XMLHttpRequest,
  content: string | Blob,
  reject: (reason: Error) => void,
  isCancelled: () => boolean = () => false,
): void {
  if (content instanceof Blob && !["http:", "https:"].includes(window.location.protocol)) {
    new Response(content).arrayBuffer()
      .then((buffer) => {
        if (!isCancelled()) {
          request.send(buffer);
        }
      })
      .catch(reject);
    return;
  }
  request.send(content);
}

function conflictError(request: XMLHttpRequest): UploadError {
  return new UploadError("conflict", { status: request.status, responseText: request.responseText });
}

/** Builds the error of a failed upload and shows it, except for quota errors which are handled in batch */
function reportUploadFailure(request: XMLHttpRequest): UploadError {
  let errorMessage = "Upload failed";
  try {
    const errorData = JSON.parse(request.responseText) as ApiErrorBody;
    errorMessage = errorData.message || errorMessage;
  } catch {
    errorMessage = request.responseText || errorMessage;
  }
  if (request.status !== 507) {
    notify.showError(errorMessage);
  }
  return new UploadError(
    errorMessage,
    { status: request.status, responseText: request.responseText },
    request.status,
  );
}

async function errorFromResponse(response: Response): Promise<HttpError> {
  let message = response.statusText;
  try {
    const data = (await response.json()) as ApiErrorBody | null;
    if (data) {
      message = data.message ?? "";
    }
  } catch {
    // not JSON, keep the status text
  }
  return new HttpError(message, response.status);
}

function cacheViewTokenFromListing(data: ResourceResponse): void {
  const scope = getters.isShare()
    ? state.shareInfo?.hash || data?.source
    : data?.source;
  if (!scope) {
    return;
  }
  const expiresAt = Math.floor(Date.now() / 1000) + VIEW_TOKEN_TTL_SECONDS;
  if (data.viewToken) {
    rememberViewToken(scope, data.viewToken, expiresAt);
    return;
  }
  const token =
    data.items?.find((item) => item.viewToken)?.viewToken ??
    data.files?.find((item) => item.viewToken)?.viewToken;
  if (token) {
    rememberViewToken(scope, token, expiresAt);
  }
}

// Notify if errors occur
export async function fetchFiles(
  source: string | null | undefined,
  path: string,
  content = false,
  metadata = false,
  skipExtendedAttrs = false,
  signal?: AbortSignal,
): Promise<ResourceResponse> {
  assertSource(source)
  try {
    if (isMockDataSource(source)) {
      if (content || metadata) {
        throw new Error('mockData does not support file content or metadata');
      }
      const normalizedPath = path === '' ? '/' : path;
      if (normalizedPath !== '/') {
        throw new HttpError('mockData only supports the root listing', 404);
      }
      const { numDirs, numFiles, seed } = getMockDataCounts();
      const raw = await fetchMockDataListing(numDirs, numFiles, seed);
      const adjusted = adjustedData(normalizeMockListing(raw));
      cacheViewTokenFromListing(adjusted);
      return adjusted;
    }
    const apiPath = getApiPath('resources', {
      path: path,
      source: source,
      ...(content && { content: 'true' }),
      ...(metadata && { metadata: 'true' }),
      ...(skipExtendedAttrs && { skipExtendedAttrs: 'true' })
    })
    const res = await fetchURL(apiPath, signal ? { signal } : undefined)
    const data = (await res.json()) as ResourceResponse
    const adjusted = adjustedData(data)
    cacheViewTokenFromListing(adjusted)
    return adjusted
  } catch (err) {
    if ((err as Error).name !== 'AbortError') {
      notify.showError((err as Error).message || 'Error fetching data')
    }
    throw err
  }
}

/**
 * Lists a directory as a Map of name -> { size, type } without showing error toasts.
 * Returns null when the directory can't be listed (e.g. it doesn't exist yet), so
 * callers can treat every item in it as missing.
 */
export async function listDirectoryEntries(source: string, path: string): Promise<Map<string, DirectoryEntry> | null> {
  try {
    const res = await fetchURL(getApiPath('resources', { path, source }))
    const data = adjustedData((await res.json()) as ResourceResponse)
    if (data.type !== 'directory' || !data.items) {
      return null
    }
    return new Map(data.items.map((item) => [item.name, { size: item.size, type: item.type }]))
  } catch {
    return null
  }
}

/**
 * Registers a graceful pause for the active chunked upload at this path.
 * Call immediately before aborting the chunk XHR so the server keeps partial data.
 */
export async function signalUploadPause(source: string | null | undefined, path: string, shareHash: string | null | undefined): Promise<void> {
  if (shareHash) {
    const apiPath = getPublicApiPath('resources/pause', {
      hash: shareHash,
      path: path,
    })
    await fetchURL(apiPath, { method: 'POST', headers: sharePublicAuthHeaders(shareHash) })
    return
  }
  assertSource(source)
  const apiPath = getApiPath('resources/pause', { path, source })
  await fetchURL(apiPath, { method: 'POST' })
}

/** fetchURL errors carry the raw response body, take the message out of a JSON one */
function withBodyMessage(error: HttpError): HttpError {
  try {
    const data = JSON.parse(error.message) as ApiErrorBody | null;
    if (data?.message) {
      return new HttpError(data.message, error.status);
    }
  } catch {
    // plain text body
  }
  return error;
}

// fetchURL throws on non-2xx statuses
async function resourceAction(source: string, path: string, method: "PUT", content: string | Blob): Promise<Response> {
  try {
    const apiPath = getApiPath('resources', { path, source })
    const opts: FetchOptions = { method }
    if (content) {
      opts.body = content
    }
    return await fetchURL(apiPath, opts)
  } catch (err) {
    const error = err instanceof HttpError ? withBodyMessage(err) : (err as Error)
    notify.showError(error.message || 'Error performing resource action')
    throw error
  }
}

export async function bulkDelete(items: BulkDeleteItem[]): Promise<BulkDeleteResponse> {
  if (items.length === 0) {
    throw new Error('items array is required and must not be empty')
  }
  try {
    const apiPath = getApiPath('resources/bulk')
    const response = await fetch(apiPath, {
      method: 'DELETE',
      headers: {
        'Content-Type': 'application/json',
        'sessionId': state.sessionId,
      },
      credentials: 'same-origin',
      body: JSON.stringify(items),
    })
    const data = (await response.json()) as BulkDeleteResponse & ApiErrorBody<BulkDeleteResult>
    // 200 = all succeeded, 207 = partial success (some succeeded, some failed)
    if (response.status === 200 || response.status === 207) {
      for (const item of items) {
        if (response.status === 200) {
          removeDirMetadataItem({ source: item.source }, item.path)
        } else {
          invalidateDirMetadataItem({ source: item.source }, item.path)
        }
      }
      return data
    }
    throw new BulkActionError(data.message || response.statusText, response.status, data)
  } catch (err) {
    // 500 responses carry per item results, which the caller shows
    if (!(err instanceof HttpError && err.status === 500)) {
      notify.showError((err as Error).message || 'Error performing bulk delete')
    }
    throw err
  }
}

export async function put(source: string | undefined, path: string, content: string | Blob = ''): Promise<Response> {
  assertSource(source)
  // resourceAction already handles error notification, just propagate
  const result = await resourceAction(source, path, 'PUT', content)
  markDirMetadataItemChanged({ source }, path)
  return result
}

export async function download(format: string | null, files: DownloadFile[], shareHash = ""): Promise<void> {
  const downloadChunkSizeMb = state.user?.fileLoading?.downloadChunkSizeMb || 0
  const sizeThreshold = downloadChunkSizeMb * 1024 * 1024
  const isMultiItemArchive =
    files.length > 1 || (files.length === 1 && isDirectoryItem(files[0]))

  const useChunkedArchive =
    downloadChunkSizeMb > 0 && isMultiItemArchive

  const singleFile = files.length === 1 ? files[0] : undefined

  if (
    downloadChunkSizeMb > 0 &&
    singleFile &&
    !isDirectoryItem(singleFile) &&
    singleFile.size &&
    singleFile.size >= sizeThreshold
  ) {
    await downloadChunked(singleFile, shareHash)
    return
  }

  const archiveFormat = format === 'zip' ? 'zip' : 'tar.gz'

  let source: string | null = null
  const filePaths: string[] = []

  for (const file of files) {
    if (!file.path) {
      throw new Error('File path is required for downloads')
    }
    if (!shareHash) {
      if (!file.source) {
        throw new Error('File source is required for downloads')
      }
      if (source === null) {
        source = file.source
      } else if (source !== file.source) {
        throw new Error('All files must be from the same source for downloads')
      }
    }
    filePaths.push(file.path)
  }

  const params = {
    file: filePaths,
    algo: archiveFormat,
    ...(shareHash && { hash: shareHash }),
    ...(!shareHash && source && { source: source }),
    sessionId: state.sessionId,
  }

  const apiPath = getApiPath("resources/download", params, false, shareHash !== "")
  const url = window.origin + apiPath

  if (useChunkedArchive) {
    await downloadChunkedArchive(url, archiveFormat, files, filePaths, source, shareHash)
    return
  }

  const link = document.createElement('a')
  link.href = url
  link.style.display = 'none'
  document.body.appendChild(link)
  link.click()
  setTimeout(() => {
    document.body.removeChild(link)
  }, 100)
}

function shareDownloadFetchInit(method: "GET" | "HEAD", extraHeaders: Record<string, string> = {}): RequestInit {
  return {
    method,
    credentials: "same-origin",
    headers: {
      ...sharePublicAuthHeaders(state.shareInfo?.hash || ""),
      ...extraHeaders,
    },
  };
}

/** Best-effort text from a failed download response (consumes body). */
async function readDownloadErrorBody(response: Response): Promise<string> {
  try {
    const text = await response.text()
    if (text && text.length > 0) {
      return text.length > 300 ? `${text.slice(0, 300)}…` : text
    }
  } catch {
    // ignore
  }
  return ''
}

/** Parse total size from Content-Range: bytes 0-0/12345 */
function totalFromContentRange(headerVal: string | null): number {
  if (!headerVal) return 0
  const idx = headerVal.lastIndexOf('/')
  if (idx === -1) return 0
  const n = Number.parseInt(headerVal.slice(idx + 1), 10)
  return Number.isFinite(n) ? n : 0
}

function appendArchiveTokenToUrl(url: string, token: string | null): string {
  if (!token) return url
  const sep = url.includes('?') ? '&' : '?'
  return `${url}${sep}archiveToken=${encodeURIComponent(token)}`
}

async function resolveDownloadContentLength(url: string): Promise<{ size: number; token: string | null }> {
  let token: string | null = null
  let res = await fetch(url, shareDownloadFetchInit('HEAD'))
  if (res.ok) {
    token = res.headers.get('X-Archive-Token')
    const cl = res.headers.get('Content-Length')
    if (cl) {
      const n = Number.parseInt(cl, 10)
      if (Number.isFinite(n) && n > 0) {
        return { size: n, token }
      }
    }
  }
  res = await fetch(url, shareDownloadFetchInit('GET', { Range: 'bytes=0-0' }))
  const cancelBody = () => {
    if (res.body && typeof res.body.cancel === 'function') {
      res.body.cancel().catch(() => { /* nothing left to read */ })
    }
  }
  try {
    token = res.headers.get('X-Archive-Token') || token
    if (res.status === 206) {
      const total = totalFromContentRange(res.headers.get('Content-Range'))
      if (total > 0) {
        cancelBody()
        return { size: total, token }
      }
    }
    if (res.ok) {
      const cl = res.headers.get('Content-Length')
      if (cl) {
        const n = Number.parseInt(cl, 10)
        if (Number.isFinite(n) && n > 0) {
          cancelBody()
          return { size: n, token }
        }
      }
    }
    cancelBody()
    return { size: 0, token }
  } catch (e) {
    cancelBody()
    throw e
  }
}

function archiveDisplayFileName(format: ArchiveFormat, files: DownloadFile[]): string {
  const ext = format === 'zip' ? '.zip' : '.tar.gz'
  const first = files[0]
  if (files.length === 1 && first && isDirectoryItem(first)) {
    const base =
      first.name ||
      (first.path?.split('/').filter(Boolean).pop()) ||
      'download'
    return `${base}${ext}`
  }
  if (first?.path) {
    const parts = first.path.split('/').filter(Boolean)
    if (parts.length >= 2) {
      return `${parts.at(-2)}${ext}`
    }
    if (parts.length === 1) {
      return `${parts[0]}${ext}`
    }
  }
  return `download${ext}`
}

/**
 * Range-based fetch; updates downloadManager progress for downloadId.
 * Resolves to null when the download was cancelled.
 */
async function chunkedRangeDownloadToBlob(
  baseUrl: string,
  fileSize: number,
  chunkSize: number,
  downloadId: number,
  abortController: AbortController,
): Promise<Blob | null> {
  if (!Number.isFinite(fileSize) || fileSize <= 0) {
    throw new Error('Invalid file size for chunked download')
  }
  const chunks: ArrayBuffer[] = []
  let offset = 0
  let loaded = 0
  /** May be corrected from Content-Range when the listing size disagrees with the file on disk. */
  let totalSize = fileSize

  while (offset < totalSize) {
    const downloadItem = downloadManager.findById(downloadId)
    if (downloadItem?.status === 'cancelled') {
      return null
    }
    const end = Math.min(offset + chunkSize - 1, totalSize - 1)
    const rangeHeader = `bytes=${offset}-${end}`
    const response = await fetch(baseUrl, {
      ...shareDownloadFetchInit('GET', { Range: rangeHeader }),
      signal: abortController.signal,
    })
    if (!response.ok && response.status !== 206) {
      const body = (await readDownloadErrorBody(response)).trim()
      const fromHttp =
        body ||
        [response.statusText, `HTTP ${response.status}`].filter(Boolean).join(' ').trim()
      throw new Error(fromHttp || 'Request failed')
    }
    if (!response.body) {
      throw new Error(
        [response.statusText, `HTTP ${response.status}`].filter(Boolean).join(' ').trim() ||
          'No response body'
      )
    }
    if (response.status === 206) {
      const fromCr = totalFromContentRange(response.headers.get('Content-Range'))
      if (fromCr > 0) {
        totalSize = fromCr
        const dl = downloadManager.findById(downloadId)
        if (dl) {
          dl.size = fromCr
        }
      }
    } else if (response.status === 200) {
      const clFull = response.headers.get('Content-Length')
      if (clFull) {
        const n = Number.parseInt(clFull, 10)
        if (Number.isFinite(n) && n > 0) {
          totalSize = n
          const dl = downloadManager.findById(downloadId)
          if (dl) {
            dl.size = n
          }
        }
      }
    }
    const cl = response.headers.get('Content-Length')
    let expectedChunkSize = end - offset + 1
    if (cl) {
      const n = Number.parseInt(cl, 10)
      if (Number.isFinite(n) && n > 0) {
        expectedChunkSize = n
      }
    }
    const reader = response.body.getReader()
    const chunkParts: Uint8Array[] = []
    let chunkLoaded = 0
    let lastProgressUpdate = 0
    const progressUpdateInterval = Math.max(50000, expectedChunkSize / 50)

    try {
      let reading = true
      while (reading) {
        const { done, value } = await reader.read()
        if (done) {
          reading = false
          break
        }
        chunkParts.push(value)
        chunkLoaded += value.length
        const chunkProgress = Math.min(chunkLoaded, expectedChunkSize)
        const totalLoaded = offset + chunkProgress
        if (
          chunkLoaded - lastProgressUpdate >= progressUpdateInterval ||
          chunkLoaded >= expectedChunkSize
        ) {
          downloadManager.updateProgress(downloadId, totalLoaded, totalSize)
          lastProgressUpdate = chunkLoaded
        }
      }
    } catch (readError) {
      const currentDownload = downloadManager.findById(downloadId)
      if ((readError as Error).name === 'AbortError' || (currentDownload?.status === 'cancelled')) {
        downloadManager.setStatus(downloadId, 'cancelled')
        return null
      }
      throw readError
    }
    if (chunkLoaded < expectedChunkSize) {
      throw new Error('Connection closed before the full chunk was received')
    }

    const chunk = new Uint8Array(chunkLoaded)
    let position = 0
    for (const part of chunkParts) {
      chunk.set(part, position)
      position += part.length
    }
    const chunkToUse =
      chunk.byteLength > expectedChunkSize
        ? chunk.slice(0, expectedChunkSize).buffer
        : chunk.buffer

    chunks.push(chunkToUse)
    loaded += expectedChunkSize
    downloadManager.updateProgress(downloadId, loaded, totalSize)
    offset += expectedChunkSize
  }
  return new Blob(chunks, { type: 'application/octet-stream' })
}

function showDownloadPrompt(): void {
  if (!state.prompts.some((prompt) => prompt.name === 'download')) {
    mutations.showPrompt({ name: 'download' })
  }
}

function saveBlob(blob: Blob, fileName: string): void {
  const blobUrl = URL.createObjectURL(blob)
  const link = document.createElement('a')
  link.href = blobUrl
  link.download = fileName
  link.style.display = 'none'
  document.body.appendChild(link)
  link.click()

  setTimeout(() => {
    document.body.removeChild(link)
    URL.revokeObjectURL(blobUrl)
  }, 100)
}

/** Fetches a queued download in chunks and saves it. Cancellation by the user is not an error. */
async function runChunkedDownload(entry: DownloadItem, baseUrl: string, fileSize: number, chunkSize: number): Promise<void> {
  const { id, name } = entry
  downloadManager.setStatus(id, 'downloading')
  showDownloadPrompt()

  const abortController = new AbortController()
  entry.abortController = abortController

  try {
    const blob = await chunkedRangeDownloadToBlob(baseUrl, fileSize, chunkSize, id, abortController)
    if (!blob) {
      return
    }
    saveBlob(blob, name)
    downloadManager.setStatus(id, 'completed')
    const finalSize = downloadManager.findById(id)?.size ?? fileSize
    downloadManager.updateProgress(id, finalSize, finalSize)
    notifyDownloadComplete(name, finalSize)
  } catch (error) {
    if ((error as Error).name === 'AbortError' || downloadManager.findById(id)?.status === 'cancelled') {
      downloadManager.setStatus(id, 'cancelled')
      return
    }
    const message = error instanceof Error ? error.message || 'Unknown error' : String(error)
    downloadManager.setError(id, message)
    notifyDownloadError(name, message)
    throw error
  }
}

function chunkSizeBytes(): number {
  const chunkSizeMb = state.user?.fileLoading?.downloadChunkSizeMb || 0
  if (chunkSizeMb === 0) {
    throw new Error('Chunked download is disabled (chunk size is 0)')
  }
  return chunkSizeMb * 1024 * 1024
}

async function downloadChunkedArchive(
  url: string,
  format: ArchiveFormat,
  files: DownloadFile[],
  filePaths: string[],
  source: string | null,
  shareHash: string,
): Promise<void> {
  const chunkSize = chunkSizeBytes()
  const fileName = archiveDisplayFileName(format, files)
  const sizeProbeMessage = 'Could not determine archive size for chunked download'
  const { size: fileSize, token } = await resolveDownloadContentLength(url).catch((error: Error) => {
    notifyDownloadError(fileName, error.message || sizeProbeMessage)
    throw error
  })
  if (!fileSize || fileSize <= 0) {
    notifyDownloadError(fileName, sizeProbeMessage)
    throw new Error(sizeProbeMessage)
  }

  const baseUrl = appendArchiveTokenToUrl(url, token)

  const stub = {
    name: fileName,
    path: filePaths[0],
    source: source || '',
    size: fileSize,
    isDir: false,
  }
  const entry = downloadManager.findById(downloadManager.add(stub, shareHash))
  if (!entry) {
    return
  }
  entry.archiveFormat = format
  entry.archiveFiles = files
  await runChunkedDownload(entry, baseUrl, fileSize, chunkSize)
}

async function downloadChunked(file: DownloadFile, shareHash: string): Promise<void> {
  const chunkSize = chunkSizeBytes()

  // Extract filename from path if name is not available
  const fileName = file.name || file.path?.split('/').pop() || 'download'
  const params = {
    file: file.path,
    ...(shareHash && { hash: shareHash }),
    ...(!shareHash && file.source && { source: file.source }),
    sessionId: state.sessionId
  }

  const apiPath = getApiPath("resources/download", params, false, shareHash !== "")
  const baseUrl = window.origin + apiPath

  let fileSize = Number(file.size)

  try {
    const { size: serverLen } = await resolveDownloadContentLength(baseUrl)
    if (Number.isFinite(serverLen) && serverLen > 0) {
      fileSize = serverLen
    }
  } catch (error) {
    const { name, message } = error as Error
    if (name !== 'AbortError') {
      notifyDownloadError(fileName, message || 'Could not determine file size for chunked download')
    }
    throw error
  }
  if (!Number.isFinite(fileSize) || fileSize <= 0) {
    const sizeError = 'Could not determine file size for chunked download'
    notifyDownloadError(fileName, sizeError)
    throw new Error(sizeError)
  }

  const entry = downloadManager.findById(downloadManager.add({ ...file, size: fileSize }, shareHash))
  if (!entry) {
    return
  }

  await runChunkedDownload(entry, baseUrl, fileSize, chunkSize)
}

/**
 * Uploads a file, one chunk of it, or creates a folder.
 * The returned promise exposes the active `xhr` and an `abort` for the whole operation.
 */
export function post(
  source: string | undefined,
  path: string,
  content: string | Blob = "",
  overwrite = false,
  onupload?: (percent: number) => void,
  headers: UploadHeaders = {},
  isDir = false,
  onsent?: () => void,
): UploadRequest {
  assertSource(source)
  try {
    const apiPath = getApiPath("resources", {
      path: path,
      source: source,
      override: overwrite,
      ...(isDir && { isDir: 'true' })
    });

    const opState: { xhr: XMLHttpRequest | null; aborted: boolean } = { xhr: null, aborted: false };

    const rejectIfAborted = (reject: (reason: Error) => void): boolean => {
      if (!opState.aborted) {
        return false;
      }
      reject(new Error("Upload aborted"));
      return true;
    };

    const startRequest = (isRetry: boolean): Promise<string> =>
      new Promise<string>((resolve, reject) => {
        if (rejectIfAborted(reject)) {
          return;
        }
        const request = createUploadRequest(apiPath, headers, onupload, onsent);
        opState.xhr = request;

        // Session expired mid-upload: renew once and retry the same body.
        const renewAndRetry = async (): Promise<void> => {
          try {
            await renew();
          } catch {
            if (!rejectIfAborted(reject)) {
              reject(reportUploadFailure(request));
            }
            return;
          }
          if (rejectIfAborted(reject)) {
            return;
          }
          try {
            resolve(await startRequest(true));
          } catch (err) {
            reject(err);
          }
        };

        onUploadResponse(request, headers, () => {
          if (request.status >= 200 && request.status < 300) {
            resolve(request.responseText);
          } else if (request.status === 409) {
            reject(conflictError(request));
          } else if (request.status === 401 && !isRetry && !getters.isShare()) {
            void renewAndRetry();
          } else {
            reject(reportUploadFailure(request));
          }
        });

        request.onerror = () => reject(new Error("Network error"));
        request.onabort = () => reject(new Error("Upload aborted"));

        sendUploadBody(request, content, reject, () => rejectIfAborted(reject));
      });

    const uploadPromise: UploadRequest = startRequest(false).then((result) => {
      markDirMetadataItemChanged({ source }, path);
      return result;
    });
    // Preserve .xhr for pause/abort; re-attach after .then() so callers still see it.
    void Object.defineProperty(uploadPromise, "xhr", {
      get: () => opState.xhr,
      enumerable: true,
    });
    // Operation-level abort: stops a pending 401 renew+retry as well as the active XHR.
    uploadPromise.abort = () => {
      opState.aborted = true;
      if (opState.xhr && opState.xhr.readyState !== XMLHttpRequest.DONE) {
        opState.xhr.abort();
      }
    };
    return uploadPromise;
  } catch (err) {
    notify.showError((err as Error).message || "Error posting resource");
    // We are returning a promise, so we should return a rejected promise on error.
    return Promise.reject(err);
  }
}

/** Prefers the message of the first failed item */
function moveCopyError(response: Response, data: ApiErrorBody<MoveCopyResult>): BulkActionError<MoveCopyResult> {
  const failedMessage = data.failed?.map((item) => item.message).find(Boolean)
  const message = failedMessage || data.message || response.statusText || "Error moving/copying resources"
  return new BulkActionError(message, response.status, data)
}

export async function moveCopy(
  items: MoveCopyItem[],
  action: MoveCopyAction = 'copy',
  overwrite = false,
  rename = false
): Promise<MoveCopyResponse> {
  if (items.length === 0) {
    throw new Error('items array is required and must not be empty')
  }

  try {
    // Build request body with proper format
    const requestBody = {
      items: items.map(item => ({
        fromSource: item.fromSource,
        fromPath: item.from,
        toSource: item.toSource,
        toPath: item.to
      })),
      action: action,
      overwrite: overwrite,
      rename: rename
    }

    const apiPath = getApiPath('resources')
    // We use fetch directly here instead of fetchURL because fetchURL throws on non-2xx status,
    // consuming the response body as text. We need to parse the JSON response for 500/207 errors.
    // We need to manually add headers that fetchURL adds.
    const headers = {
      'Content-Type': 'application/json',
      'sessionId': state.sessionId
    }
    const response = await fetch(apiPath, {
      method: 'PATCH',
      headers: headers,
      body: JSON.stringify(requestBody),
      credentials: 'same-origin'
    })
    const data = (await response.json()) as MoveCopyResponse & ApiErrorBody<MoveCopyResult>

    // 200 = all succeeded, 207 = partial success (some succeeded, some failed)
    if (response.status === 200 || response.status === 207) {
      for (const item of items) {
        if (response.status !== 200) {
          invalidateDirMetadataItem({ source: item.fromSource }, item.from)
          invalidateDirMetadataItem({ source: item.toSource }, item.to)
          continue
        }
        if (action === 'move') {
          removeDirMetadataItem({ source: item.fromSource }, item.from)
        }
        if (rename) {
          invalidateDirMetadataItem({ source: item.toSource }, item.to)
        } else {
          markDirMetadataItemChanged({ source: item.toSource }, item.isDir ? `${item.to}/` : item.to)
        }
      }
      return data
    }
    // For other error status codes (like 500), preserve the response data for the caller
    throw moveCopyError(response, data)
  } catch (err) {
    // 500 errors are handled by the caller with the attached data
    if (!(err instanceof HttpError && err.status === 500)) {
      notify.showError((err as Error).message || 'Error moving/copying resources')
    }
    throw err
  }
}

export async function checksum(source: string | undefined, path: string, algo: string): Promise<string | undefined> {
  assertSource(source)
  try {
    if (getters.isShare()) {
      if (!getters.isLoggedIn()) {
        throw new Error('login required to generate checksums')
      }
      const hash = state.shareInfo?.hash
      if (!hash) {
        throw new Error('no share hash provided')
      }
      const params = { path, hash, checksum: algo }
      const res = await fetchURL(getPublicApiPath('resources', params), {
        headers: sharePublicAuthHeaders(hash),
      })
      const data = (await res.json()) as ResourceResponse
      return getObjectProperty(data.checksums, algo)
    }
    const params = {
      path: path,
      source: source,
      checksum: algo
    }
    const apiPath = getApiPath('resources', params)
    const res = await fetchURL(apiPath)
    const data = (await res.json()) as ResourceResponse
    return getObjectProperty(data.checksums, algo)
  } catch (err) {
    notify.showError((err as Error).message || 'Error fetching checksum')
    throw err
  }
}

/**
 * URL to open a file inline in a new browser tab via the download endpoint.
 * Uses inline disposition and respects download permissions and share limits.
 */
export function getOpenFileURL(source: string | undefined, path: string, shareInfo: ShareReference | null = null): string | null {
  if (isMediaFile(path)) {
    return null
  }
  if (shareInfo) {
    return getDownloadURLPublic(shareInfo, [path], true)
  }
  return getDownloadURL(source, path, true)
}

// GET /api/resources/view — inline non-media bytes via viewToken (not download-metered).
export function getRawViewURL(source: string | undefined, path: string, viewToken: string): string {
  assertSource(source)
  if (!viewToken) {
    throw new Error('view token required')
  }
  try {
    const params = {
      source: source,
      file: path,
      viewToken: viewToken,
      sessionId: state.sessionId,
    }
    const apiPath = getApiPath('resources/view', params)
    return window.origin + apiPath
  } catch (err) {
    notify.showError((err as Error).message || 'Error getting view URL')
    throw err
  }
}

// GET /public/api/resources/view
export function getRawViewURLPublic(share: ShareReference, files: string[], viewToken: string): string {
  if (!viewToken) {
    throw new Error('view token required')
  }
  const params = {
    file: files,
    hash: share.hash,
    viewToken: viewToken,
    sessionId: state.sessionId,
  }
  const apiPath = getPublicApiPath('resources/view', params)
  return window.origin + apiPath
}

/**
 * URL for inline viewing. Routes audio/video to /media/stream and other files to /resources/view.
 * @param shareInfo Share context for public routes; null/omitted for authenticated routes.
 */
export function getViewURL(
  source: string | undefined,
  path: string,
  viewToken: string | null | undefined,
  shareInfo: ShareReference | null = null,
  allowDownloadFallback = false,
  mimeOrName = '',
): string | null {
  const typeHint = mimeOrName || path

  if (viewToken) {
    if (isMediaFile(typeHint)) {
      // share streams have no source, getStreamURL checks it for the other routes
      return getStreamURL(source ?? '', path, viewToken)
    }
    if (shareInfo) {
      return getRawViewURLPublic(shareInfo, [path], viewToken)
    }
    return getRawViewURL(source, path, viewToken)
  }
  if (!allowDownloadFallback) {
    return null
  }
  if (shareInfo) {
    return getDownloadURLPublic(shareInfo, [path], true)
  }
  return getDownloadURL(source, path, true)
}

export function getDownloadURL(source: string | undefined, path: string, inline = false, useExternal = false): string {
  assertSource(source)
  try {
    const params = {
      source: source,
      file: path,
      ...(inline && { inline: 'true' })
    }
    const apiPath = getApiPath('resources/download', params)
    if (globalVars.externalUrl && useExternal) {
      return globalVars.externalUrl + apiPath
    }
    return window.origin + apiPath
  } catch (err) {
    notify.showError((err as Error).message || 'Error getting download URL')
    throw err
  }
}

/**
 * Build a preview API URL. Use fetchPreviewImage(url, signal) to load it;
 * pass an AbortSignal so the caller can cancel on navigation or unmount.
 */
export function getPreviewURL(source: string | undefined, path: string, modified: string | undefined): string {
  assertSource(source)
  try {
    const params = {
      path: path,
      key: Date.parse(modified ?? ''), // Use modified date as cache key
      source: source,
      inline: 'true'
    }
    const apiPath = getApiPath('resources/preview', params)
    return window.origin + apiPath
  } catch (err) {
    notify.showError((err as Error).message || 'Error getting preview URL')
    throw err
  }
}

/**
 * Build a text preview API URL. Use fetchTextPreview(url, modified) to load it.
 * Separate from getPreviewURL: the text endpoint returns JSON, not an image.
 */
export function getTextPreviewURL(source: string | undefined, path: string): string {
  assertSource(source)
  try {
    const params = {
      path: path,
      source: source,
      inline: 'true'
    }
    const apiPath = getApiPath('resources/preview/text', params)
    return window.origin + apiPath
  } catch (err) {
    notify.showError((err as Error).message || 'Error getting text preview URL')
    throw err
  }
}

export { createArchive, unarchive } from "./archive.ts";

// ============================================================================
// PUBLIC API ENDPOINTS (hash-based authentication)
// ============================================================================

function getSharePasswordFromStorage(hash: string): string {
  return localStorage.getItem(`sharepass:${hash}`) || "";
}

function sharePublicAuthHeaders(hash: string): Record<string, string> {
  const password = getSharePasswordFromStorage(hash);
  if (!password) {
    return {};
  }
  return { "X-SHARE-PASSWORD": encodeURIComponent(password) };
}

export async function fetchFilesPublic(
  path: string,
  hash: string | null | undefined,
  password = "",
  content = false,
  metadata = false,
  skipExtendedAttrs = false,
  signal?: AbortSignal,
): Promise<ResourceResponse> {
  assertHash(hash)
  const params = {
    path: path,
    hash,
    ...(skipExtendedAttrs && { skipExtendedAttrs: 'true' }),
    ...(content && { content: 'true' }),
    ...(metadata && { metadata: 'true' }),
  }
  const apiPath = getPublicApiPath("resources", params);
  const sharePassword = password || getSharePasswordFromStorage(hash);
  const response = await fetch(apiPath, {
    credentials: "same-origin",
    headers: sharePassword ? { "X-SHARE-PASSWORD": encodeURIComponent(sharePassword) } : {},
    ...(signal && { signal }),
  });
  if (!response.ok) {
    throw await errorFromResponse(response);
  }
  const data = (await response.json()) as ResourceResponse
  const adjusted = adjustedData(data);
  cacheViewTokenFromListing(adjusted);
  return adjusted
}

export function getDownloadURLPublic(share: ShareReference, files: string[], inline = false): string {
  const params = {
    file: files,
    hash: share.hash,
    ...(inline && { inline: 'true' })
  }
  const apiPath = getPublicApiPath("resources/download", params)
  return window.origin + apiPath
}

/** @param size Omit for the default (small). */
export function getPreviewURLPublic(path: string, size?: PreviewSize, viewToken = state.req?.viewToken): string {
  try {
    const params = {
      path: path,
      hash: state.shareInfo.hash,
      inline: 'true',
      ...(size && size !== 'small' && { size: size }),
      ...(viewToken && { viewToken }),
    }
    const apiPath = getPublicApiPath('resources/preview', params)
    return window.origin + apiPath
  } catch (err) {
    notify.showError((err as Error).message || 'Error getting preview URL')
    throw err
  }
}

export function getTextPreviewURLPublic(path: string, viewToken = state.req?.viewToken): string {
  try {
    const params = {
      path: path,
      hash: state.shareInfo.hash,
      inline: 'true',
      ...(viewToken && { viewToken }),
    }
    const apiPath = getPublicApiPath('resources/preview/text', params)
    return window.origin + apiPath
  } catch (err) {
    notify.showError((err as Error).message || 'Error getting text preview URL')
    throw err
  }
}

/** Public share variant of {@link post}, without session renewal */
export function postPublic(
  hash: string | undefined,
  path: string,
  content: string | Blob = "",
  overwrite = false,
  onupload?: (percent: number) => void,
  headers: UploadHeaders = {},
  isDir = false,
  onsent?: () => void,
): UploadRequest {
  assertHash(hash)
  try {
    const apiPath = getPublicApiPath("resources", {
      path: path,
      hash: hash,
      override: overwrite,
      ...(isDir && { isDir: 'true' }),
    });
    const requestHeaders = { ...headers, ...sharePublicAuthHeaders(hash) };
    const request = createUploadRequest(apiPath, requestHeaders, onupload, onsent);
    const promise: UploadRequest = new Promise<string>((resolve, reject) => {
      onUploadResponse(request, requestHeaders, () => {
        if (request.status >= 200 && request.status < 300) {
          resolve(request.responseText);
        } else if (request.status === 409) {
          reject(conflictError(request));
        } else {
          reject(reportUploadFailure(request));
        }
      });
      request.onerror = () => {
        notify.showError("Network error during upload");
        reject(new Error("Network error"));
      };
      request.onabort = () => {
        notify.showError("Upload was aborted");
        reject(new Error("Upload aborted"));
      };
      sendUploadBody(request, content, reject);
    });

    promise.xhr = request;
    promise.then(() => {
      markDirMetadataItemChanged({ isShare: true, hash }, path)
    }).catch(() => { /* upload failed so do nothing */ });
    return promise;
  } catch (err) {
    notify.showError((err as Error).message || "Error posting resource");
    return Promise.reject(err);
  }
}

async function resourceActionPublic(hash: string, path: string, method: "PUT", content: string | Blob): Promise<Response> {
  try {
    const apiPath = getPublicApiPath('resources', { path, hash })
    const response = await fetch(apiPath, {
      method,
      body: content,
      headers: sharePublicAuthHeaders(hash),
    });
    if (!response.ok) {
      throw await errorFromResponse(response);
    }
    return response;
  } catch (err) {
    notify.showError((err as Error).message || 'Error performing resource action')
    throw err
  }
}

export async function putPublic(hash: string, path: string, content: string | Blob = ''): Promise<Response> {
  const result = await resourceActionPublic(hash, path, 'PUT', content)
  markDirMetadataItemChanged({ isShare: true, hash }, path)
  return result
}

export async function bulkDeletePublic(items: BulkDeleteItem[]): Promise<BulkDeleteResponse> {
  if (items.length === 0) {
    throw new Error('items array is required and must not be empty')
  }
  const hash = state.shareInfo.hash;
  if (!hash) {
    throw new Error('share hash is required')
  }
  const params = {
    hash: hash,
    sessionId: state.sessionId
  }
  const apiPath = getPublicApiPath("resources/bulk", params)
  const baseUrl = window.origin + apiPath

  try {
    const response = await fetch(baseUrl, {
      method: 'DELETE',
      headers: {
        'Content-Type': 'application/json',
        ...sharePublicAuthHeaders(hash),
      },
      credentials: 'same-origin',
      body: JSON.stringify(items),
    })

    const data = (await response.json()) as BulkDeleteResponse & ApiErrorBody<BulkDeleteResult>

    if (response.status === 200 || response.status === 207) {
      for (const item of items) {
        if (response.status === 200) {
          removeDirMetadataItem({ isShare: true, hash }, item.path)
        } else {
          invalidateDirMetadataItem({ isShare: true, hash }, item.path)
        }
      }
      return data
    }
    throw new HttpError(data.message || response.statusText, response.status)
  } catch (err) {
    if (err instanceof HttpError) {
      return {
        succeeded: [],
        failed: items.map(item => ({
          source: item.source || '',
          path: item.path,
          message: err.message || 'Delete failed',
        })),
      }
    }
    throw err
  }
}

export async function moveCopyPublic(
  hash: string,
  items: MoveCopyItem[],
  action: MoveCopyAction = 'copy',
  overwrite = false,
  rename = false
): Promise<MoveCopyResponse> {
  if (items.length === 0) {
    throw new Error('items array is required and must not be empty')
  }
  try {
    const requestBody = {
      items: items.map(item => ({
        fromPath: item.from,
        toPath: item.to
      })),
      action: action,
      overwrite: overwrite,
      rename: rename
    }
    const apiPath = getPublicApiPath('resources', { hash: hash })
    const response = await fetch(apiPath, {
      method: 'PATCH',
      headers: {
        'Content-Type': 'application/json',
        ...sharePublicAuthHeaders(hash),
      },
      body: JSON.stringify(requestBody),
    })
    const data = (await response.json()) as MoveCopyResponse & ApiErrorBody<MoveCopyResult>

    if (response.status === 200 || response.status === 207) {
      for (const item of items) {
        if (response.status !== 200) {
          invalidateDirMetadataItem({ isShare: true, hash }, item.from)
          invalidateDirMetadataItem({ isShare: true, hash }, item.to)
          continue
        }
        if (action === 'move') {
          removeDirMetadataItem({ isShare: true, hash }, item.from)
        }
        if (rename) {
          invalidateDirMetadataItem({ isShare: true, hash }, item.to)
        } else {
          markDirMetadataItemChanged({ isShare: true, hash }, item.isDir ? `${item.to}/` : item.to)
        }
      }
      return data
    }
    throw new BulkActionError(data.message || response.statusText, response.status, data)
  } catch (err) {
    if (err instanceof HttpError) {
      console.error(err.message || 'Error moving/copying resources')
    }
    throw err
  }
}
