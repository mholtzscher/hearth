import { renderElement } from "@ui-sdk/react/primitive";
import type { RenderProp } from "@ui-sdk/react/primitive";
import type { ComponentProps } from "react";

import { cn } from "../lib/utils.ts";

/**
 * The card surface (DESIGN.md, Shapes): 12px corners, a 1px neutral border, and
 * the card background. Development pages use the compact size. View data cards
 * add their title, status, and footer through DataCard.
 */
const Card = ({
  className,
  size = "default",
  render,
  ...props
}: ComponentProps<"div"> & {
  /** `compact` is the denser Development card: 12px padding and 14px text. */
  size?: "default" | "compact";
  /** Replace the default div with an article, section, or fieldset. */
  render?: RenderProp;
}) =>
  renderElement(
    "div",
    {
      "data-slot": "card",
      "data-size": size,
      className: cn(
        "rounded-card border-border bg-card text-card-foreground min-w-0 border",
        size === "compact" ? "text-label p-3" : "p-[18px]",
        className
      ),
      ...props,
    },
    render
  );

export { Card };
