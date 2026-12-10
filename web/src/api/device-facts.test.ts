// @vitest-environment node
import type { JsMsg } from "nats.ws";
import { describe, expect, it } from "vitest";

import {
  DeviceFactParseError,
  parseDeviceFact,
  parseDeviceFactSubject,
} from "./device-facts";

const ENTITY_ID = "ent_office_air_sensor";
const OBSERVED_AT = "2026-11-09T08:00:00Z";
const EMITTED_AT = "2026-11-09T08:00:01Z";
const FACT_ID = "fct_019a1b2c3d4e7000800000000001";

const headersFor = (msgId: string) => ({
  get: (key: string) => (key === "Nats-Msg-Id" ? msgId : undefined),
  *[Symbol.iterator]() {
    yield ["Nats-Msg-Id", [msgId]] as [string, string[]];
  },
});

const message = (payload: object): JsMsg =>
  ({
    subject: `hearth.v1.core.fact.entity.${ENTITY_ID}.availability.unavailable`,
    data: new TextEncoder().encode(JSON.stringify(payload)),
    info: {
      streamSequence: 7,
      timestampNanos: 1_770_000_000_000_000_000,
      consumer: "hearth-device-facts-test",
      deliveryCount: 1,
    },
    headers: headersFor(FACT_ID),
  }) as unknown as JsMsg;

const payload = (data: Record<string, unknown>) => ({
  id: FACT_ID,
  schema: "urn:hearth:schema:availability-fact:v1",
  emitted_at: EMITTED_AT,
  correlation_id: "cor_office_air",
  causation_id: "hlt_12",
  data: {
    entity_id: ENTITY_ID,
    status: "unavailable",
    previous_status: "available",
    source: "adapter_health",
    reason_code: "device_unreachable",
    receive_order: 12,
    observed_at: OBSERVED_AT,
    ...data,
  },
});

describe(parseDeviceFactSubject, () => {
  it("routes an availability subject to its status variant", () => {
    expect(
      parseDeviceFactSubject(
        `hearth.v1.core.fact.entity.${ENTITY_ID}.availability.unavailable`
      )
    ).toStrictEqual({
      entityId: ENTITY_ID,
      family: "availability",
      variant: "unavailable",
    });
  });

  it("still rejects an unknown family", () => {
    expect(() =>
      parseDeviceFactSubject(
        `hearth.v1.core.fact.entity.${ENTITY_ID}.health.unavailable`
      )
    ).toThrow(DeviceFactParseError);
  });
});

describe(parseDeviceFact, () => {
  it("parses an availability fact with its previous status and reason", () => {
    const fact = parseDeviceFact(message(payload({})), "snapshot");
    expect({
      family: fact.family,
      variant: fact.variant,
      entityId: fact.entityId,
      schema: fact.envelope.schema,
      causationId: fact.envelope.causation_id,
      data: fact.data,
      warnings: fact.warnings,
    }).toStrictEqual({
      family: "availability",
      variant: "unavailable",
      entityId: ENTITY_ID,
      schema: "urn:hearth:schema:availability-fact:v1",
      causationId: "hlt_12",
      data: {
        entity_id: ENTITY_ID,
        status: "unavailable",
        previous_status: "available",
        source: "adapter_health",
        reason_code: "device_unreachable",
        receive_order: 12,
        observed_at: OBSERVED_AT,
      },
      warnings: [],
    });
  });

  it("keeps an absent previous status and an empty reason code unset", () => {
    const fact = parseDeviceFact(
      message(
        payload({
          previous_status: undefined,
          reason_code: "",
        })
      ),
      "live"
    );
    expect(fact.data).toStrictEqual({
      entity_id: ENTITY_ID,
      status: "unavailable",
      source: "adapter_health",
      receive_order: 12,
      observed_at: OBSERVED_AT,
    });
  });

  it("rejects an availability fact with an unknown status", () => {
    expect(() =>
      parseDeviceFact(message(payload({ status: "offline" })), "snapshot")
    ).toThrow(DeviceFactParseError);
  });
});
