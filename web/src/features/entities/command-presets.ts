/** String list from support.state; malformed entries dropped. */
const stringChoices = (
  support?: Record<string, unknown>,
  key = "choices"
): string[] => {
  const state = support?.state as Record<string, unknown> | undefined;
  const list = state?.[key];
  return Array.isArray(list)
    ? list.filter((choice): choice is string => typeof choice === "string")
    : [];
};

/** Enum-action values belong to trigger support because they constrain the command. */
const enumActionValues = (support?: Record<string, unknown>): string[] => {
  const operations = support?.operations as
    | { trigger?: { values?: unknown } }
    | undefined;
  const values = operations?.trigger?.values;
  return Array.isArray(values)
    ? values.filter((value): value is string => typeof value === "string")
    : [];
};

/** Per-entity numeric-setting bounds, unit, and named choices. */
const numericSettingBounds = (
  support?: Record<string, unknown>
): {
  minimum: number;
  maximum: number;
  unit: string;
  choices: string[];
} => {
  const state = support?.state as
    | { minimum?: unknown; maximum?: unknown; unit?: unknown }
    | undefined;
  return {
    minimum: typeof state?.minimum === "number" ? state.minimum : 0,
    maximum: typeof state?.maximum === "number" ? state.maximum : 100,
    unit: typeof state?.unit === "string" ? state.unit : "",
    choices: stringChoices(support, "choices"),
  };
};

/** Numeric-setting presets: one in-range value plus each named choice. */
const numericSettingPresets = (
  support?: Record<string, unknown>
): { label: string; params: string }[] => {
  const { minimum, maximum, unit, choices } = numericSettingBounds(support);
  const suffix = unit ? ` ${unit}` : "";
  const numeric =
    minimum <= maximum
      ? [
          {
            label: `set ${minimum}${suffix}`,
            params: `{"mode":"value","value":${minimum}}`,
          },
        ]
      : [];
  return [
    ...numeric,
    ...choices.map((choice) => ({
      label: choice,
      params: `{"mode":"choice","choice":${JSON.stringify(choice)}}`,
    })),
  ];
};

const brightnessPresets = (): { label: string; params: string }[] =>
  [0, 50, 100].map((value) => ({
    label: `brightness ${value}%`,
    params: `{"value":${value}}`,
  }));

/** Per-entity color-temperature bounds in mireds; defaults cover the common Zigbee range. */
const colorTempBounds = (
  support?: Record<string, unknown>
): {
  minimum: number;
  maximum: number;
  step: number;
} => {
  const state = support?.state as
    | { minimum?: unknown; maximum?: unknown }
    | undefined;
  const set = (support?.operations as { set?: { step?: unknown } } | undefined)
    ?.set;
  return {
    minimum: typeof state?.minimum === "number" ? state.minimum : 154,
    maximum: typeof state?.maximum === "number" ? state.maximum : 500,
    step: typeof set?.step === "number" && set.step > 0 ? set.step : 1,
  };
};

/** Color-temperature presets (mireds) that satisfy the entity's own support. */
const colorTempPresets = (
  support?: Record<string, unknown>
): { label: string; params: string }[] => {
  const { minimum, maximum, step } = colorTempBounds(support);
  const snap = (value: number) => Math.round(value / step) * step;
  return [minimum, (minimum + maximum) / 2, maximum]
    .map(snap)
    .filter(
      (value, index, all) =>
        value >= minimum && value <= maximum && all.indexOf(value) === index
    )
    .map((value) => ({
      label: `color temp ${value}`,
      params: `{"value":${value}}`,
    }));
};

/** Smallest valid color-temperature set value (mireds): first step multiple at or above minimum. */
const colorTempExample = (support?: Record<string, unknown>): number => {
  const { minimum, maximum, step } = colorTempBounds(support);
  const first = Math.ceil(minimum / step) * step;
  return first <= maximum ? first : minimum;
};

