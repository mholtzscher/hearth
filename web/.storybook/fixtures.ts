import type { Entity, Quantity } from "../src/api/types";
import type {
  ViewDefinition,
  ViewElement,
} from "../src/features/views/catalog";
import { playingTrack } from "./media-player-fixtures";

/** Synthetic household data, not captured device compatibility evidence. */
export const fixtureNow = "2026-11-09T10:00:30Z";
export const observedAt = "2026-11-09T10:00:00Z";
export const entityId = (number: number) =>
  `ent_019a3e6a-4111-7000-8000-${String(number).padStart(12, "0")}`;
export const deviceId = (number: number) =>
  `dev_019a3e6a-4111-7000-8000-${String(number).padStart(12, "0")}`;
const source = <T extends string>(number: number, entity_type: T) => ({
  kind: "entity-state" as const,
  entity_id: entityId(number),
  entity_type,
});
const temperature = (n: number) => source(n, "hearth.temperature/v1");
const numeric = (n: number) => source(n, "hearth.numericsensor/v1");
const power = (n: number) => source(n, "hearth.power/v1");
const door = source(1, "hearth.binarysensor/v1");
const speed = (n: number) => source(n, "hearth.speed/v1");
const quantity = (
  unit: string,
  label = unit,
  fraction_digits = 1,
  range?: Quantity["range"]
): Quantity => ({ unit, label, fraction_digits, ...(range ? { range } : {}) });

const entity = (
  number: number,
  type: string,
  name: string,
  value: unknown,
  options: {
    device?: number;
    quantity?: Quantity;
    quantities?: Record<string, Quantity>;
    writable?: boolean;
    support?: Record<string, unknown>;
  } = {}
): Entity => ({
  id: entityId(number),
  device_id: deviceId(options.device ?? 3),
  adapter_id: "adapter_storybook",
  adapter_name: name,
  name_override: null,
  name,
  type: `hearth.${type}/v1`,
  enabled: true,
  availability: {
    status: "available",
    source: "adapter",
    since: observedAt,
    evidence_at: observedAt,
  },
  support: {
    state: structuredClone(options.support ?? {}),
    operations: options.writable ? { set: {} } : {},
  },
  quantities: structuredClone(
    options.quantities ??
      (options.quantity ? { "": options.quantity } : undefined)
  ),
  state: {
    value: structuredClone(value),
    observation_id: `obs_story_${number}`,
    adapter_received_at: observedAt,
    observed_at: observedAt,
  },
});

const forecast = (number: number, daily: boolean): Entity => {
  const periods = Array.from({ length: daily ? 7 : 12 }, (_, index) => {
    const date = new Date(fixtureNow);
    date.setMinutes(0, 0, 0);
    if (daily) {
      date.setDate(date.getDate() + index);
    } else {
      date.setHours(date.getHours() + index);
    }
    return {
      starts_at: date.toISOString(),
      ...(daily
        ? {
            date: `${date.getFullYear()}-${String(date.getMonth() + 1).padStart(2, "0")}-${String(date.getDate()).padStart(2, "0")}`,
            temperature_min: 5 + index,
            temperature_max: 12 + index,
          }
        : { temperature: 9 + index / 2 }),
      condition: index % 3 === 0 ? "rain" : "partly-cloudy-day",
      summary: index % 3 === 0 ? "Light rain" : "Clearing",
      precipitation_probability: index % 3 === 0 ? 70 : 20,
    };
  });
  const quantities: Record<string, Quantity> = {};
  for (const [index, period] of periods.entries()) {
    for (const [key, value] of Object.entries(period)) {
      if (typeof value === "number") {
        quantities[`/periods/${index}/${key}`] = key.startsWith("temperature")
          ? quantity("Cel", "°C", 0)
          : quantity("%", "%", 0);
      }
    }
  }
  return entity(
    number,
    daily ? "dailyforecast" : "hourlyforecast",
    daily ? "Daily forecast" : "Hourly forecast",
    { periods },
    { quantities }
  );
};

