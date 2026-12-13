import { XIcon } from "lucide-react";
import { useEffect, useId, useRef, useState } from "react";
import type { ComponentProps } from "react";

import { Button } from "../../../components/button";
import { usePhoneLayout } from "../../../components/details-surface";
import { DeviceSlider } from "../../../components/device-slider";
import { Input } from "../../../components/input";
import {
  Popover,
  PopoverClose,
  PopoverContent,
  PopoverDescription,
  PopoverTitle,
  PopoverTrigger,
} from "../../../components/popover";
import { SegmentedControl } from "../../../components/segmented-control";
import { cn } from "../../../lib/utils";
import { pointer } from "../bindings/state-fields";
import {
  colorHex,
  colorHS,
  colorRGB,
  hsRGB,
  parseHex,
  readColor,
  rgbHS,
} from "./light-color";
import type {
  ColorControl,
  ColorValue,
  HS,
  LightColorControls,
  RGB,
  TemperatureControl,
} from "./light-color";
import { LightControlFeedback } from "./light-control-feedback";
import { useColorSetting } from "./use-color-setting";

const hintClasses = "mt-3 text-label text-gray-8";
const exactClasses = "mt-4 flex flex-wrap items-center gap-2.5";
const labelClasses = "flex items-center gap-1.5 text-label text-gray-8";
const inputClasses =
  "border-gray-4 bg-gray-3 caret-violet disabled:text-gray-6";
const digits = /^\d+$/u;
const validChannel = (text: string) => digits.test(text) && Number(text) <= 255;

const readTemperature = (raw: unknown) => {
  const value = typeof raw === "number" ? raw : pointer(raw, "/value");
  return typeof value === "number" && Number.isFinite(value)
    ? value
    : undefined;
};

const Range = (
  props: ComponentProps<typeof DeviceSlider> & { value: number }
) => (
  <div className="mt-4">
    <div
      className="text-muted-foreground text-label flex justify-between gap-2"
      aria-hidden="true"
    >
      <span>{props.label}</span>
      <span className="text-gray-9">{props.valueText(props.value)}</span>
    </div>
    <DeviceSlider {...props} />
  </div>
);

const miredText = (value: number) =>
  `${value} mired · ${Math.round(1_000_000 / value).toLocaleString()} K`;

const Temperature = ({ control }: { control: TemperatureControl }) => {
  const { entity, minimum, maximum, step } = control;
  const setting = useColorSetting({
    entity,
    read: readTemperature,
    fallback: minimum,
  });
  const [preview, setPreview] = useState<number>();
  const value = preview === undefined ? setting.value : -preview;
  const [exact, setExact] = useState(() => String(value));
  const [synced, setSynced] = useState(value);
  if (synced !== value) {
    setSynced(value);
    setExact(String(value));
  }
  const id = useId();
  const amount = Number(exact);
  const valid =
    digits.test(exact) &&
    amount >= minimum &&
    amount <= maximum &&
    amount % step === 0;
  const snapped = Math.max(
    minimum,
    Math.min(maximum, Math.round(value / step) * step)
  );
  return (
    <fieldset
      disabled={!entity.enabled}
      className={cn("m-0 min-w-0 border-0 p-0", setting.refusal)}
    >
      <legend className="sr-only">White temperature</legend>
      {!entity.enabled && (
        <p className={hintClasses}>This Entity is disabled.</p>
      )}
      {setting.observed === undefined && (
        <p className={hintClasses}>Temperature has not been observed yet.</p>
      )}
      <Range
        label="Color temperature"
        value={-snapped}
        valueText={() => miredText(value)}
        min={-maximum}
        max={-minimum}
        step={step}
        disabled={!entity.enabled}
        busy={setting.pending}
        spectrum="linear-gradient(90deg,#ff9f43,#fff1de,#a8c8ff)"
        onPreview={setPreview}
        onCommit={(next) => setting.commit(-next)}
      />
      <div className="text-label text-gray-8 flex justify-between gap-3">
        <span>Warm · {Math.round(1_000_000 / maximum).toLocaleString()} K</span>
        <span>Cool · {Math.round(1_000_000 / minimum).toLocaleString()} K</span>
      </div>
      <form
        className={exactClasses}
        onSubmit={(event) => {
          event.preventDefault();
          if (valid) {
            setting.commit(amount);
          }
        }}
      >
        <label className={labelClasses} htmlFor={id}>
          Exact value{" "}
          <Input
            size="touch"
            className={cn(inputClasses, "w-[76px]")}
            id={id}
            inputMode="numeric"
            aria-invalid={!valid}
            aria-describedby={valid ? undefined : `${id}-error`}
            required
            value={exact}
            onChange={(event) => setExact(event.target.value)}
          />{" "}
          mired
        </label>
        <Button variant="outline" size="touch" type="submit">
          Set white
        </Button>
        {!valid && (
          <p id={`${id}-error`} className="text-destructive text-label">
            Enter {minimum}–{maximum} mired in steps of {step}.
          </p>
        )}
      </form>
    </fieldset>
  );
};