/** Fixed XY coordinate presets: support carries no gamut bounds, so these are
    raw protocol coordinates, not calibrated swatches. */
const colorXYPresets = (): { label: string; params: string }[] => [
  { label: "xy 3125 · 3291", params: '{"x":3125,"y":3291}' },
  { label: "xy 7000 · 3000", params: '{"x":7000,"y":3000}' },
  { label: "xy 1500 · 7000", params: '{"x":1500,"y":7000}' },
];

/** Fixed HS coordinate presets: both coordinates are always required. */
const colorHSPresets = (): { label: string; params: string }[] => [
  { label: "hs 0° · 100%", params: '{"hue":0,"saturation":100}' },
  { label: "hs 120° · 80%", params: '{"hue":120,"saturation":80}' },
  { label: "hs 240° · 50%", params: '{"hue":240,"saturation":50}' },
];

export const presetsFor = (
  type: string | undefined,
  support?: Record<string, unknown>
): { label: string; params: string }[] => {
  switch (type) {
    case "hearth.power/v1": {
      return [
        { label: "power on", params: '{"value":true}' },
        { label: "power off", params: '{"value":false}' },
      ];
    }
    case "hearth.lock/v1": {
      return [
        { label: "lock", params: '{"value":"locked"}' },
        { label: "unlock", params: '{"value":"unlocked"}' },
      ];
    }
    case "hearth.brightness/v1": {
      return brightnessPresets();
    }
    case "hearth.colortemp/v1": {
      return colorTempPresets(support);
    }
    case "hearth.colorxy/v1": {
      return colorXYPresets();
    }
    case "hearth.colorhs/v1": {
      return colorHSPresets();
    }
    case "hearth.colorrgb/v1": {
      return [
        { label: "red", params: '{"red":255,"green":0,"blue":0}' },
        { label: "green", params: '{"red":0,"green":255,"blue":0}' },
        { label: "blue", params: '{"red":0,"green":0,"blue":255}' },
        { label: "white", params: '{"red":255,"green":255,"blue":255}' },
      ];
    }
    case "hearth.enumsetting/v1": {
      return stringChoices(support, "choices").map((choice) => ({
        label: choice,
        params: `{"value":${JSON.stringify(choice)}}`,
      }));
    }
    case "hearth.numericsetting/v1": {
      return numericSettingPresets(support);
    }
    case "hearth.enumaction/v1": {
      return enumActionValues(support).map((value) => ({
        label: value,
        params: `{"name":${JSON.stringify(value)}}`,
      }));
    }
    default: {
      return [];
    }
  }
};

/** Default command operation per Entity type (stateless actions trigger). */
export const defaultOperation = (type: string | undefined): string =>
  type === "hearth.enumaction/v1" ? "trigger" : "set";

export const exampleParams = (
  type: string | undefined,
  support?: Record<string, unknown>
): string => {
  if (type === "hearth.lock/v1") {
    return '{"value":"locked"}';
  }
  if (type === "hearth.brightness/v1") {
    return '{"value":50}';
  }
  if (type === "hearth.colortemp/v1") {
    return `{"value":${colorTempExample(support)}}`;
  }
  if (type === "hearth.colorxy/v1") {
    return '{"x":3125,"y":3291}';
  }
  if (type === "hearth.colorhs/v1") {
    return '{"hue":120,"saturation":80}';
  }
  if (type === "hearth.colorrgb/v1") {
    return '{"red":255,"green":0,"blue":0}';
  }
  if (type === "hearth.enumsetting/v1") {
    return `{"value":${JSON.stringify(stringChoices(support, "choices")[0] ?? "")}}`;
  }
  if (type === "hearth.numericsetting/v1") {
    return `{"mode":"value","value":${numericSettingBounds(support).minimum}}`;
  }
  if (type === "hearth.enumaction/v1") {
    return `{"name":${JSON.stringify(enumActionValues(support)[0] ?? "")}}`;
  }
  return '{"value":true}';
};