type Band = NonNullable<Quantity["scale"]>["bands"][number];
const bands = (
  rows: [from: number, words: string, concern: Band["concern"]][]
): Band[] => rows.map(([from, words, concern]) => ({ from, words, concern }));

/** AccuWeather's pollen and mold levels, as the adapter writes them out. */
export const pollenBands = bands([
  [1, "Low", "normal"],
  [2, "Moderate", "elevated"],
  [3, "High", "elevated"],
  [4, "Very high", "high"],
  [5, "Extreme", "high"],
]);
/** AccuWeather's air-quality levels. */
export const airQualityBands = bands([
  [1, "Good", "normal"],
  [2, "Moderate", "elevated"],
  [3, "Unhealthy for sensitive groups", "elevated"],
  [4, "Unhealthy", "high"],
  [5, "Very unhealthy", "high"],
  [6, "Hazardous", "high"],
]);
export const usAqiBands = bands([
  [0, "Good", "normal"],
  [51, "Moderate", "elevated"],
  [101, "Unhealthy for sensitive groups", "elevated"],
  [151, "Unhealthy", "high"],
  [201, "Very unhealthy", "high"],
  [301, "Hazardous", "high"],
]);
export const whoUvBands = bands([
  [0, "Low", "normal"],
  [3, "Moderate", "elevated"],
  [6, "High", "elevated"],
  [8, "Very high", "high"],
  [11, "Extreme", "high"],
]);
const epaPm25Bands = bands([
  [0, "Good", "normal"],
  [9.1, "Moderate", "elevated"],
  [35.5, "Unhealthy for sensitive groups", "elevated"],
  [55.5, "Unhealthy", "high"],
  [125.5, "Very unhealthy", "high"],
  [225.5, "Hazardous", "high"],
]);
/** A written-out continuous scale with no concern: soil is simply dry or wet. */
const soilBands = bands([
  [0, "Dry", "neutral"],
  [20, "Moist", "neutral"],
  [60, "Wet", "neutral"],
]);

/** One series of a synthetic daily outlook, with a value (and count) per day. */
export interface OutlookSeriesFixture {
  key: string;
  name: string;
  /** The scale as Core resolves it into each cell's quantity metadata. */
  scale: NonNullable<Quantity["scale"]>;
  /** A continuous series' unit label and digits; a category level has neither. */
  label?: string;
  fraction?: number;
  /** A continuous series' declared maximum. */
  maximum?: number;
  /** One per day; null leaves the cell absent. */
  values: (number | null)[];
  /** One per day; null leaves that day's count absent. */
  counts?: (number | null)[];
}

/**
 * A daily outlook Entity starting on the Storybook clock's local today.
 * Metadata is per present cell, as Core returns it.
 */