const ExactColor = ({
  value,
  disabled,
  onCommit,
}: {
  value: RGB;
  disabled: boolean;
  onCommit: (value: RGB) => void;
}) => {
  const [channels, setChannels] = useState(() => [
    String(value.red),
    String(value.green),
    String(value.blue),
  ]);
  const [hex, setHex] = useState(() => colorHex(value));
  const [synced, setSynced] = useState(() => ({
    red: value.red,
    green: value.green,
    blue: value.blue,
  }));
  // Reset both exact forms whenever any channel changes, matching what the
  // observed or requested reading shows; settling on the same channels again
  // must not bring an older draft back.
  if (
    synced.red !== value.red ||
    synced.green !== value.green ||
    synced.blue !== value.blue
  ) {
    setSynced({ red: value.red, green: value.green, blue: value.blue });
    setChannels([String(value.red), String(value.green), String(value.blue)]);
    setHex(colorHex(value));
  }
  const id = useId();
  const valid = channels.every(validChannel);
  const updateChannel = (index: number, text: string) => {
    setChannels(
      channels.map((channel, channelIndex) =>
        channelIndex === index ? text : channel
      )
    );
  };
  return (
    <div>
      <form
        className={exactClasses}
        onSubmit={(event) => {
          event.preventDefault();
          if (valid) {
            onCommit({
              red: Number(channels[0]),
              green: Number(channels[1]),
              blue: Number(channels[2]),
            });
          }
        }}
      >
        <div className="flex w-full flex-wrap gap-2.5">
          {["R", "G", "B"].map((channel, index) => (
            <label
              className={labelClasses}
              key={channel}
              htmlFor={`${id}-${channel}`}
            >
              {channel}
              <Input
                size="touch"
                className={cn(inputClasses, "w-16")}
                id={`${id}-${channel}`}
                inputMode="numeric"
                aria-invalid={!validChannel(channels[index])}
                aria-describedby={
                  validChannel(channels[index]) ? undefined : `${id}-error`
                }
                required
                disabled={disabled}
                value={channels[index]}
                onChange={(event) => updateChannel(index, event.target.value)}
              />
            </label>
          ))}
        </div>
        <Button
          variant="outline"
          size="touch"
          type="submit"
          disabled={disabled}
        >
          Set RGB
        </Button>
        {!valid && (
          <p id={`${id}-error`} className="text-destructive text-label">
            Enter a whole number from 0 to 255 for each channel.
          </p>
        )}
      </form>
      <form
        className={exactClasses}
        onSubmit={(event) => {
          event.preventDefault();
          const parsed = parseHex(hex);
          if (event.currentTarget.reportValidity() && parsed) {
            onCommit(parsed);
          }
        }}
      >
        <label className={labelClasses} htmlFor={`${id}-hex`}>
          Hex{" "}
          <Input
            size="touch"
            className={cn(inputClasses, "w-[100px]")}
            id={`${id}-hex`}
            type="text"
            pattern="#?[0-9a-fA-F]{6}"
            maxLength={7}
            required
            spellCheck={false}
            value={hex}
            disabled={disabled}
            onChange={(event) => setHex(event.target.value)}
          />
        </label>
        <Button
          variant="outline"
          size="touch"
          type="submit"
          disabled={disabled}
        >
          Set hex
        </Button>
      </form>
    </div>
  );
};

