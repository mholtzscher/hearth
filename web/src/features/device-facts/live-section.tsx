import { Button } from "../../components/button.tsx";
import { Label } from "../../components/label.tsx";
import { Section } from "../../components/section.tsx";
import { StatusChip } from "../../components/status-chip.tsx";
import { Switch } from "../../components/switch.tsx";
import { BUFFER_LIMIT } from "./use-live-facts.ts";
import type { useLiveFacts } from "./use-live-facts.ts";

const tones = {
  connecting: "warning",
  live: "success",
  reconnecting: "warning",
  off: "default",
  closed: "error",
} as const;
export const LiveSection = ({
  state,
  enabled,
  rows,
  delivered,
  malformed,
  segment,
  overflows,
  onEnabledChange,
  onClear,
}: ReturnType<typeof useLiveFacts>) => (
  <Section title="Live stream">
    <div className="flex flex-wrap items-center gap-3">
      <Switch
        id="device-facts-live"
        checked={enabled}
        onCheckedChange={onEnabledChange}
      />
      <Label htmlFor="device-facts-live">Stream live facts</Label>
      <StatusChip status={state.toUpperCase()} tone={tones[state]} />
      <output className="text-muted-foreground text-label">
        {state === "closed" &&
          "Connection closed. Switch streaming on to retry. "}
        {state === "reconnecting" && "Connection lost. Retrying… "}
        {segment > 0 && `Segment ${segment} · ${overflows} overflow gaps`}
      </output>
    </div>
    <p className="text-muted-foreground text-label mt-1.5">
      Each connection or overflow starts a new segment. Missed facts are never
      replayed. This page keeps the latest {BUFFER_LIMIT} arrivals.
    </p>
    <div className="mt-2 flex flex-wrap items-center gap-2">
      <Button
        size="default"
        variant="outline"
        disabled={rows.length === 0}
        onClick={onClear}
      >
        Clear live arrivals
      </Button>
      <span className="text-muted-foreground text-label">
        live arrivals delivered this session: {delivered}
        {malformed > 0 ? ` · ${malformed} malformed skipped` : ""}
      </span>
    </div>
  </Section>
);