export const outlookEntity = (
  number: number,
  name: string,
  items: OutlookSeriesFixture[]
): Entity => {
  const ranges = items.map((item) => {
    const category = item.scale.kind === "category";
    return {
      unit: category ? "1" : item.label || "index",
      minimum: category ? item.scale.bands[0].from : 0,
      maximum:
        item.maximum ??
        item.scale.bands.at(-1)?.from ??
        item.scale.bands.length,
    };
  });
  const series = items.map((item, index) => ({
    key: item.key,
    name: item.name,
    unit: ranges[index].unit,
    quantity_kind:
      item.scale.kind === "category" ? "category_level" : "index_value",
    minimum: ranges[index].minimum,
    maximum: ranges[index].maximum,
    scale: item.scale.standard
      ? { standard: item.scale.standard }
      : { kind: item.scale.kind, bands: item.scale.bands },
    ...(item.counts
      ? {
          detail: {
            name: "Count",
            unit: "/m³",
            quantity_kind: "allergen_concentration",
            minimum: 0,
            maximum: 1_000_000,
          },
        }
      : {}),
  }));
  const quantities: Record<string, Quantity> = {};
  const length = Math.max(...items.map((item) => item.values.length));
  const periods = Array.from({ length }, (_, index) => {
    const date = new Date(fixtureNow);
    date.setDate(date.getDate() + index);
    const values: Record<string, number> = {};
    const details: Record<string, number> = {};
    for (const [at, item] of items.entries()) {
      const value = item.values[index];
      if (value === null || value === undefined) {
        continue;
      }
      values[item.key] = value;
      quantities[`/periods/${index}/values/${item.key}`] = {
        ...quantity(ranges[at].unit, item.label ?? "", item.fraction ?? 0, {
          minimum: ranges[at].minimum,
          maximum: ranges[at].maximum,
        }),
        scale: { ...item.scale, bands: [...item.scale.bands] },
      };
      const count = item.counts?.[index];
      if (count !== null && count !== undefined) {
        details[item.key] = count;
        quantities[`/periods/${index}/details/${item.key}`] = quantity(
          "/m³",
          "/m³",
          0,
          { minimum: 0, maximum: 1_000_000 }
        );
      }
    }
    return {
      date: `${date.getFullYear()}-${String(date.getMonth() + 1).padStart(2, "0")}-${String(date.getDate()).padStart(2, "0")}`,
      values,
      details,
    };
  });
  return entity(
    number,
    "dailyoutlook",
    name,
    { periods },
    {
      quantities,
      support: { series },
    }
  );
};

/**
 * An allergy outlook that peaks on the third day. Mold has no cell on the
 * fourth day, and that day's ragweed has a level but no count.
 */
export const allergyOutlookSeries: OutlookSeriesFixture[] = [
  {
    key: "tree_pollen",
    name: "Tree Pollen",
    scale: { kind: "category", bands: pollenBands },
    values: [2, 2, 3, 2, 1],
    counts: [52, 48, 112, 55, 12],
  },
  {
    key: "grass_pollen",
    name: "Grass Pollen",
    scale: { kind: "category", bands: pollenBands },
    values: [1, 1, 2, 1, 1],
    counts: [4, 9, 22, 8, 3],
  },
  {
    key: "ragweed_pollen",
    name: "Ragweed Pollen",
    scale: { kind: "category", bands: pollenBands },
    values: [3, 4, 5, 4, 2],
    counts: [210, 480, 930, null, 95],
  },
  {
    key: "mold",
    name: "Mold",
    scale: { kind: "category", bands: pollenBands },
    values: [2, 3, 3, null, 2],
    counts: [6100, 9800, 12_400, null, 5200],
  },
  {
    key: "air_quality",
    name: "Air Quality",
    scale: { kind: "category", bands: airQualityBands },
    values: [1, 2, 3, 2, 1],
  },
];

/** A numeric sensor that declares a scale: the support names it, Core resolves it. */
const scaledEntity = (
  number: number,
  name: string,
  value: number,
  options: {
    unit: string;
    label?: string;
    fraction?: number;
    minimum: number;
    maximum: number;
    declared: Record<string, unknown>;
    resolved: NonNullable<Quantity["scale"]>;
  }
): Entity =>
  entity(number, "numericsensor", name, value, {
    device: 5,
    quantity: {
      unit: options.unit,
      label: options.label ?? "",
      fraction_digits: options.fraction ?? 0,
      range: { minimum: options.minimum, maximum: options.maximum },
      scale: options.resolved,
    },
    support: {
      minimum: options.minimum,
      maximum: options.maximum,
      unit: options.unit,
      scale: options.declared,
    },
  });

const categoryEntity = (
  number: number,
  name: string,
  level: number,
  levels: Band[]
): Entity =>
  scaledEntity(number, name, level, {
    unit: "1",
    minimum: 1,
    maximum: levels.length,
    declared: { kind: "category", bands: levels },
    resolved: { kind: "category", bands: levels },
  });

