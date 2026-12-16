import { useMemo, useState } from "react";

import type { AutomationChanges } from "../../../api/agent";
import { Button } from "../../../components/button";
import { Checkbox } from "../../../components/checkbox";
import type { ReviewDecision } from "../../workspace/use-workspace-draft";
import type { Change } from "../changes";
import type { AutomationDocument } from "../document";
import { reviewChanges } from "./change-review-model";
import type { FlowWords } from "./flow-summaries";
import type { Commit } from "./use-flow-history";

export interface ReviewProps {
  review?: AutomationChanges;
  onReview?: (id: string, decision: ReviewDecision) => void;
  onFocusTarget?: (target?: string) => void;
}

export const useChangeReview = (
  base: AutomationDocument,
  words: FlowWords,
  canEdit: boolean,
  review?: AutomationChanges
) => {
  const [selection, setSelection] = useState<{
    review?: AutomationChanges;
    excluded: Set<Change>;
  }>({ excluded: new Set() });
  const result = useMemo(
    () =>
      review
        ? reviewChanges(
            base,
            review,
            selection.review === review ? selection.excluded : new Set(),
            words
          )
        : null,
    [base, words, review, selection]
  );
  if (!result || !review) {
    return { pending: null, editable: canEdit, document: base };
  }
  return {
    document: result.selected.document,
    editable: false,
    pending: {
      id: review.artifact_id,
      ...result,
      include: (change: Change, checked: boolean) => {
        const excluded = new Set(
          selection.review === review ? selection.excluded : []
        );
        if (checked) {
          excluded.delete(change);
        } else {
          excluded.add(change);
        }
        setSelection({ review, excluded });
      },
    },
  };
};

type Review = NonNullable<ReturnType<typeof useChangeReview>["pending"]>;
export const ReviewBar = ({
  review,
  commit,
  finish,
  focus,
  frozen,
}: {
  review: Review;
  commit: Commit;
  finish: (decision: ReviewDecision) => void;
  focus: (id: string, target: string) => void;
  frozen: boolean;
}) => {
  const { selected, all, rows, summary, include } = review;
  const accept = (result: typeof selected) => {
    if (commit(() => result.document)) {
      finish(
        result.outcomes.filter((item) => item.applied).length === rows.length
          ? "Accepted"
          : "Partly accepted"
      );
    }
  };
  return (
    <section
      className="border-border mb-3 flex max-h-[min(42dvh,320px)] shrink-0 flex-col gap-2 border-b pb-2"
      aria-label="Review changes"
    >
      <div className="min-h-0 overflow-y-auto px-1">
        <h3 className="text-label text-violet-text mb-1 [overflow-wrap:anywhere]">
          {summary}
        </h3>
        <ul className="space-y-1">
          {rows.map((row) => (
            <li className="flex items-start gap-2" key={row.key}>
              <Checkbox
                className="w-11 shrink-0 justify-center"
                size="touch"
                aria-label={`Include ${row.label}`}
                checked={row.checked && row.outcome.applied}
                disabled={row.checked && !row.outcome.applied}
                onCheckedChange={(checked) => include(row.change, checked)}
              />
              <div className="text-label min-w-0 flex-1 [overflow-wrap:anywhere]">
                {row.id ? (
                  <Button
                    variant="ghost"
                    className="h-auto min-h-10 max-w-full justify-start border-0 px-0 text-left whitespace-normal"
                    onClick={() => {
                      if (row.id) {
                        focus(row.id, row.target);
                      }
                    }}
                  >
                    {row.label}
                  </Button>
                ) : (
                  <p className="py-2">{row.label}</p>
                )}
                {row.checked && !row.outcome.applied && (
                  <p className="text-destructive text-caption">
                    Couldn’t apply · {row.outcome.reason}
                  </p>
                )}
              </div>
            </li>
          ))}
        </ul>
      </div>
      <div className="flex flex-wrap items-center gap-1">
        <Button
          size="touch"
          disabled={frozen || !selected.outcomes.some((item) => item.applied)}
          onClick={() => accept(selected)}
        >
          Accept selected
        </Button>
        <Button
          size="touch"
          variant="outline"
          disabled={frozen || !all.outcomes.every((item) => item.applied)}
          onClick={() => accept(all)}
        >
          Accept all
        </Button>
        <Button
          size="touch"
          variant="ghost"
          disabled={frozen}
          onClick={() => finish("Rejected")}
        >
          Reject
        </Button>
      </div>
    </section>
  );
};

export const ReviewDetails = ({
  id,
  review,
}: {
  review: Review | null;
  id: string;
}) =>
  review?.rows
    .filter((row) => row.id === id && row.checked && row.outcome.applied)
    .map((row) => (
      <p
        key={row.key}
        className="text-label text-violet-text [overflow-wrap:anywhere]"
      >
        {row.label}
      </p>
    ));
