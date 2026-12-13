import { DeviceSlider } from "./device-slider";

export { KEYBOARD_SETTLE_MS } from "./device-slider";

export const LevelSlider = (props: {
  label: string;
  min: number;
  value: number | undefined;
  disabled: boolean;
  busy: boolean;
  className?: string;
  onCommit: (value: number) => void;
}) => (
  <DeviceSlider
    {...props}
    variant="level"
    max={100}
    valueText={(value) => `${value} %`}
  />
);
