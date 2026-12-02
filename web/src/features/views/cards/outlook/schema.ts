import { z } from "zod";

import { plainText } from "../../catalog/primitives";
import { typedReading } from "../weather/schema";

export const outlookType = "hearth.dailyoutlook/v1";

const seriesKey = z.string().regex(/^[a-z][a-z0-9_]{0,31}$/u);

export const outlookSchema = z.strictObject({
  label: plainText(120).optional(),
  source: typedReading(outlookType).describe(
    "A daily outlook Entity. The card shows each series' band for each upcoming day."
  ),
  series: z
    .array(seriesKey)
    .min(1)
    .max(8)
    .refine(
      (keys) => new Set(keys).size === keys.length,
      "Series must be distinct."
    )
    .describe(
      "Series keys to show, in order. Defaults to every series in support order."
    )
    .optional(),
  periods: z
    .number()
    .int()
    .min(3)
    .max(8)
    .describe("Days to show. Defaults to every upcoming day.")
    .optional(),
});