/** A new mutable household for every story; Command effects never cross stories. */
export const createEntities = (): Entity[] => {
  const ranged = (unit: string, max: number, label = unit, fraction = 1) =>
    quantity(unit, label, fraction, { minimum: 0, maximum: max });
  const numericEntity = (
    n: number,
    name: string,
    value: number,
    unit: string,
    max: number,
    device = 3
  ) =>
    entity(n, "numericsensor", name, value, {
      device,
      quantity: ranged(unit, max),
      support: { minimum: 0, maximum: max, unit },
    });
  return [
    entity(1, "binarysensor", "Front door", false),
    entity(2, "power", "Porch light", true, { writable: true }),
    entity(3, "power", "Office fan", true, { writable: true }),
    entity(4, "power", "Office plug", false, { device: 4, writable: true }),
    numericEntity(6, "Electrical power", 7.9, "W", 10_000, 4),
    numericEntity(7, "Total energy", 2.55, "kWh", 10_000, 4),
    entity(10, "enumsetting", "Thermostat mode", "auto", {
      support: { choices: ["heat", "cool", "auto"] },
      writable: true,
    }),
    entity(11, "colormode", "Lamp color mode", "hs", { device: 2 }),
    entity(
      12,
      "colorhs",
      "Lamp color",
      { active: true, hue: 210, saturation: 64 },
      {
        device: 2,
        writable: true,
        quantities: {
          "/hue": quantity("deg", "°", 0),
          "/saturation": ranged("%", 100, "%", 0),
        },
      }
    ),
    entity(13, "brightness", "Lamp brightness", 64, {
      device: 2,
      writable: true,
      quantity: ranged("%", 100, "%", 0),
    }),
    entity(14, "power", "Lamp power", true, { device: 2, writable: true }),
    entity(15, "temperature", "Living room", 21.5, {
      quantity: quantity("Cel", "°C"),
    }),
    entity(101, "temperature", "Outdoor temperature", 9.4, {
      quantity: quantity("Cel", "°C"),
    }),
    entity(102, "relativehumidity", "Outdoor humidity", 94, {
      quantity: ranged("%", 100),
    }),
    entity(103, "speed", "Wind speed", 6.3, { quantity: quantity("m/s") }),
    numericEntity(104, "Wind direction", 135, "deg", 360),
    numericEntity(105, "Rain rate", 6.8, "mm/h", 100),
    ...[16.2, 18.6, 22.9, 71.4, 688.1].map((value, index) =>
      numericEntity(
        106 + index,
        [
          "Rain today",
          "Storm rain",
          "Rain this week",
          "Rain this month",
          "Rain this year",
        ][index],
        value,
        "mm",
        1000
      )
    ),
    entity(111, "speed", "Wind gust", 11.2, { quantity: quantity("m/s") }),
    entity(112, "speed", "Maximum gust", 14.8, { quantity: quantity("m/s") }),
    entity(113, "pressure", "Pressure", 1003.2, { quantity: quantity("hPa") }),
    entity(114, "temperature", "Bedroom temperature", 18.2, {
      quantity: quantity("Cel", "°C"),
    }),
    forecast(201, false),
    forecast(202, true),
    outlookEntity(801, "Allergy outlook", allergyOutlookSeries),
    categoryEntity(701, "Tree pollen", 4, pollenBands),
    categoryEntity(702, "Grass pollen", 2, pollenBands),
    categoryEntity(703, "Ragweed pollen", 1, pollenBands),
    categoryEntity(704, "Air quality", 3, airQualityBands),
    scaledEntity(705, "Outdoor AQI", 112, {
      unit: "index",
      minimum: 0,
      maximum: 500,
      declared: { standard: "us_aqi" },
      resolved: { kind: "continuous", standard: "us_aqi", bands: usAqiBands },
    }),
    scaledEntity(706, "UV index", 7, {
      unit: "index",
      minimum: 0,
      maximum: 15,
      declared: { standard: "who_uv" },
      resolved: { kind: "continuous", standard: "who_uv", bands: whoUvBands },
    }),
    scaledEntity(707, "Tomato bed", 38, {
      unit: "%",
      label: "%",
      minimum: 0,
      maximum: 100,
      declared: { kind: "continuous", bands: soilBands },
      resolved: { kind: "continuous", bands: soilBands },
    }),
    scaledEntity(708, "Bedroom PM2.5", 6.2, {
      unit: "µg/m³",
      label: "µg/m³",
      fraction: 1,
      minimum: 0,
      maximum: 500,
      declared: { standard: "epa_pm25_2024" },
      resolved: {
        kind: "continuous",
        standard: "epa_pm25_2024",
        bands: epaPm25Bands,
      },
    }),
    entity(301, "power", "Purifier power", true, { device: 1, writable: true }),
    // The purifier's PM2.5 names EPA's bands, as the Levoit adapter does.
    entity(302, "numericsensor", "PM2.5", 7, {
      device: 1,
      quantity: {
        ...ranged("µg/m³", 500),
        scale: {
          kind: "continuous",
          standard: "epa_pm25_2024",
          bands: epaPm25Bands,
        },
      },
      support: {
        minimum: 0,
        maximum: 500,
        unit: "µg/m³",
        scale: { standard: "epa_pm25_2024" },
      },
    }),
    numericEntity(303, "Filter life", 6, "%", 100, 1),
    entity(304, "enumsetting", "Purifier mode", "manual", {
      device: 1,
      writable: true,
      support: { choices: ["auto", "sleep", "manual"] },
    }),
    entity(305, "enumsetting", "Fan level", "2", {
      device: 1,
      writable: true,
      support: { choices: ["1", "2", "3", "4"] },
    }),
    entity(306, "power", "Purifier display", true, {
      device: 1,
      writable: true,
    }),
    entity(307, "power", "Child lock", false, { device: 1, writable: true }),
    entity(
      401,
      "cover",
      "Garage door",
      { position: 0, motion: "idle" },
      {
        support: {},
        quantities: { "/position": ranged("%", 100, "%", 0) },
      }
    ),
    {
      ...entity(
        501,
        "thermostat",
        "Hallway thermostat",
        {
          mode: "heat_cool",
          activity: "heating",
          current_temperature: 68,
          target_temperature_low: 69.8,
          target_temperature_high: 76,
          fan_mode: "Automatic",
          current_humidity: 54,
        },
        {
          quantities: {
            "/current_temperature": quantity("[degF]", "°F"),
            "/target_temperature_low": quantity("[degF]", "°F"),
            "/target_temperature_high": quantity("[degF]", "°F"),
            "/current_humidity": quantity("%", "%", 0),
          },
        }
      ),
      support: {
        state: {
          modes: ["off", "heat", "cool", "heat_cool", "fan_only"],
          fan_modes: ["Automatic", "Speed 1", "Speed 2", "Continuous"],
          temperature_minimum: 10_000,
          temperature_maximum: 32_222,
          humidity_minimum: 0,
          humidity_maximum: 100,
        },
        operations: { set_mode: {}, set_range: {}, set_fan_mode: {} },
      },
    },
    {
      ...entity(601, "mediaplayer", "Living room", playingTrack, {
        quantities: {
          "/volume_percent": quantity("%", "%", 0),
          "/duration_seconds": quantity("s", "s", 0),
          "/position_seconds": quantity("s", "s", 0),
        },
      }),
      support: {
        state: {},
        operations: {
          set_playback: { states: ["idle", "playing", "paused"] },
          set_volume: {},
          set_muted: {},
          next_track: {},
          previous_track: {},
          seek: {},
        },
      },
    },
  ];
};

