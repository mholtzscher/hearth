import { afterEach, describe, expect, it, vi } from "vitest";

import { openDeviceFacts } from "./device-facts";
import type { DeviceFactEvent } from "./device-facts";

const uuid = "01912345-6789-7abc-8def-0123456789ab";
const reading = {
  body: { disposition: "applied", kind: "reading", value: null },
  entity_id: `ent_${uuid}`,
  received_at: "2026-01-01T00:00:00.123456789Z",
  report_id: `obs_${uuid}`,
  sequence: 42,
};
const occurrence = {
  ...reading,
  body: { kind: "event", name: "button-1" },
  report_id: `evt_${uuid}`,
};

const connect = () => {
  const create = vi.fn<(url: string) => void>();
  const sources: Source[] = [];
  class Source extends EventTarget {
    static CLOSED = 2;
    readyState = 0;
    close = vi.fn<() => void>();
    constructor(url: string) {
      super();
      create(url);
      sources.push(this);
    }
  }
  vi.stubGlobal("EventSource", Source);
  const emit = vi.fn<(event: DeviceFactEvent) => void>();
  const close = openDeviceFacts(emit);
  const [source] = sources;
  const send = (type: string, data: unknown) =>
    source.dispatchEvent(
      new MessageEvent(type, { data: JSON.stringify(data) })
    );
  return { close, create, emit, send, source };
};

describe(openDeviceFacts, () => {
  afterEach(() => {
    localStorage.removeItem("hearth.baseUrl");
    vi.unstubAllGlobals();
  });

  it("uses the selected base and forwards every gap across native retries", () => {
    localStorage.setItem("hearth.baseUrl", "https://example.org/core");
    const { close, create, emit, send, source } = connect();
    send("open", null);
    send("gap", { reason: "connected" });
    send("gap", { reason: "overflow" });
    send("gap", { reason: "overflow" });
    send("error", null);
    send("open", null);
    send("gap", { reason: "connected" });
    source.readyState = 2;
    send("error", null);
    expect(emit.mock.calls).toStrictEqual([
      [{ type: "open" }],
      [{ type: "gap", reason: "connected" }],
      [{ type: "gap", reason: "overflow" }],
      [{ type: "gap", reason: "overflow" }],
      [{ type: "reconnecting" }],
      [{ type: "open" }],
      [{ type: "gap", reason: "connected" }],
      [{ type: "closed" }],
    ]);
    expect(create).toHaveBeenCalledExactlyOnceWith(
      "https://example.org/core/v1/debug/device-facts/stream"
    );
    close();
  });

  it("closes and detaches all listeners", () => {
    const { close, create, emit, send, source } = connect();
    expect(create).toHaveBeenCalledWith("/v1/debug/device-facts/stream");
    close();
    send("fact", reading);
    send("gap", { reason: "connected" });
    send("open", null);
    send("error", null);
    expect(source.close).toHaveBeenCalledOnce();
    expect(emit).not.toHaveBeenCalled();
  });

  it("preserves event and reading bodies and absent versus null predecessors", () => {
    const { close, emit, send } = connect();
    const facts = [
      reading,
      {
        ...reading,
        body: { ...reading.body, previous_value: null, value: false },
      },
      {
        ...reading,
        body: {
          disposition: "unchanged",
          kind: "reading",
          previous_value: { motion: "opening", position: 50 },
          value: { motion: "opening", position: 50 },
        },
      },
      occurrence,
    ];
    for (const fact of facts) {
      send("fact", fact);
    }
    expect(emit.mock.calls).toStrictEqual(
      facts.map((fact) => [{ type: "fact", fact }])
    );
    close();
  });

  it("rejects malformed and legacy frames and continues receiving facts", () => {
    const { close, emit, send, source } = connect();
    source.dispatchEvent(new MessageEvent("fact", { data: "{" }));
    send("gap", { reason: "replay" });
    const invalid = [
      null,
      { data: reading, type: "observation" },
      { ...reading, sequence: 0 },
      { ...reading, sequence: 1.5 },
      { ...reading, sequence: Number.MAX_SAFE_INTEGER + 1 },
      { ...reading, received_at: "yesterday" },
      { ...reading, entity_id: `dev_${uuid}` },
      { ...reading, report_id: "obs_short" },
      { ...reading, report_id: occurrence.report_id },
      { ...occurrence, report_id: reading.report_id },
      { ...occurrence, body: { kind: "event", name: "_bad" } },
      { ...reading, body: { kind: "reading", disposition: "applied" } },
      { ...reading, body: { ...reading.body, disposition: "pending" } },
      { ...reading, body: { ...reading.body, value: [] } },
      { ...reading, body: { ...reading.body, previous_value: [] } },
    ];
    for (const fact of invalid) {
      send("fact", fact);
    }
    expect(emit.mock.calls).toStrictEqual(
      Array.from({ length: invalid.length + 2 }, () => [{ type: "invalid" }])
    );
    send("fact", occurrence);
    expect(emit).toHaveBeenLastCalledWith({ type: "fact", fact: occurrence });
    close();
  });
});
