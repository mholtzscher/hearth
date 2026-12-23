import type {
  AutomationComparison,
  AutomationObservationTrigger,
  AutomationSequenceStage,
  Entity,
} from "../../../api/types";
import { binaryKind } from "../../views/bindings/state-fields";
import type { FlowFacts } from "./flow-facts";

const rootBoolean = (tests?: AutomationComparison[]) => {
  const test = tests?.length === 1 && tests[0];
  return test &&
    test.value_pointer === "" &&
    test.operator === "eq" &&
    typeof test.operand === "boolean"
    ? test.operand
    : undefined;
};

const vocabulary = {
  contact: {
    active: { state: "open", action: "Opens", event: "opening" },
    inactive: { state: "closed", action: "Closes", event: "closing" },
  },
  vibration: {
    active: {
      state: "vibrating",
      action: "Starts vibrating",
      event: "starting to vibrate",
    },
    inactive: {
      state: "still",
      action: "Stops vibrating",
      event: "stopping vibration",
    },
  },
};

export const binaryReading = (
  entity: Entity | undefined,
  trigger: AutomationObservationTrigger | AutomationSequenceStage
) => {
  const kind = entity && binaryKind(entity);
  const value = rootBoolean(trigger.comparisons);
  if (!kind || value === undefined) {
    return;
  }
  const words = vocabulary[kind][value ? "active" : "inactive"];
  const previous =
    "previous_comparisons" in trigger
      ? trigger.previous_comparisons
      : undefined;
  const before = rootBoolean(previous);
  if (previous?.length && before === undefined) {
    return;
  }
  const edge =
    before === !value &&
    "dispositions" in trigger &&
    trigger.dispositions.length === 1 &&
    trigger.dispositions[0] === "applied";
  return {
    state: words.state,
    previous:
      before === undefined
        ? undefined
        : vocabulary[kind][before ? "active" : "inactive"].state,
    edge: edge ? words : undefined,
  };
};

export const binaryLabel = (facts: FlowFacts, sensor: Entity) => {
  const device = (item: Entity) =>
    facts.devices.find((entry) => entry.id === item.device_id)?.name;
  const name = device(sensor);
  if (!name) {
    return;
  }
  const peers = facts.entities.filter(
    (item) =>
      item.id !== sensor.id &&
      item.type === sensor.type &&
      device(item) === name
  );
  const duplicate = facts.devices.some(
    (item) => item.id !== sensor.device_id && item.name === name
  );
  if (!peers.length && !duplicate) {
    return name;
  }
  const label = sensor.name ? `${name} (${sensor.name})` : name;
  return !sensor.name || peers.some((item) => item.name === sensor.name)
    ? `${label} (${sensor.id})`
    : label;
};
