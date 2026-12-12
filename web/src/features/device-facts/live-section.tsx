import { DEVICE_FACT_STREAM } from "../../api/device-facts.ts";
import { Button } from "../../components/button.tsx";
import { ErrorBox } from "../../components/error-box.tsx";
import { Label } from "../../components/label.tsx";
import { Section } from "../../components/section.tsx";
import { StatusChip } from "../../components/status-chip.tsx";
import { Switch } from "../../components/switch.tsx";
import type { StatusTone } from "./fact-formatting.ts";
import { clockTime } from "./fact-formatting.ts";
import type { LiveState } from "./use-live-facts.ts";

const liveChipText = (state: LiveState): string => {
  if (state === "live") {
    return "LIVE";
  }
  if (state === "connecting") {
    return "CONNECTING";
  }
  if (state === "error") {
    return "ERROR";
  }
  return "OFF";
};

const liveTone = (state: LiveState): StatusTone => {
  if (state === "live") {
    return "success";
  }
  if (state === "connecting") {
    return "warning";
  }
  if (state === "error") {
    return "error";
  }
  return "default";
};

const liveStateLine = (
  state: LiveState,
  consumer: string | null,
  frozenAt: string | null
): string => {
  if (state === "connecting") {
    return `Connecting — creating an ephemeral consumer on ${DEVICE_FACT_STREAM}…`;
  }
  if (state === "live") {
    return `Live — ephemeral DeliverNew tail (${consumer ?? "consumer"}), non-durable.`;
  }
  if (state === "error") {
    return "Live stopped on an error; re-enable to start a new ephemeral tail at the current stream end.";
  }
  if (frozenAt) {
    return `Off — view frozen at ${clockTime(frozenAt)}; retained snapshot only.`;
  }
  return "Off — retained snapshot only.";
};

const liveExplanation = (state: LiveState): string => {
  if (state === "connecting") {
    return "A DeliverNew consumer receives only facts published after it is created. Retained history is not replayed to it, so facts published during this moment are not delivered.";
  }
  if (state === "live") {
    return "New facts arrive as the relay publishes them. This consumer keeps no position and is deleted when live is switched off: it offers no recovery, and facts published while live was off are not replayed. A retry stored again past the stream's duplicate window is collapsed here on its stable fct_ id.";
  }
  if (state === "error") {
    return "The ephemeral consumer was deleted when the tail failed. Re-enabling creates a new DeliverNew consumer at the then-current stream end, so nothing published while it was down is replayed to it.";
  }
  return "The table is a bounded read of facts already retained in the stream, newest first. Enabling live adds a separate ephemeral DeliverNew consumer; facts published while live is off appear only after a snapshot refresh.";
};

interface LiveSectionProps {
  liveState: LiveState;
  liveConsumer: string | null;
  frozenAt: string | null;
  liveCount: number;
  delivered: number;
  malformed: number;
  error: Error | null;
  onEnabledChange: (next: boolean) => void;
  onClear: () => void;
}

export const LiveSection = ({
  liveState,
  liveConsumer,
  frozenAt,
  liveCount,
  delivered,
  malformed,
  error,
  onEnabledChange,
  onClear,
}: LiveSectionProps) => {
  const enabled = liveState === "connecting" || liveState === "live";
  const chipText = liveChipText(liveState);
  const tone = liveTone(liveState);
  const stateLine = liveStateLine(liveState, liveConsumer, frozenAt);
  const explanation = liveExplanation(liveState);
  return (
    <Section title="Live stream">
      <div className="flex flex-wrap items-center gap-3">
        <Switch
          id="device-facts-live"
          checked={enabled}
          onCheckedChange={onEnabledChange}
        />
        <Label htmlFor="device-facts-live">Stream live facts</Label>
        <StatusChip status={chipText} tone={tone} />
        <output className="text-muted-foreground text-label">
          {stateLine}
        </output>
      </div>
      <p className="text-muted-foreground text-label mt-1.5">{explanation}</p>
      <div className="mt-2 flex flex-wrap items-center gap-2">
        <Button
          size="default"
          variant="outline"
          disabled={liveCount === 0}
          onClick={onClear}
        >
          Clear live arrivals
        </Button>
        <span className="text-muted-foreground text-label">
          live arrivals delivered this session: {delivered}
          {malformed > 0 ? ` · ${malformed} malformed skipped` : ""}
        </span>
      </div>
      {error && <ErrorBox error={error} />}
    </Section>
  );
};
