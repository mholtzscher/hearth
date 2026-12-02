import { z } from "zod";

import { airPurifierSchema } from "../cards/air-purifier/schema";
import { coverSchema } from "../cards/cover/schema";
import { deviceSchema } from "../cards/device/schema";
import { forecastSchema } from "../cards/forecast/schema";
import { gaugeListSchema, gaugeSchema } from "../cards/gauge/schema";
import { mediaPlayerSchema } from "../cards/media-player/schema";
import { metricSchema } from "../cards/metric/schema";
import { outlookSchema } from "../cards/outlook/schema";
import { outsideNowSchema } from "../cards/outside-now/schema";
import { periodTotalsSchema } from "../cards/period-totals/schema";
import { pressureSchema } from "../cards/pressure/schema";
import { rainSchema } from "../cards/rain/schema";
import { rankingSchema } from "../cards/ranking/schema";
import { readingListSchema } from "../cards/reading-list/schema";
import { stateTimelineSchema } from "../cards/state-timeline/schema";
import { stateSchema } from "../cards/state/schema";
import { headingSchema, noteSchema } from "../cards/text/schema";
import { thermostatSchema } from "../cards/thermostat/schema";
import { timeInRangeSchema } from "../cards/time-in-range/schema";
import { timeSeriesSchema } from "../cards/time-series/schema";
import { toggleListSchema } from "../cards/toggle-list/schema";
import { toggleTileSchema } from "../cards/toggle-tile/schema";
import { weekGridSchema } from "../cards/week-grid/schema";
import { weekPatternSchema } from "../cards/week-pattern/schema";
import { windSchema } from "../cards/wind/schema";
import { stackSchema, gridSchema } from "../layout/schema";
import { childrenSchema, elementKey, plainText } from "./primitives";

// The view catalog: the only components a definition may name. Each node shape
// is closed, so unknown props or children never reach a renderer.
export const elementSchemas = {
  Stack: z.strictObject({
    type: z.literal("Stack"),
    props: stackSchema,
    children: childrenSchema,
  }),
  Grid: z.strictObject({
    type: z.literal("Grid"),
    props: gridSchema,
    children: childrenSchema,
  }),
  Heading: z.strictObject({ type: z.literal("Heading"), props: headingSchema }),
  Note: z.strictObject({ type: z.literal("Note"), props: noteSchema }),
  Metric: z.strictObject({ type: z.literal("Metric"), props: metricSchema }),
  TimeSeries: z.strictObject({
    type: z.literal("TimeSeries"),
    props: timeSeriesSchema,
  }),
  State: z.strictObject({ type: z.literal("State"), props: stateSchema }),
  ReadingList: z.strictObject({
    type: z.literal("ReadingList"),
    props: readingListSchema,
  }),
  Device: z.strictObject({ type: z.literal("Device"), props: deviceSchema }),
  StateTimeline: z.strictObject({
    type: z.literal("StateTimeline"),
    props: stateTimelineSchema,
  }),
  WeekPattern: z.strictObject({
    type: z.literal("WeekPattern"),
    props: weekPatternSchema,
  }),
  WeekGrid: z.strictObject({
    type: z.literal("WeekGrid"),
    props: weekGridSchema,
  }),
  Ranking: z.strictObject({
    type: z.literal("Ranking"),
    props: rankingSchema,
  }),
  TimeInRange: z.strictObject({
    type: z.literal("TimeInRange"),
    props: timeInRangeSchema,
  }),
  PeriodTotals: z.strictObject({
    type: z.literal("PeriodTotals"),
    props: periodTotalsSchema,
  }),
  ToggleTile: z.strictObject({
    type: z.literal("ToggleTile"),
    props: toggleTileSchema,
  }),
  ToggleList: z.strictObject({
    type: z.literal("ToggleList"),
    props: toggleListSchema,
  }),
  OutsideNow: z.strictObject({
    type: z.literal("OutsideNow"),
    props: outsideNowSchema,
  }),
  Rain: z.strictObject({ type: z.literal("Rain"), props: rainSchema }),
  Wind: z.strictObject({ type: z.literal("Wind"), props: windSchema }),
  Pressure: z.strictObject({
    type: z.literal("Pressure"),
    props: pressureSchema,
  }),
  Forecast: z.strictObject({
    type: z.literal("Forecast"),
    props: forecastSchema,
  }),
  Outlook: z.strictObject({
    type: z.literal("Outlook"),
    props: outlookSchema,
  }),
  AirPurifier: z.strictObject({
    type: z.literal("AirPurifier"),
    props: airPurifierSchema,
  }),
  Cover: z.strictObject({ type: z.literal("Cover"), props: coverSchema }),
  Thermostat: z.strictObject({
    type: z.literal("Thermostat"),
    props: thermostatSchema,
  }),
  MediaPlayer: z.strictObject({
    type: z.literal("MediaPlayer"),
    props: mediaPlayerSchema,
  }),
  Gauge: z.strictObject({ type: z.literal("Gauge"), props: gaugeSchema }),
  GaugeList: z.strictObject({
    type: z.literal("GaugeList"),
    props: gaugeListSchema,
  }),
};
export const elementSchema = z.discriminatedUnion("type", [
  elementSchemas.Stack,
  elementSchemas.Grid,
  elementSchemas.Heading,
  elementSchemas.Note,
  elementSchemas.Metric,
  elementSchemas.TimeSeries,
  elementSchemas.State,
  elementSchemas.ReadingList,
  elementSchemas.Device,
  elementSchemas.StateTimeline,
  elementSchemas.WeekPattern,
  elementSchemas.WeekGrid,
  elementSchemas.Ranking,
  elementSchemas.TimeInRange,
  elementSchemas.PeriodTotals,
  elementSchemas.ToggleTile,
  elementSchemas.ToggleList,
  elementSchemas.OutsideNow,
  elementSchemas.Rain,
  elementSchemas.Wind,
  elementSchemas.Pressure,
  elementSchemas.Forecast,
  elementSchemas.Outlook,
  elementSchemas.AirPurifier,
  elementSchemas.Cover,
  elementSchemas.Thermostat,
  elementSchemas.MediaPlayer,
  elementSchemas.Gauge,
  elementSchemas.GaugeList,
]);
export const definitionSchema = z.strictObject({
  schema_version: z.literal(1),
  catalog_version: z.literal("hearth.dashboard/v1"),
  title: plainText(80),
  spec: z.strictObject({
    root: elementKey,
    elements: z.record(elementKey, elementSchema),
  }),
});
export type ViewDefinition = z.infer<typeof definitionSchema>;
export type ViewElement = z.infer<typeof elementSchema>;
export interface ViewArtifact {
  kind: "hearth.view";
  artifact_id: string;
  definition: unknown;
}
