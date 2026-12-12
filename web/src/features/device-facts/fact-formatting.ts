import type {
  DeviceFact,
  DeviceFactFamily,
  DeviceFactSnapshot,
  ObservationFactData,
  EntityEventFactData,
} from "../../api/device-facts.ts";
import type { Entity } from "../../api/types.ts";
import type { SnapshotState } from "./use-fact-snapshot.ts";

export type StatusTone = "default" | "success" | "warning" | "error" | "info";

/** HH:MM:SS.mmm from an ISO timestamp; leaves anything unparseable alone. */
export const clockTime = (iso: string): string =>
  iso.length >= 23 && iso[10] === "T" ? iso.slice(11, 23) : iso;

const formatDuration = (ms: number): string => {
  const abs = Math.abs(ms);
  if (abs < 1000) {
    return `${Math.round(abs)}ms`;
  }
  if (abs < 60_000) {
    return `${(abs / 1000).toFixed(abs < 10_000 ? 1 : 0)}s`;
  }
  return `${(abs / 60_000).toFixed(1)}m`;
};

/** Signed gap between two payload timestamps, or "" when either is unparseable. */
export const deltaLabel = (fromIso: string, toIso: string): string => {
  const from = Date.parse(fromIso);
  const to = Date.parse(toIso);
  if (Number.isNaN(from) || Number.isNaN(to)) {
    return "";
  }
  const ms = to - from;
  return `${ms >= 0 ? "+" : "-"}${formatDuration(ms)}`;
};

const isPlainObject = (value: unknown): value is Record<string, unknown> =>
  typeof value === "object" && value !== null && !Array.isArray(value);

export const compactJson = (value: unknown): string => {
  try {
    const text = JSON.stringify(value);
    return text === undefined ? String(value) : text;
  } catch {
    return String(value);
  }
};

const renderBooleanValue = (
  value: unknown,
  whenTrue: string,
  whenFalse: string
): string => {
  if (typeof value !== "boolean") {
    return compactJson(value);
  }
  return value ? whenTrue : whenFalse;
};

const renderNumericSensor = (
  value: unknown,
  unit: string | undefined
): string => {
  if (typeof value !== "number") {
    return compactJson(value);
  }
  return unit ? `${value} ${unit}` : String(value);
};

const renderTextValue = (value: unknown): string => {
  if (typeof value === "string" || typeof value === "number") {
    return String(value);
  }
  return compactJson(value);
};

const renderColorTemperature = (value: unknown): string => {
  if (!isPlainObject(value)) {
    return compactJson(value);
  }
  const active = value.active === true ? " (active)" : " (inactive)";
  return `${String(value.value)} mireds${active}`;
};

const renderColorXy = (value: unknown): string => {
  if (!isPlainObject(value)) {
    return compactJson(value);
  }
  const { x, y } = value;
  if (typeof x !== "number" || typeof y !== "number") {
    return compactJson(value);
  }
  return `x ${x}, y ${y} (10*-4)`;
};

const renderColorHs = (value: unknown): string => {
  if (!isPlainObject(value)) {
    return compactJson(value);
  }
  const { hue, saturation } = value;
  if (typeof hue !== "number" || typeof saturation !== "number") {
    return compactJson(value);
  }
  return `hue ${hue}°, saturation ${saturation}%`;
};

const renderNumericSetting = (
  value: unknown,
  unit: string | undefined
): string => {
  if (!isPlainObject(value)) {
    return compactJson(value);
  }
  if (value.mode === "choice") {
    return String(value.choice);
  }
  if (value.mode !== "value") {
    return compactJson(value);
  }
  const rendered =
    typeof value.value === "number"
      ? String(value.value)
      : compactJson(value.value);
  return unit ? `${rendered} ${unit}` : rendered;
};

/** A best-effort, single-line rendering of an Observation value, selected by the
    enriched Entity type. Falls back to compact JSON whenever the shape is not
    the one the type implies: the payload is authoritative, this is only a view. */
const OBSERVATION_RENDERERS: Record<
  string,
  (value: unknown, unit: string | undefined) => string
> = {
  "hearth.power/v1": (value) => renderBooleanValue(value, "On", "Off"),
  "hearth.binarysensor/v1": (value) =>
    renderBooleanValue(value, "True", "False"),
  "hearth.temperature/v1": (value) =>
    typeof value === "number" ? `${value} mCel` : compactJson(value),
  "hearth.numericsensor/v1": (value, unit) => renderNumericSensor(value, unit),
  "hearth.brightness/v1": (value) =>
    typeof value === "number" ? `${value}%` : compactJson(value),
  "hearth.colormode/v1": (value) => renderTextValue(value),
  "hearth.enumsetting/v1": (value) => renderTextValue(value),
  "hearth.colortemp/v1": (value) => renderColorTemperature(value),
  "hearth.colorxy/v1": (value) => renderColorXy(value),
  "hearth.colorhs/v1": (value) => renderColorHs(value),
  "hearth.numericsetting/v1": (value, unit) =>
    renderNumericSetting(value, unit),
};

export const renderObservationValue = (
  value: unknown,
  entityType: string | undefined,
  unit: string | undefined
): string => {
  const renderer = entityType ? OBSERVATION_RENDERERS[entityType] : undefined;
  if (!renderer) {
    return compactJson(value);
  }
  return renderer(value, unit);
};

/** numericsensor support carries a display unit under support.state.unit. */
export const entityUnit = (entity: Entity): string | undefined => {
  const { support } = entity;
  if (!isPlainObject(support)) {
    return undefined;
  }
  const { state } = support;
  if (!isPlainObject(state)) {
    return undefined;
  }
  const { unit } = state;
  return typeof unit === "string" && unit.length > 0 ? unit : undefined;
};

export const sourceTimeOf = (fact: DeviceFact): string =>
  fact.family === "observation"
    ? (fact.data as ObservationFactData).adapter_received_at
    : (fact.data as EntityEventFactData).reported_at;

export const snapshotChipText = (
  state: SnapshotState,
  meta: DeviceFactSnapshot | null,
  retained: number
): string => {
  if (state === "reading") {
    return "reading…";
  }
  if (state === "error") {
    return "error";
  }
  if (!meta) {
    return "not read";
  }
  return `${clockTime(meta.readAt)} · ${retained} retained`;
};

export const snapshotTone = (state: SnapshotState): StatusTone => {
  if (state === "error") {
    return "error";
  }
  if (state === "reading") {
    return "warning";
  }
  if (state === "ready") {
    return "success";
  }
  return "default";
};

export const familyTone = (family: DeviceFactFamily): StatusTone =>
  family === "entity-event" ? "info" : "default";
