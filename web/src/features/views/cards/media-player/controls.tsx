import {
  Pause,
  Play,
  SkipBack,
  SkipForward,
  Square,
  Volume1,
  Volume2,
  VolumeX,
} from "lucide-react";
import { useState } from "react";

import { Button } from "../../../../components/button";
import { DeviceSlider } from "../../../../components/device-slider";
import { cn } from "../../../../lib/utils";
import { pressTarget } from "./data";
import type { MediaPlayer } from "./data";
import { formatDuration } from "./playhead";
import type { PlaybackRequest } from "./words";

/** The timeline is a 24px track on a fine pointer and a 44px target on touch. */
const timelineHeight = "h-6 pointer-coarse:h-11";

const clamp = (value: number, min: number, max: number) =>
  Math.min(max, Math.max(min, value));

const VolumeIcon = ({
  percent,
  muted,
}: {
  percent?: number;
  muted?: boolean;
}) => {
  if (muted || percent === 0) {
    return <VolumeX aria-hidden="true" />;
  }
  return (percent ?? 0) < 40 ? (
    <Volume1 aria-hidden="true" />
  ) : (
    <Volume2 aria-hidden="true" />
  );
};

const volumeReadout = (percent: number | undefined, muted: boolean) => {
  if (percent === undefined) {
    return "—";
  }
  return muted ? `${percent} % · Muted` : `${percent} %`;
};

/** The volume slider with its Mute toggle; either appears only when supported. */
export const VolumeRow = ({ player }: { player: MediaPlayer }) => {
  const [preview, setPreview] = useState<number>();
  const { shown, can, title, enabled, setVolume: handleVolume } = player;
  const muted = shown.muted ?? false;
  const percent = preview ?? shown.volumePercent;
  return (
    <div
      data-slot="media-volume"
      className="border-border grid gap-1 border-t pt-3"
    >
      <div className="text-label text-muted-foreground flex items-baseline justify-between gap-2">
        <span>Volume</span>
        <span
          data-slot="media-volume-value"
          data-muted={muted || undefined}
          className="text-gray-9 data-[muted]:text-gray-8 text-right"
        >
          {volumeReadout(percent, muted)}
        </span>
      </div>
      <div className="flex items-center gap-2.5">
        {can.mute && (
          <Button
            variant="outline"
            size="icon-touch"
            type="button"
            aria-pressed={muted}
            aria-label={muted ? `Unmute ${title}` : `Mute ${title}`}
            disabled={!enabled}
            onClick={() => player.setMuted(!muted)}
            className="aria-pressed:border-gray-5 aria-pressed:text-muted-foreground touch-manipulation"
          >
            <VolumeIcon percent={percent} muted={muted} />
          </Button>
        )}
        {can.volume && (
          <div className="min-w-0 flex-1">
            <DeviceSlider
              min={0}
              commitUnchanged={false}
              label={`${title} volume`}
              value={shown.volumePercent ?? 0}
              max={100}
              step={1}
              valueText={(value) =>
                muted ? `${value} percent, muted` : `${value} percent`
              }
              disabled={!enabled || shown.volumePercent === undefined}
              quiet={muted}
              onPreview={setPreview}
              onCommit={handleVolume}
            />
          </div>
        )}
      </div>
    </div>
  );
};

/**
 * Elapsed and total time over a track. It is reserved even with nothing to
 * show, so a track without a duration never changes the card's height. It
 * seeks only for supported media with a known duration.
 */