const Color = ({ control }: { control: ColorControl }) => {
  const { entity, kind } = control;
  const setting = useColorSetting<ColorValue>({
    entity,
    read: (value) => readColor(value, kind),
    fallback:
      kind === "rgb"
        ? { red: 255, green: 255, blue: 255 }
        : { hue: 0, saturation: 0 },
  });
  // Only RGB loses hue at white or low channel levels. Compare against the
  // optimistic target until confirmation, then retire intent on divergence.
  const [intent, setIntent] = useState<{ hs: HS; hex: string }>();
  const target = setting.pending ? setting.value : setting.observed;
  if (
    intent &&
    (kind !== "rgb" ||
      setting.failed ||
      !target ||
      intent.hex !== colorHex(target))
  ) {
    setIntent(undefined);
  }
  const [preview, setPreview] = useState<HS>();
  const hs = preview ?? intent?.hs ?? colorHS(setting.value);
  const source = colorRGB(setting.value);
  const fromHS = (value: HS): ColorValue =>
    kind === "hs"
      ? value
      : hsRGB(value, Math.max(source.red, source.green, source.blue) || 255);
  const rgb = preview ? colorRGB(fromHS(preview)) : source;
  const hex = colorHex(rgb);
  const commitHS = (value: HS) => {
    const encoded = fromHS(value);
    if (kind === "rgb") {
      setIntent({ hs: value, hex: colorHex(encoded) });
    }
    setting.commit(encoded);
  };
  return (
    <fieldset
      className={cn("m-0 min-w-0 border-0 p-0", setting.refusal)}
      disabled={!entity.enabled}
    >
      <legend className="sr-only">Light color</legend>
      {!entity.enabled && (
        <p className={hintClasses}>This Entity is disabled.</p>
      )}
      {setting.observed === undefined && (
        <p className={hintClasses}>Color has not been observed yet.</p>
      )}
      <div className="text-label text-gray-9 mt-4 flex items-center gap-2">
        <span
          className="border-gray-8 size-6 rounded-full border"
          style={{ backgroundColor: hex }}
          aria-hidden="true"
        />
        Preview {hex}
      </div>
      <Range
        label="Hue"
        value={hs.hue}
        valueText={(hue) => `${hue}°`}
        min={0}
        max={359}
        disabled={!entity.enabled}
        busy={setting.pending}
        spectrum="linear-gradient(90deg,#f66,#ff6,#6f6,#6ff,#66f,#f6f,#f66)"
        onPreview={(hue) =>
          setPreview(hue === undefined ? undefined : { ...hs, hue })
        }
        onCommit={(hue) => commitHS({ ...hs, hue })}
      />
      <Range
        label="Saturation"
        value={hs.saturation}
        valueText={(saturation) => `${saturation} %`}
        min={0}
        max={100}
        disabled={!entity.enabled}
        busy={setting.pending}
        spectrum={`linear-gradient(90deg,#fff,hsl(${hs.hue} 100% 50%))`}
        onPreview={(saturation) =>
          setPreview(
            saturation === undefined ? undefined : { ...hs, saturation }
          )
        }
        onCommit={(saturation) => commitHS({ ...hs, saturation })}
      />
      <ExactColor
        value={rgb}
        disabled={!entity.enabled}
        onCommit={(next) => {
          setIntent(undefined);
          setting.commit(kind === "rgb" ? next : rgbHS(next));
        }}
      />
      <p className={hintClasses}>
        {kind === "hs"
          ? "This light stores hue and saturation. RGB is converted; brightness stays unchanged."
          : "Exact RGB sets the color. Brightness is controlled separately."}
      </p>
    </fieldset>
  );
};

const initialMode = (
  activeId: string | undefined,
  colorId: string | undefined,
  hasTemperature: boolean
): "white" | "color" => {
  if (colorId === activeId) {
    return "color";
  }
  return hasTemperature ? "white" : "color";
};
const selectedMode = (
  mode: "white" | "color",
  controls: LightColorControls
): "white" | "color" => {
  if (mode === "white" && controls.temperature) {
    return "white";
  }
  return controls.color ? "color" : "white";
};
const triggerLabel = (controls: LightColorControls) => {
  if (controls.temperature && controls.color) {
    return "Adjust white or color";
  }
  return controls.temperature ? "Adjust white" : "Adjust color";
};
const colorTrigger = ({
  name,
  text,
  inlineFeedback,
  feedbackId,
}: {
  name: string;
  text: string;
  inlineFeedback: boolean;
  feedbackId: string;
}) => (
  <PopoverTrigger
    className="hover:bg-gray-2 focus-visible:outline-ring relative grid size-7 shrink-0 cursor-pointer place-items-center rounded-full p-0 before:absolute before:-inset-2 before:rounded-md focus-visible:outline-2 focus-visible:outline-offset-3"
    aria-label={`${name}: ${text}`}
    title={text}
    aria-describedby={inlineFeedback ? feedbackId : undefined}
  >
    <span
      data-slot="color-wheel-icon"
      className="border-gray-8 after:bg-gray-10 relative block size-5 rounded-full border [background:conic-gradient(#ff4848,#ffd54a,#62d67c,#50d8ef,#8581ff,#ef70cb,#ff4848)] after:absolute after:inset-1.5 after:rounded-full"
      aria-hidden="true"
    />
  </PopoverTrigger>
);

