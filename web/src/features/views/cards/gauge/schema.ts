import { z } from "zod";

import { stateBindingSchema } from "../../bindings/schema";
import { plainText } from "../../catalog/primitives";

/** The most readings one gauge list shows; more belong in another card. */
export const MAX_GAUGE_ROWS = 8;

export const gaugeSchema = z.strictObject({
  source: stateBindingSchema,
  label: plainText(120).optional(),
});

export const gaugeListSchema = z.strictObject({
  title: plainText(120),
  rows: z
    .array(
      z.strictObject({
        source: stateBindingSchema,
        label: plainText(120).optional(),
      })
    )
    .min(2)
    .max(MAX_GAUGE_ROWS)
    .describe("Distinct numeric State fields whose Entities declare a scale."),
});
