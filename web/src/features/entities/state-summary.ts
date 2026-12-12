import type { Entity } from "../../api/types.ts";
import { outlookType } from "../views/cards/outlook/schema";
import { stateCellText } from "./forecast-summary.ts";
import { currentScales, outlookSummary } from "./outlook-summary.ts";

type StateQuantities = Entity["quantities"];
type StateSummarizer = (
  value: unknown,
  quantities?: StateQuantities
) => string | null;

const numericText = (
  amount: number,
  path: string,
  quantities?: StateQuantities
): string => {
  const quantity = quantities?.[path];
  return quantity
    ? `${amount.toFixed(quantity.fraction_digits)}${quantity.label ? ` ${quantity.label}` : ""}`
    : String(amount);
};

const activeWord = (active: boolean): string =>
  active ? "active" : "inactive";

const summarizeColorXY: StateSummarizer = (value, quantities) => {
  const state = value as { active?: unknown; x?: unknown; y?: unknown };
  if (
    typeof state.active !== "boolean" ||
    typeof state.x !== "number" ||
    typeof state.y !== "number"
  ) {
    return null;
  }
  return `x ${numericText(state.x, "/x", quantities)}, y ${numericText(state.y, "/y", quantities)}, ${activeWord(state.active)}`;
};

const summarizeColorHS: StateSummarizer = (value, quantities) => {
  const state = value as {
    active?: unknown;
    hue?: unknown;
    saturation?: unknown;
  };
  if (
    typeof state.active !== "boolean" ||
    typeof state.hue !== "number" ||
    typeof state.saturation !== "number"
  ) {
    return null;
  }
  return `hue ${numericText(state.hue, "/hue", quantities)}, saturation ${numericText(state.saturation, "/saturation", quantities)}, ${activeWord(state.active)}`;
};

const summarizeColorRGB: StateSummarizer = (value, quantities) => {
  const state = value as {
    active?: unknown;
    red?: unknown;
    green?: unknown;
    blue?: unknown;
  };
  if (
    typeof state.active !== "boolean" ||
    typeof state.red !== "number" ||
    typeof state.green !== "number" ||
    typeof state.blue !== "number"
  ) {
    return null;
  }
  return `RGB ${numericText(state.red, "/red", quantities)}, ${numericText(state.green, "/green", quantities)}, ${numericText(state.blue, "/blue", quantities)}, ${activeWord(state.active)}`;
};

const summarizeColorTemp: StateSummarizer = (value, quantities) => {
  const state = value as { active?: unknown; value?: unknown };
  if (typeof state.active !== "boolean" || typeof state.value !== "number") {
    return null;
  }
  return `${numericText(state.value, "/value", quantities)}, ${activeWord(state.active)}`;
};

const summarizeColorMode: StateSummarizer = (value) =>
  typeof value === "string" ? value : null;

const summarizeBinary: StateSummarizer = (value) => {
  if (typeof value !== "boolean") {
    return null;
  }
  return value ? "True" : "False";
};

const summarizeNumericSensor: StateSummarizer = (value, quantities) =>
  typeof value === "number" ? numericText(value, "", quantities) : null;

const summarizeEnumSetting: StateSummarizer = (value) =>
  typeof value === "string" ? value : null;

const summarizeNumericSetting: StateSummarizer = (value, quantities) => {
  if (typeof value !== "object" || value === null) {
    return null;
  }
  const setting = value as {
    mode?: unknown;
    value?: unknown;
    choice?: unknown;
  };
  if (setting.mode === "value" && typeof setting.value === "number") {
    return numericText(setting.value, "/value", quantities);
  }
  if (setting.mode === "choice" && typeof setting.choice === "string") {
    return setting.choice;
  }
  return null;
};

/** Stateless actions, forecast snapshots, and outlooks never render a State summary. */
const summarizeNever: StateSummarizer = () => null;

const summarizeDefault: StateSummarizer = (value, quantities) =>
  typeof value === "number" ? numericText(value, "", quantities) : null;

const stateSummarizers = new Map<string, StateSummarizer>([
  ["hearth.colorxy/v1", summarizeColorXY],
  ["hearth.colorhs/v1", summarizeColorHS],
  ["hearth.colorrgb/v1", summarizeColorRGB],
  ["hearth.colortemp/v1", summarizeColorTemp],
  ["hearth.colormode/v1", summarizeColorMode],
  ["hearth.binarysensor/v1", summarizeBinary],
  ["hearth.numericsensor/v1", summarizeNumericSensor],
  ["hearth.enumsetting/v1", summarizeEnumSetting],
  ["hearth.numericsetting/v1", summarizeNumericSetting],
  ["hearth.enumaction/v1", summarizeNever],
  ["hearth.hourlyforecast/v1", summarizeNever],
  ["hearth.dailyforecast/v1", summarizeNever],
  [outlookType, summarizeNever],
]);

/** Human-readable State summary with units and mode activity.
    Returns null for types without a summary, malformed values, or stateless
    actions (an effect trigger has no reported State to summarize). */
export const formatStateSummary = (
  type: string | undefined,
  value: unknown,
  quantities?: StateQuantities
): string | null => {
  if (value === null || value === undefined) {
    return null;
  }
  const summarize = type ? stateSummarizers.get(type) : undefined;
  return summarize
    ? summarize(value, quantities)
    : summarizeDefault(value, quantities);
};

/** The facts card's State: a snapshot summary where one exists, with Core's evidence. */
export const stateFact = (data: Entity): string => {
  const { state } = data;
  if (!state) {
    return "null (never observed)";
  }
  const text =
    outlookSummary(
      data.type,
      state.value,
      data.support,
      currentScales(data.quantities)
    ) ?? stateCellText(data.type, state.value);
  return `${text} obs=${state.observation_id} at ${state.observed_at}`;
};