export const TimelineRow = ({
  player,
  playhead,
}: {
  player: MediaPlayer;
  playhead?: number;
}) => {
  const [preview, setPreview] = useState<number>();
  const { observed, shown, can, title, enabled, seek: handleSeek } = player;
  const duration =
    observed?.playback === "idle" ? undefined : observed?.duration_seconds;
  const current = shown.seekTarget ?? playhead;
  const position = preview ?? current;
  const known = duration !== undefined && position !== undefined;
  const fill = known ? (clamp(position, 0, duration) / duration) * 100 : 0;
  return (
    <div data-slot="media-timeline" className="grid gap-0.5">
      {can.seek && known ? (
        <DeviceSlider
          min={0}
          commitUnchanged={false}
          label={`${title} playback position`}
          value={current}
          max={duration}
          step={1}
          valueText={(value) =>
            `${formatDuration(value)} of ${formatDuration(duration)}`
          }
          disabled={!enabled}
          className={timelineHeight}
          onPreview={setPreview}
          onCommit={handleSeek}
        />
      ) : (
        <div
          className={cn("flex items-center", timelineHeight)}
          aria-hidden="true"
        >
          <div className="bg-gray-3 relative h-1 w-full overflow-hidden rounded-xs">
            <div
              className="bg-gray-9 absolute inset-y-0 left-0 rounded-xs"
              style={{ width: `${fill}%` }}
            />
          </div>
        </div>
      )}
      <div className="text-caption text-muted-foreground flex justify-between gap-2">
        <span data-slot="media-elapsed">
          {known ? formatDuration(position) : "—:—"}
        </span>
        <span data-slot="media-duration">
          {duration === undefined ? "—:—" : formatDuration(duration)}
        </span>
      </div>
    </div>
  );
};

const actions = {
  playing: { label: "Play", Icon: Play },
  paused: { label: "Pause", Icon: Pause },
  idle: { label: "Stop", Icon: Square },
};

const PrimaryTransportButton = ({
  player,
  target,
  compact,
}: {
  player: MediaPlayer;
  target?: PlaybackRequest;
  compact: boolean;
}) => {
  const { label, Icon } =
    actions[target ?? (player.can.play ? "playing" : "paused")];
  return (
    <Button
      variant="outline"
      size="touch"
      type="button"
      data-playing={player.shown.playback === "playing" || undefined}
      aria-label={`${label} ${player.title}`}
      disabled={!player.enabled || !target}
      onClick={() => {
        if (target) {
          player.setPlayback(target);
        }
      }}
      className="data-[playing]:border-violet data-[playing]:bg-violet-soft data-[playing]:text-violet-text data-[playing]:hover:bg-violet-soft min-w-0 flex-1 touch-manipulation px-3 @max-[245px]:px-0"
    >
      <Icon aria-hidden="true" />
      <span className={cn("truncate", compact && "@max-[245px]:hidden")}>
        {label}
      </span>
    </Button>
  );
};

/**
 * Previous, Play or Pause, Next, and Stop at 44px. Without pause support the
 * main button stops a playing speaker instead.
 */
export const TransportRow = ({ player }: { player: MediaPlayer }) => {
  const { can, title, enabled, observed } = player;
  const idle = observed?.playback === "idle";
  const hasPrimary = can.play || can.pause;
  const stopButton = can.stop && (can.pause || !can.play);
  if (!hasPrimary && !stopButton && !can.skip) {
    return null;
  }
  const target = pressTarget(player);
  const primaryTarget = stopButton && target === "idle" ? undefined : target;
  return (
    <fieldset
      aria-label={`${title} playback controls`}
      className="m-0 flex min-w-0 gap-2 border-0 p-0"
    >
      {can.skip && (
        <Button
          variant="outline"
          size="icon-touch"
          type="button"
          aria-label={`Previous track on ${title}`}
          disabled={!enabled || idle}
          onClick={() => player.skip("previous")}
          className="touch-manipulation"
        >
          <SkipBack aria-hidden="true" />
        </Button>
      )}
      {hasPrimary && (
        <PrimaryTransportButton
          player={player}
          target={primaryTarget}
          compact={can.skip && stopButton}
        />
      )}
      {can.skip && (
        <Button
          variant="outline"
          size="icon-touch"
          type="button"
          aria-label={`Next track on ${title}`}
          disabled={!enabled || idle}
          onClick={() => player.skip("next")}
          className="touch-manipulation"
        >
          <SkipForward aria-hidden="true" />
        </Button>
      )}
      {stopButton && (
        <Button
          variant="outline"
          size="icon-touch"
          type="button"
          aria-label={`Stop ${title}`}
          disabled={!enabled || idle}
          onClick={() => player.setPlayback("idle")}
          className="touch-manipulation"
        >
          <Square aria-hidden="true" />
        </Button>
      )}
    </fieldset>
  );
};