const PickerBody = ({
  controls,
  name,
  observed,
  phone,
  mode,
  onModeChange,
  brightnessId,
  powerId,
}: {
  controls: LightColorControls;
  name: string;
  observed?: string;
  phone: boolean;
  mode: "white" | "color";
  onModeChange: (mode: "white" | "color") => void;
  brightnessId?: string;
  powerId?: string;
}) => {
  const selected = selectedMode(mode, controls);
  const both = !!controls.temperature && !!controls.color;
  return (
    <>
      <header
        className={cn(
          "flex items-start justify-between gap-5",
          phone && "bg-gray-2 sticky top-[-22px] z-1 pt-1.5"
        )}
      >
        <PopoverTitle className="text-title m-0 font-semibold">
          Light color
        </PopoverTitle>
        <PopoverClose
          className="hover:bg-gray-3 -me-2.5 -mt-2.5 grid size-11 shrink-0 cursor-pointer place-items-center rounded-md"
          aria-label="Close color picker"
        >
          <XIcon className="size-[18px]" aria-hidden="true" />
        </PopoverClose>
      </header>
      <PopoverDescription className="text-gray-8 mt-1.5 mb-[22px]">
        {name}
      </PopoverDescription>
      {both && (
        <div className="mb-5">
          <SegmentedControl
            label="Light color mode"
            size="touch"
            value={selected}
            onValueChange={onModeChange}
            options={[
              { value: "white", label: "White" },
              { value: "color", label: "Color" },
            ]}
          />
        </div>
      )}
      {selected === "white" && controls.temperature && (
        <Temperature
          key={controls.temperature.entity.id}
          control={controls.temperature}
        />
      )}
      {selected === "color" && controls.color && (
        <Color key={controls.color.entity.id} control={controls.color} />
      )}
      <div className="border-gray-4 text-label text-gray-8 mt-5 flex flex-wrap justify-between gap-x-4 gap-y-2 border-t pt-4">
        <span>Observed</span>
        <span className="text-gray-10">{observed ?? "No color observed"}</span>
      </div>
      <LightControlFeedback
        controls={controls}
        brightnessId={brightnessId}
        powerId={powerId}
        detailed
      />
    </>
  );
};

/** Capability-derived color control; the queue and observed reading outlive the overlay. */
export const LightColorPicker = ({
  controls,
  activeId,
  name,
  observed,
  open,
  onOpenChange,
  brightnessId,
  powerId,
  inlineFeedback = false,
}: {
  controls: LightColorControls;
  activeId?: string;
  name: string;
  observed?: string;
  open: boolean;
  onOpenChange: (open: boolean) => void;
  brightnessId?: string;
  powerId?: string;
  inlineFeedback?: boolean;
}) => {
  const phone = usePhoneLayout();
  const [mode, setMode] = useState<"white" | "color">("white");
  const wasOpen = useRef(false);
  const colorId = controls.color?.entity.id;
  const hasTemperature = controls.temperature !== undefined;
  useEffect(() => {
    if (open && !wasOpen.current) {
      setMode(initialMode(activeId, colorId, hasTemperature));
    }
    wasOpen.current = open;
  }, [open, activeId, colorId, hasTemperature]);
  const feedbackId = useId();
  if (!controls.temperature && !controls.color) {
    return null;
  }
  return (
    <span
      className={cn(
        "relative -ms-1.5 h-7 w-7 shrink-0",
        inlineFeedback && "inline-flex w-auto items-center gap-1"
      )}
    >
      <Popover
        open={open}
        onOpenChange={onOpenChange}
        presentation={phone ? "sheet" : "popover"}
      >
        {colorTrigger({
          name,
          text: triggerLabel(controls),
          inlineFeedback,
          feedbackId,
        })}
        <PopoverContent
          className={cn("block", !phone && "w-[min(370px,calc(100vw-24px))]")}
          align="end"
          sideOffset={8}
          collisionPadding={12}
        >
          <PickerBody
            controls={controls}
            name={name}
            observed={observed}
            phone={phone}
            mode={mode}
            onModeChange={setMode}
            brightnessId={brightnessId}
            powerId={powerId}
          />
        </PopoverContent>
      </Popover>
      {inlineFeedback && (
        <LightControlFeedback
          controls={controls}
          inline
          hidden={open}
          descriptionId={feedbackId}
        />
      )}
    </span>
  );
};