/** One synthetic Entity, for a component that takes a resolved Entity rather than a source. */
export const fixtureEntity = (
  number: number,
  overrides: Partial<Entity> = {}
): Entity => {
  const found = createEntities().find(
    (candidate) => candidate.id === entityId(number)
  );
  if (!found) {
    throw new Error(`No fixture Entity ${number}`);
  }
  return { ...found, ...structuredClone(overrides) };
};

/** Every current catalog element has a typed, reusable example. */
export const catalogExamples = {
  Stack: {
    type: "Stack",
    props: { gap: "medium" },
    children: ["heading", "note"],
  },
  Grid: { type: "Grid", props: { columns: 2 }, children: ["heading", "note"] },
  Heading: { type: "Heading", props: { text: "House at a glance" } },
  Note: {
    type: "Note",
    props: {
      text: "Synthetic readings. Controls affect only this story's household.",
    },
  },
  Metric: {
    type: "Metric",
    props: {
      label: "Outdoor humidity",
      source: source(102, "hearth.relativehumidity/v1"),
      trend: "24h",
      range: true,
    },
  },
  TimeSeries: {
    type: "TimeSeries",
    props: {
      title: "Temperatures",
      series: [
        {
          label: "Outdoor",
          source: { ...temperature(101), kind: "entity-series", window: "24h" },
        },
        {
          label: "Bedroom",
          source: { ...temperature(114), kind: "entity-series", window: "24h" },
        },
      ],
    },
  },
  State: {
    type: "State",
    props: {
      label: "Front door",
      source: door,
      words: { true: "Open", false: "Closed" },
    },
  },
  ReadingList: {
    type: "ReadingList",
    props: {
      title: "Rooms",
      rows: [
        { label: "Living room", source: temperature(15) },
        {
          label: "Outdoor humidity",
          source: source(102, "hearth.relativehumidity/v1"),
        },
        {
          label: "Front door",
          source: door,
          words: { true: "Open", false: "Closed" },
        },
      ],
    },
  },
  Device: {
    type: "Device",
    props: {
      label: "Hallway lamp",
      device: { kind: "device", device_id: deviceId(2) },
    },
  },
  Cover: {
    type: "Cover",
    props: {
      layout: "card",
      label: "Garage door",
      source: source(401, "hearth.cover/v1"),
    },
  },
  Thermostat: {
    type: "Thermostat",
    props: {
      label: "Hallway thermostat",
      source: source(501, "hearth.thermostat/v1"),
    },
  },
  MediaPlayer: {
    type: "MediaPlayer",
    props: {
      layout: "card",
      label: "Living room",
      source: source(601, "hearth.mediaplayer/v1"),
    },
  },
  WeekGrid: {
    type: "WeekGrid",
    props: { label: "Outdoor temperature", source: temperature(101) },
  },
  Ranking: {
    type: "Ranking",
    props: {
      title: "Temperatures",
      rows: [
        { label: "Outdoor", source: temperature(101) },
        { label: "Bedroom", source: temperature(114) },
      ],
    },
  },
  TimeInRange: {
    type: "TimeInRange",
    props: {
      label: "Bedroom temperature",
      source: temperature(114),
      window: "7d",
      thresholds: [20_000, 22_000],
    },
  },
  PeriodTotals: {
    type: "PeriodTotals",
    props: {
      label: "Front door",
      source: door,
      words: { true: "Open", false: "Closed" },
      period: "day",
      style: "ledger",
    },
  },
  StateTimeline: {
    type: "StateTimeline",
    props: {
      title: "Around the house",
      style: "ledger",
      window: "24h",
      rows: [
        {
          label: "Front door",
          source: door,
          words: { true: "Open", false: "Closed" },
        },
        { label: "Porch light", source: power(2) },
        { label: "Thermostat", source: source(10, "hearth.enumsetting/v1") },
      ],
    },
  },
  WeekPattern: {
    type: "WeekPattern",
    props: {
      label: "Front door",
      source: door,
      words: { true: "Open", false: "Closed" },
    },
  },
  ToggleTile: {
    type: "ToggleTile",
    props: {
      label: "Office plug",
      source: power(4),
      metric: {
        source: numeric(6),
        window: "24h",
        detail: { source: numeric(7), label: "Total energy" },
      },
    },
  },
  ToggleList: {
    type: "ToggleList",
    props: {
      title: "Office",
      all_off: true,
      rows: [
        { label: "Fan", source: power(3) },
        { label: "Plug", source: power(4) },
      ],
    },
  },
  OutsideNow: {
    type: "OutsideNow",
    props: {
      label: "Outside",
      temperature: temperature(101),
      humidity: source(102, "hearth.relativehumidity/v1"),
      wind: speed(103),
      wind_direction: numeric(104),
      rain_rate: numeric(105),
      rain_today: numeric(106),
    },
  },
  Rain: {
    type: "Rain",
    props: {
      label: "Rain",
      rate: numeric(105),
      storm: numeric(107),
      totals: {
        day: numeric(106),
        week: numeric(108),
        month: numeric(109),
        year: numeric(110),
      },
      trend: "24h",
    },
  },
  Wind: {
    type: "Wind",
    props: {
      label: "Wind",
      speed: speed(103),
      gust: speed(111),
      direction: numeric(104),
      max_gust: speed(112),
      trend: "24h",
    },
  },
  Pressure: {
    type: "Pressure",
    props: {
      label: "Pressure",
      source: source(113, "hearth.pressure/v1"),
      trend: "24h",
    },
  },
  Forecast: {
    type: "Forecast",
    props: {
      label: "Next 12 hours",
      source: source(201, "hearth.hourlyforecast/v1"),
      periods: 12,
    },
  },
  Outlook: {
    type: "Outlook",
    props: {
      label: "Allergy outlook",
      source: source(801, "hearth.dailyoutlook/v1"),
    },
  },
  AirPurifier: {
    type: "AirPurifier",
    props: {
      layout: "card",
      label: "Living room purifier",
      power: power(301),
      pm25: numeric(302),
      filter_life: numeric(303),
      mode: source(304, "hearth.enumsetting/v1"),
      fan_level: source(305, "hearth.enumsetting/v1"),
      display: power(306),
      child_lock: power(307),
    },
  },
  Gauge: {
    type: "Gauge",
    props: { label: "Tree pollen", source: numeric(701) },
  },
  GaugeList: {
    type: "GaugeList",
    props: {
      title: "Allergy forecast",
      rows: [
        { label: "Tree", source: numeric(701) },
        { label: "Grass", source: numeric(702) },
        { label: "Ragweed", source: numeric(703) },
        { label: "Air quality", source: numeric(704) },
      ],
    },
  },
} satisfies { [K in ViewElement["type"]]: Extract<ViewElement, { type: K }> };

