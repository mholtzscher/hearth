import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { useState } from "react";
import { afterEach, describe, expect, it } from "vitest";

import type { SensorChoice } from "../time-series/editor";
import { ThermostatEditor } from "./editor";
import { thermostatSchema } from "./schema";
import type { ThermostatProps } from "./schema";

const id = (n: number) =>
  `ent_019a3e6a-4111-7000-8000-${String(n).padStart(12, "0")}`;
const choice = (
  n: number,
  name: string,
  type: string,
  device: string
): SensorChoice => ({ id: id(n), name, type, device_name: device });
const choices = [
  choice(1, "HVAC", "hearth.thermostat/v1", "Hallway"),
  choice(2, "Radiator", "hearth.thermostat/v1", "Office"),
  choice(3, "Temperature", "hearth.temperature/v1", "Hallway"),
];
const source = (n: number) => ({
  kind: "entity-state" as const,
  entity_id: id(n),
  entity_type: "hearth.thermostat/v1" as const,
});

const Harness = ({
  initial,
  onChange,
}: {
  initial: ThermostatProps;
  onChange: (value: ThermostatProps) => void;
}) => {
  const [value, setValue] = useState(initial);
  return (
    <ThermostatEditor
      value={value}
      choices={choices}
      onChange={(next) => {
        onChange(next);
        setValue(next);
      }}
    />
  );
};

describe("Thermostat editor", () => {
  afterEach(cleanup);

  it("offers only thermostats and changes the source", async () => {
    let latest: ThermostatProps = { source: source(1) };
    render(
      <Harness
        initial={latest}
        onChange={(next) => {
          latest = next;
        }}
      />
    );
    fireEvent.click(screen.getByRole("combobox", { name: "Thermostat" }));
    await expect(
      screen.findByRole("option", {
        name: "Hallway · HVAC",
        selected: true,
      })
    ).resolves.toBeTruthy();
    expect(screen.queryByRole("option", { name: /Temperature/u })).toBeNull();
    fireEvent.click(screen.getByRole("option", { name: "Office · Radiator" }));
    expect(latest.source).toStrictEqual(source(2));
    expect(thermostatSchema.safeParse(latest).success).toBeTruthy();
  });

  it("keeps a saved source that is no longer offered", async () => {
    render(<Harness initial={{ source: source(9) }} onChange={() => {}} />);
    const select = screen.getByRole("combobox", { name: "Thermostat" });
    const name = `Existing source · ${id(9)}`;
    expect(select.textContent).toBe(name);
    fireEvent.click(select);
    await expect(
      screen.findByRole("option", { name, selected: true })
    ).resolves.toBeTruthy();
  });
});
