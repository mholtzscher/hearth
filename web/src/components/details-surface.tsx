import { XIcon } from "lucide-react";
import { useId, useSyncExternalStore } from "react";
import type { MouseEvent, ReactElement, ReactNode } from "react";

import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogTitle,
  DialogTrigger,
} from "./dialog";
import { Popover, PopoverContent, PopoverTrigger } from "./popover";

const phoneQuery = "(max-width: 720px)";
const subscribePhone = (change: () => void) => {
  const media = window.matchMedia?.(phoneQuery);
  media?.addEventListener("change", change);
  return () => media?.removeEventListener("change", change);
};
const isPhone = () => window.matchMedia?.(phoneQuery).matches ?? false;

/** Whether the viewport is phone-sized (720px or narrower), as details and sheets switch. */
export const usePhoneLayout = () =>
  useSyncExternalStore(subscribePhone, isPhone);

/** An exact local instant with seconds and time zone, as details show evidence times. */
export const detailTime = (instant: string): string =>
  new Date(instant).toLocaleString([], {
    year: "numeric",
    month: "short",
    day: "numeric",
    hour: "numeric",
    minute: "2-digit",
    second: "2-digit",
    timeZoneName: "short",
  });

/**
 * Details kept out of the grid flow (DESIGN.md, Source details): an anchored,
 * non-modal popover at desktop widths and a modal bottom sheet at 720px and
 * below. Escape and Close return focus to the trigger, and following a link
 * inside closes it first.
 */
export const DetailsSurface = ({
  open,
  onOpenChange,
  trigger,
  title,
  description,
  align = "end",
  children,
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  /** The element that opens the details; it receives the trigger props. */
  trigger: ReactElement;
  /** The heading, such as "Reading details". */
  title: ReactNode;
  /** What the details are about, under the heading. */
  description: ReactNode;
  /** Where the popover lines up with its trigger at desktop widths. */
  align?: "start" | "center" | "end";
  children?: ReactNode;
}) => {
  const phone = usePhoneLayout();
  const headingId = useId();
  const descriptionId = useId();
  const descriptionClass = "mt-1.5 mb-[22px] text-muted-foreground";
  const closeOnNavigation = (event: MouseEvent) => {
    // Release the sheet before a route blocker opens its own changes dialog.
    if (event.target instanceof Element && event.target.closest("a[href]")) {
      onOpenChange(false);
    }
  };
  const content = (
    <>
      <header className="flex items-start justify-between gap-5">
        {phone ? (
          <DialogTitle>{title}</DialogTitle>
        ) : (
          <h2 id={headingId} className="text-title m-0">
            {title}
          </h2>
        )}
        <button
          type="button"
          className="hover:bg-gray-3 focus-visible:outline-ring -me-2.5 -mt-2.5 grid size-11 shrink-0 cursor-pointer place-items-center rounded-md focus-visible:outline-2 focus-visible:outline-offset-3"
          aria-label="Close details"
          onClick={() => onOpenChange(false)}
        >
          <XIcon className="size-[18px]" aria-hidden="true" />
        </button>
      </header>
      {phone ? (
        <DialogDescription className={descriptionClass}>
          {description}
        </DialogDescription>
      ) : (
        <p id={descriptionId} className={descriptionClass}>
          {description}
        </p>
      )}
      {children}
    </>
  );
  return phone ? (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogTrigger asChild>{trigger}</DialogTrigger>
      <DialogContent
        placement="bottom"
        data-placement="bottom"
        aria-modal="true"
        onClick={closeOnNavigation}
      >
        {content}
      </DialogContent>
    </Dialog>
  ) : (
    <Popover open={open} onOpenChange={onOpenChange}>
      <PopoverTrigger asChild>{trigger}</PopoverTrigger>
      <PopoverContent
        className="block"
        align={align}
        sideOffset={8}
        collisionPadding={12}
        aria-labelledby={headingId}
        aria-describedby={descriptionId}
        onClick={closeOnNavigation}
      >
        {content}
      </PopoverContent>
    </Popover>
  );
};
