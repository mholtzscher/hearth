import { useState } from "react";

import {
  Timeline,
  TimelineEarlierButton,
  TimelineEntry,
  TimelineGroup,
} from "../../../../components/timeline";
import { feedEntries } from "../../bindings/changes";
import type { FeedEntry } from "../../bindings/changes";
import { useMinuteClock } from "../observation";
import type { TimelineRow } from "./lanes";

const Pulses = ({ pulses }: { pulses: NonNullable<FeedEntry["pulses"]> }) => {
  const [firstPulse] = pulses;
  if (!firstPulse) {
    return null;
  }
  const { from: first } = firstPulse;
  const last = Math.max(pulses.at(-1)?.to ?? first, first + 1);
  return (
    <div
      className="bg-gray-2 relative mt-1.5 h-2.5 rounded-xs"
      aria-hidden="true"
    >
      {pulses.map((pulse, index) => (
        <span
          className="absolute inset-y-0 min-w-0.5 rounded-xs bg-(--timeline-color)"
          key={index}
          style={{
            left: `${(100 * (pulse.from - first)) / (last - first)}%`,
            width: `${Math.max(0.6, (100 * (pulse.to - pulse.from)) / (last - first))}%`,
          }}
        />
      ))}
    </div>
  );
};

export const TimelineFeed = ({
  rows,
  windowWords,
}: {
  rows: TimelineRow[];
  windowWords: string;
}) => {
  const [shown, setShown] = useState(12);
  const now = useMinuteClock();
  const entries = feedEntries(
    rows.flatMap((row, index) =>
      row.resource.data?.timeline
        ? [{ label: row.label, data: row.resource.data.timeline, index }]
        : []
    ),
    now
  );
  // Preserve series colors when preceding rows have no history.
  const indices = rows.flatMap((row, index) =>
    row.resource.data?.timeline ? [index] : []
  );
  const visible = entries.slice(0, shown);
  const groups: { key: string; label: string; entries: typeof visible }[] = [];
  for (const entry of visible) {
    let group = groups.at(-1);
    if (!group || group.key !== entry.groupKey) {
      group = { key: entry.groupKey, label: entry.group, entries: [] };
      groups.push(group);
    }
    group.entries.push(entry);
  }
  const hasHistory = rows.some((row) => row.resource.data?.timeline);
  return (
    <Timeline>
      {visible.length === 0 ? (
        <p className="text-label text-muted-foreground py-6">
          {hasHistory
            ? `No changes in the last ${windowWords}`
            : "Historical readings will appear here."}
        </p>
      ) : (
        groups.map((group) => (
          <TimelineGroup key={group.key} heading={group.label}>
            {group.entries.map((entry) => (
              <TimelineEntry
                key={`${entry.row}:${entry.at}`}
                time={{
                  dateTime: new Date(entry.at).toISOString(),
                  text: new Date(entry.at).toLocaleTimeString([], {
                    hour: "numeric",
                    minute: "2-digit",
                  }),
                }}
                color={`var(--chart-${((indices[entry.row] ?? 0) % 8) + 1})`}
                detail={entry.pulses && <Pulses pulses={entry.pulses} />}
              >
                <b className="font-medium">{entry.label}</b>{" "}
                <span className="text-muted-foreground">{entry.text}</span>
              </TimelineEntry>
            ))}
          </TimelineGroup>
        ))
      )}
      {entries.length > shown && (
        <TimelineEarlierButton onClick={() => setShown((n) => n + 12)}>
          Show {entries.length - shown} earlier changes
        </TimelineEarlierButton>
      )}
    </Timeline>
  );
};
