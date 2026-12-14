import type { ReactNode } from "react";

import {
  Collapsible,
  CollapsiblePanel,
  CollapsibleTrigger,
} from "../../../components/collapsible";
import { zonedExact } from "../../../lib/zoned-time";
import { StatusDot } from "../../views/controls/status-dot";
import type { ReadReferences } from "../automation-read";
import type { RunWords } from "../plain-run-wording";
import { PlainPhrase } from "./plain-phrase";

const elapsedText = (ms: number): string => {
  const minutes = Math.floor(ms / 60_000);
  const remainder = ms % 60_000;
  if (!remainder) {
    return `${minutes} min`;
  }
  const tail = remainder < 1000 ? `${remainder} ms` : `${remainder / 1000} s`;
  return minutes ? `${minutes} min ${tail}` : tail;
};

export interface RunDetailsTimes {
  started: string;
  /** Distinguish this timestamp from an end time in the outcome. */
  showStartLabel?: boolean;
  /** When it finished, if it has and at a different moment. */
  completed?: string;
  /** Elapsed at the flow's current clock tick, only while still running. */
  elapsedMs?: number;
  /** Words for the span between them, such as "Waited" for a Wait. */
  spanLabel?: string;
}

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
  const elapsed = times?.completed
    ? Date.parse(times.completed) - Date.parse(times.started)
    : (times?.elapsedMs ?? 0);
  const technical = words.evidence?.some(
    (part) =>
      typeof part !== "string" &&
      ("expression" in part ||
        "exactCondition" in part ||
        "exactTrigger" in part)
  );
  const evidence = words.evidence && (
    <PlainPhrase ctx={refs} phrase={words.evidence} />
  );
  return (
    <div
      data-slot="run-details"
      className="text-label grid min-w-0 gap-2 [overflow-wrap:anywhere]"
    >
      <p className="flex items-start gap-2 font-medium">
        <span className="mt-1.5 flex shrink-0">
          <StatusDot tone={words.tone} />
        </span>
        {words.outcome}
      </p>
      {!technical && evidence && <p>{evidence}</p>}
      {times && (
        <p className="text-caption text-muted-foreground font-mono">
          {times.showStartLabel && "Started "}
          <time dateTime={times.started}>
            {zonedExact(times.started, zone)}
          </time>
          {elapsed > 0 && (
            <>
              {" · "}
              <span className="whitespace-nowrap">
                {times.spanLabel && `${times.spanLabel} `}
                {elapsedText(elapsed)}
                {times.elapsedMs !== undefined && " elapsed"}
              </span>
            </>
          )}
        </p>
      )}
      {(words.code || technical || exact) && (
        <Collapsible>
          <CollapsibleTrigger className="text-label text-muted-foreground min-h-11">
            Technical details
          </CollapsibleTrigger>
          <CollapsiblePanel>
            <div className="text-caption text-muted-foreground grid gap-2 pt-1 font-mono">
              {words.code && <code>Code: {words.code}</code>}
              {technical && <div>{evidence}</div>}
              {exact && <div>{exact}</div>}
            </div>
          </CollapsiblePanel>
        </Collapsible>
      )}
    </div>
  );
};
