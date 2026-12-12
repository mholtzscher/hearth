import { headers } from "nats.ws";
import type { JsMsg } from "nats.ws";
import { describe, expect, it } from "vitest";

import example from "../../../contracts/device-facts/v1/observation.json";
import { DeviceFactParseError, parseDeviceFact } from "./device-facts";

const observationMessage = (payload: unknown = example.payload): JsMsg => {
  const published = headers();
  for (const [key, values] of Object.entries(example.headers)) {
    for (const value of values) {
      published.append(key, value);
    }
  }
  return {
    data: new TextEncoder().encode(JSON.stringify(payload)),
    headers: published,
    info: {
      consumer: "snapshot",
      deliveryCount: 1,
      streamSequence: 42,
      timestampNanos: Date.parse(example.brokerStoredAt) * 1e6,
    },
    subject: example.subject,
  } as JsMsg;
};

describe(parseDeviceFact, () => {
  it("reads Core's applied Observation and preserves the previous value in raw data", () => {
    const fact = parseDeviceFact(observationMessage(), "snapshot");
    expect(fact.warnings).toStrictEqual([]);
    expect(fact).toMatchObject({
      brokerStoredAt: example.brokerStoredAt,
      entityId: example.payload.data.entity_id,
      family: "observation",
      id: example.payload.id,
      msgIdHeader: example.payload.id,
      variant: "applied",
    });
    const { previous_value: previousValue, ...data } = example.payload.data;
    expect(fact.envelope).toMatchObject({ ...example.payload, data });
    expect(fact.rawPayload).toStrictEqual(example.payload);
    expect(fact.rawPayload.data).toMatchObject({
      previous_value: previousValue,
    });
  });

  it("warns when the published message ID disagrees with the fact ID", () => {
    const message = observationMessage();
    message.headers?.set("Nats-Msg-Id", "different");
    expect(parseDeviceFact(message, "snapshot").warnings).toStrictEqual([
      `Nats-Msg-Id different does not match envelope id ${example.payload.id}`,
    ]);
  });

  it("rejects an Observation missing its value even with a previous value", () => {
    const data = { ...example.payload.data, value: undefined };
    const message = observationMessage({ ...example.payload, data });
    expect(() => parseDeviceFact(message, "snapshot")).toThrow(
      DeviceFactParseError
    );
  });
});
