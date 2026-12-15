import {
  CheckIcon,
  CircleAlertIcon,
  ClockIcon,
  OctagonPauseIcon,
  SkipForwardIcon,
} from "lucide-react";
import { useEffect, useState } from "react";

import type { AutomationHistorySummary } from "../../api/types";
import { Button } from "../../components/button";
import { cn } from "../../lib/utils";
import { activityContext, activityDuration } from "./activity-wording";
import type { HistoryRowWords } from "./history-wording";
import { clockTime } from "./plain-run-wording";

const marks = {
  succeeded: [CheckIcon, "text-success"],
  running: [ClockIcon, "text-info"],
  failed: [CircleAlertIcon, "text-destructive"],
  interrupted: [OctagonPauseIcon, "text-warning"],
  skip: [
    SkipForwardIcon,
    "text-muted-foreground group-data-[tone=warn]/entry:text-warning",
  ],
  unknown: [CircleAlertIcon, "text-warning"],
} as const;

const Duration = ({ summary }: { summary: AutomationHistorySummary }) => {
  const running =
    summary.kind === "run" &&
    summary.status === "running" &&
    !!summary.started_at;
  const [now, setNow] = useState(Date.now);
  useEffect(() => {
    if (!running) {
      return;
    }
    const timer = setInterval(() => setNow(Date.now()), 1000);
    return () => clearInterval(timer);
  }, [running]);
  return (
    <span className="text-muted-foreground">
      {activityDuration(summary, now)}
    </span>
  );
};

export const ActivityRow = ({
  summary,
  words,
  day,
  zone,
  entityLabels,
  selected,
  onPress,
}: {
  summary: AutomationHistorySummary;
  words: HistoryRowWords;
  day: string;
  zone: string | undefined;
  entityLabels: ReadonlyMap<string, string> | undefined;
  selected: boolean;
  onPress: () => void;
}) => {
  const outcome = summary.kind === "skip" ? "Skipped" : words.outcome;
  const status = summary.kind === "skip" ? "skip" : summary.status;
  const [Icon, color] =
    marks[words.code && summary.kind === "run" ? "unknown" : status];
  const context = words.code ?? activityContext(summary, entityLabels);
  return (
    <li
      className="group/entry"
      data-slot="timeline-item"
      data-entry-id={summary.id}
      data-tone={words.tone}
    >
      <Button
        aria-pressed={selected}
        className="text-label text-foreground aria-pressed:border-violet/65 aria-pressed:bg-violet-soft/45 aria-pressed:hover:bg-violet-soft/65 grid h-auto min-h-[53px] w-full grid-cols-[1rem_minmax(0,1fr)_auto] items-start gap-x-2 rounded-md border border-transparent px-2 py-1.5 text-left font-normal whitespace-normal"
        onClick={onPress}
        variant="ghost"
      >
        <span className="flex h-5 items-center justify-center">
          <Icon
            aria-hidden="true"
            className={cn(color, "size-4")}
            data-slot="activity-icon"
          />
        </span>
        <span className="min-w-0">
          <span className="sr-only">{day}, </span>
          <span
            data-outcome={outcome}
            className="data-[outcome=Ran]:text-gray-9 font-medium"
          >
            {outcome}
          </span>
          <span
            className="text-caption text-muted-foreground block truncate"
            title={context}
          >
            {words.code ? <code>{context}</code> : context}
          </span>
        </span>
        <span className="text-caption text-gray-9 grid justify-items-end pt-0.5">
          <time dateTime={summary.recorded_at}>
            {clockTime(summary.recorded_at, zone)}
          </time>
          <Duration summary={summary} />
        </span>
      </Button>
    </li>
  );
};
