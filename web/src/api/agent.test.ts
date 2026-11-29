import { afterEach, describe, expect, it, vi } from "vitest";

import { loadHistory, streamTurn } from "./agent";

describe("Agent transport", () => {
  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it("parses split SSE frames and preserves the complete artifact definition", async () => {
    const artifact = {
      kind: "hearth.view",
      artifact_id: "view-1",
      definition: { future: { preserved: true } },
    };
    const text = `data: ${JSON.stringify({ type: "view.presented", call_id: "c", artifact })}\r\n\r\ndata: {"type":"turn.finished"}\r\n\r\n`;
    const encoder = new TextEncoder();
    const bytes = encoder.encode(text);
    const stream = new ReadableStream<Uint8Array>({
      start(controller) {
        controller.enqueue(bytes.slice(0, 23));
        controller.enqueue(bytes.slice(23, 75));
        controller.enqueue(bytes.slice(75));
        controller.close();
      },
    });
    const fetcher = vi
      .fn<typeof fetch>()
      .mockResolvedValue(new Response(stream));
    vi.stubGlobal("fetch", fetcher);
    const events: unknown[] = [];
    await streamTurn(
      "conv-1",
      "hello",
      undefined,
      (event) => events.push(event),
      new AbortController().signal
    );
    expect(events).toStrictEqual([
      { type: "view.presented", call_id: "c", artifact },
      { type: "turn.finished" },
    ]);
    const [[, init]] = fetcher.mock.calls;
    expect(JSON.parse(String(init?.body))).toStrictEqual({ text: "hello" });
  });

  it("sends a Question answer with its text", async () => {
    const fetcher = vi
      .fn<typeof fetch>()
      .mockResolvedValue(new Response('data: {"type":"turn.finished"}\n\n'));
    vi.stubGlobal("fetch", fetcher);
    const answer = { call_id: "ask-1", selected: ["lamps"] };
    await streamTurn(
      "conv-1",
      "Lamps only",
      undefined,
      () => null,
      new AbortController().signal,
      answer
    );
    const [[, init]] = fetcher.mock.calls;
    expect(JSON.parse(String(init?.body))).toStrictEqual({
      text: "Lamps only",
      answer,
    });
  });

  it("reads the Question a stored message answers", async () => {
    const answer = { call_id: "ask-1", selected: ["lamps"] };
    vi.stubGlobal(
      "fetch",
      vi.fn<typeof fetch>().mockResolvedValue(
        Response.json({
          messages: [
            {
              message_id: 4,
              role: "user",
              content: "Lamps only",
              answer,
              created_at: "2026-11-28T00:00:00Z",
            },
          ],
        })
      )
    );
    const history = await loadHistory("conv-1");
    expect(history.messages[0]?.answer).toStrictEqual(answer);
  });

  it("rejects malformed history at the transport boundary", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn<typeof fetch>().mockResolvedValue(
        Response.json({
          messages: [
            {
              message_id: "bad",
              role: "assistant",
              content: "",
              created_at: "",
            },
          ],
        })
      )
    );
    await expect(loadHistory("conv-1")).rejects.toThrow(/messages/u);
  });
});
