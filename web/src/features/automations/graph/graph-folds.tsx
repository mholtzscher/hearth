import { Button } from "../../../components/button";
import { usePhoneLayout } from "../../../components/details-surface";
import { SegmentedControl } from "../../../components/segmented-control";
import type { GraphDetail } from "./graph-fold";
import type { GraphPathTaken } from "./graph-sequence";

/** Phone targets are 44px; the toolbar and fold controls follow it. */
const touchHeight = "max-tablet:h-11";

/**
 * Opens or folds one check or group in place. Its visible word is short; its
 * name says what it opens, since a long graph holds many.
 */
export const FoldButton = ({
  id,
  open,
  name,
  onToggle,
}: {
  /** The fold's id, so focus can return to its control after it redraws. */
  id: string;
  open: boolean;
  /** What it opens or folds, such as the check's text. */
  name: string;
  onToggle: () => void;
}) => (
  <Button
    variant="outline"
    className={touchHeight}
    data-fold-control={id}
    aria-label={`${open ? "Collapse" : "Expand"}: ${name}`}
    aria-expanded={open}
    onClick={onToggle}
  >
    {/* The other word holds the same cell unseen, so the control keeps its size when it flips. */}
    <span
      data-other={open ? "Expand" : "Collapse"}
      className="grid justify-items-center after:invisible after:col-start-1 after:row-start-1 after:content-[attr(data-other)]"
    >
      <span className="col-start-1 row-start-1">
        {open ? "Collapse" : "Expand"}
      </span>
    </span>
  </Button>
);

export interface FoldedSide {
  id: string;
  /** "Yes: close Garage door, wait 30 seconds, then one more check (4 steps)" */
  text: string;
  taken: GraphPathTaken;
}

const sideTone: Record<GraphPathTaken, string> = {
  unknown: "text-gray-9",
  taken: "text-foreground",
  "not-taken": "text-muted-foreground",
};

/**
 * A folded check's sides, one line each. In a Run the side it took keeps full
 * strength and the others go quiet; assistive technology hears which.
 */
export const FoldedSides = ({ sides }: { sides: readonly FoldedSide[] }) => (
  <ul
    data-slot="graph-node-sides"
    className="text-caption m-0 mt-1.5 grid list-none gap-1 p-0"
  >
    {sides.map((side) => (
      <li
        key={side.id}
        data-side-id={side.id}
        data-taken={side.taken}
        className={sideTone[side.taken]}
      >
        {side.text}
        {side.taken !== "unknown" && (
          <span className="sr-only">
            {side.taken === "taken" ? " (taken)" : " (not taken)"}
          </span>
        )}
      </li>
    ))}
  </ul>
);

/**
 * Above the graph, inside its region: the detail level, then Expand all and
 * Collapse all in Summary, a way to where a Run stopped, and a hint in words.
 */
export const FoldToolbar = ({
  detail,
  onDetailChange,
  onOpenAll,
  onFoldAll,
  jump,
  hint,
}: {
  detail: GraphDetail;
  onDetailChange: (detail: GraphDetail) => void;
  onOpenAll: () => void;
  onFoldAll: () => void;
  /** Where a failed, stopped or running Run is, when it has such a place. */
  jump?: { label: string; onJump: () => void };
  hint: string;
}) => {
  const phone = usePhoneLayout();
  return (
    <fieldset
      aria-label="Graph detail"
      data-slot="automation-graph-toolbar"
      className="m-0 mb-4 flex min-w-0 flex-wrap items-center gap-1.5 border-0 p-0"
    >
      <div className="max-tablet:w-[172px] w-[176px] max-w-full">
        <SegmentedControl
          label="Detail"
          value={detail}
          onValueChange={onDetailChange}
          size={phone ? "touch" : "default"}
          options={[
            { value: "summary", label: "Summary" },
            { value: "every-step", label: "Every step" },
          ]}
        />
      </div>
      {detail === "summary" && (
        <>
          <Button
            variant="outline"
            className={`${touchHeight} max-tablet:px-2.5`}
            onClick={onOpenAll}
          >
            Expand all
          </Button>
          <Button
            variant="outline"
            className={`${touchHeight} max-tablet:px-2.5`}
            onClick={onFoldAll}
          >
            Collapse all
          </Button>
        </>
      )}
      {jump && (
        <Button
          variant="outline"
          className={touchHeight}
          data-slot="graph-jump"
          onClick={() => jump.onJump()}
        >
          {jump.label}
        </Button>
      )}
      <p
        data-slot="automation-graph-hint"
        aria-live="polite"
        className="text-label text-muted-foreground m-0"
      >
        {hint}
      </p>
    </fieldset>
  );
};
