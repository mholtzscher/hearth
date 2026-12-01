import { z } from "zod";

/** A named band of a reading's scale, starting at from in the delivered unit. */
export const scaleBandSchema = z.object({
  from: z.number(),
  words: z.string().min(1),
  concern: z.enum(["neutral", "normal", "elevated", "high"]),
});
/** Core's resolved scale: a standard expanded to its bands, or the bands an adapter wrote out. */
export const scaleSchema = z.object({
  kind: z.enum(["category", "continuous"]),
  standard: z.string().optional(),
  bands: z.array(scaleBandSchema).min(2),
});
export type Scale = z.infer<typeof scaleSchema>;
export type ScaleBand = z.infer<typeof scaleBandSchema>;
export type ScaleConcern = ScaleBand["concern"];
