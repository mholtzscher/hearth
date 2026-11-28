import type { ReactNode } from "react";

import { zonedExact } from "../../../lib/zoned-time";
import { StatusDot } from "../../views/controls/status-dot";
import type { ReadReferences } from "../automation-read";
import { automationDurationText } from "../definition-tree";
import type { RunWords } from "../plain-run-wording";
import { PlainPhrase } from "./plain-phrase";

/** How long something took, to the second, or "under a second". */
export const elapsedText = (from: string, to: string): string => {
  const seconds = Math.round((Date.parse(to) - Date.parse(from)) / 1000);
  return seconds < 1
    ? "under a second"
    : automationDurationText(seconds * 1000);
};

export interface RunDetailsTimes {
  started: string;
  /** When it finished, if it has and at a different moment. */
  completed?: string;
  /** Words for the span between them, such as "Waited" for a Wait. */
  spanLabel?: string;
}

const Fact = ({ term, children }: { term: string; children: ReactNode }) => (
  <div className="grid gap-[3px]">
    <dt className="text-label text-muted-foreground">{term}</dt>
    <dd className="m-0">{children}</dd>
  </div>
);

/**
 * A reached node's details: the outcome, the exact time, how Hearth knows,
 * any code, and the exact configured wording, so nothing the card leaves out
 * is lost. Laid out like a view card's Source details.
 */
export const RunDetails = ({
  refs,
  zone,
  words,
  times,
  exact,
}: {
  refs: ReadReferences;
  /** The household's IANA zone; undefined uses this device's. */
  zone: string | undefined;
  words: RunWords;
  times?: RunDetailsTimes;
  /** The node as configured, in the read view's exact wording. */
  exact?: ReactNode;
}) => {
  const completed =
    times?.completed && times.completed !== times.started
      ? times.completed
      : undefined;
  return (
    <dl data-slot="run-details" className="m-0 grid gap-4">
      <Fact term="Outcome">
        <span className="flex items-center gap-1.5">
          <StatusDot tone={words.tone} />
          {words.outcome}
        </span>
      </Fact>
      {times && (
        <Fact term="When">
          <time dateTime={times.started}>
            {zonedExact(times.started, zone)}
          </time>
          {completed && (
            <span className="text-muted-foreground block">
              {times.spanLabel ?? "Took"}{" "}
              {elapsedText(times.started, completed)}
            </span>
          )}
        </Fact>
      )}
      {words.evidence && (
        <Fact term="How Hearth knows">
          <PlainPhrase ctx={refs} phrase={words.evidence} />
        </Fact>
      )}
      {words.code && (
        <Fact term="Code">
          <code className="text-label font-mono">{words.code}</code>
        </Fact>
      )}
      {exact && <Fact term="Configured as">{exact}</Fact>}
    </dl>
  );
};