export const definitionFor = (element: ViewElement): ViewDefinition => ({
  schema_version: 1,
  catalog_version: "hearth.dashboard/v1",
  title: `Example ${element.type}`,
  spec: {
    root: "root",
    elements: {
      root: element,
      ...("children" in element
        ? { heading: catalogExamples.Heading, note: catalogExamples.Note }
        : {}),
    },
  },
});

/** Compositions stay within the real 16-reference limit, rather than bypassing validation. */
export const dashboardDefinition: ViewDefinition = {
  schema_version: 1,
  catalog_version: "hearth.dashboard/v1",
  title: "Morning overview",
  spec: {
    root: "root",
    elements: {
      root: {
        type: "Stack",
        props: { gap: "large" },
        children: ["heading", "note", "readings", "history"],
      },
      heading: catalogExamples.Heading,
      note: catalogExamples.Note,
      readings: {
        type: "Grid",
        props: { columns: 3 },
        children: ["outside", "humidity", "lamp"],
      },
      outside: catalogExamples.OutsideNow,
      humidity: catalogExamples.Metric,
      lamp: catalogExamples.Device,
      history: catalogExamples.TimeSeries,
    },
  },
};

/** The weather composition used to exercise shared live refreshes. */
export const weatherDefinition: ViewDefinition = {
  schema_version: 1,
  catalog_version: "hearth.dashboard/v1",
  title: "Weather",
  spec: {
    root: "root",
    elements: {
      root: {
        type: "Grid",
        props: { columns: 2 },
        children: ["outside", "wind", "rain", "pressure"],
      },
      outside: catalogExamples.OutsideNow,
      wind: catalogExamples.Wind,
      rain: catalogExamples.Rain,
      pressure: catalogExamples.Pressure,
    },
  },
};
