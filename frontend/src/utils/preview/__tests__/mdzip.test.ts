import { describe, expect, it, vi } from "vitest";
import { readMdzipPreview } from "../mdzip.ts";

function response(chunks: number[][], contentLength?: string) {
  const cancel = vi.fn();
  let index = 0;
  const body = new ReadableStream<Uint8Array>({
    pull(controller) {
      const chunk = chunks[index++];
      if (chunk) controller.enqueue(new Uint8Array(chunk));
      else controller.close();
    },
    cancel,
  });
  return { response: new Response(body, { headers: contentLength ? { "Content-Length": contentLength } : {} }), cancel };
}

describe("MDZip preview byte budget", () => {
  it("joins chunks up to the exact budget", async () => {
    const input = response([[1, 2], [3, 4]]);
    expect(await readMdzipPreview(input.response, 4)).toEqual(new Uint8Array([1, 2, 3, 4]));
  });

  it("rejects and cancels an advertised oversized body", async () => {
    const input = response([[1]], "5");
    await expect(readMdzipPreview(input.response, 4)).rejects.toThrow("size budget");
    expect(input.cancel).toHaveBeenCalledTimes(1);
  });

  it.each([undefined, "1"])("enforces the actual byte count with Content-Length %s", async (size) => {
    const input = response([[1, 2], [3, 4], [5], [6]], size);
    await expect(readMdzipPreview(input.response, 4)).rejects.toThrow("size budget");
    expect(input.cancel).toHaveBeenCalledTimes(1);
  });
});
