/** Shared text-field treatment, including SDK Field validation. */
export const fieldStyles =
  "w-full min-w-0 rounded-md border border-input bg-card px-2 text-label pointer-coarse:text-body font-normal text-foreground transition-colors placeholder:text-muted-foreground disabled:cursor-not-allowed disabled:opacity-50 aria-invalid:border-destructive data-invalid:border-destructive";

export const fieldSizeStyles = {
  default: "h-8 py-1 pointer-coarse:py-0.5",
  touch: "h-11 py-2",
  auto: "h-8 py-1 pointer-coarse:h-11 pointer-coarse:py-2",
};

export type ControlSize = keyof typeof fieldSizeStyles;
