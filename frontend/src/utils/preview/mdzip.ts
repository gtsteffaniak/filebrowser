/** Compressed archive budget; enforce it before buffering, including chunked responses. */
export const MDZIP_PREVIEW_MAX_BYTES = 64 * 1024 * 1024;

export async function readMdzipPreview(response: Response, maxBytes = MDZIP_PREVIEW_MAX_BYTES): Promise<Uint8Array> {
  const advertised = Number(response.headers.get("Content-Length"));
  if (advertised > maxBytes) {
    await response.body?.cancel();
    throw new Error("MDZip preview exceeds the archive size budget");
  }
  const reader = response.body?.getReader();
  if (!reader) throw new Error("MDZip preview has no response body");
  const chunks: Uint8Array[] = [];
  let length = 0;
  try {
    for (;;) {
      const { done, value } = await reader.read();
      if (done) break;
      length += value.byteLength;
      if (length > maxBytes) {
        await reader.cancel();
        throw new Error("MDZip preview exceeds the archive size budget");
      }
      chunks.push(value);
    }
  } finally {
    reader.releaseLock();
  }
  const bytes = new Uint8Array(length);
  let offset = 0;
  for (const chunk of chunks) {
    bytes.set(chunk, offset);
    offset += chunk.byteLength;
  }
  return bytes;
}
