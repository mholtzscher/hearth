import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { createAgent } from "@ui-sdk/react/agent";
import { useState } from "react";
import { userEvent } from "storybook/test";
import { afterEach, describe, expect, it, vi } from "vitest";

import * as settings from "../household/household-settings";
import { scheduleParts } from "./trigger-draft";
import { Schedule } from "./trigger-schedule";

const Harness = ({
  expression,
  layout = "desktop",
}: {
  expression: string;
  layout?: string;
}) => {
  const [value, setValue] = useState(() => scheduleParts(expression));
  return <Schedule key={layout} value={value} onChange={setValue} />;
};

const choose = async (label: string) => {
  await expect(
    createAgent().act({
      steps: [{ ref: "Schedule", action: "setValue", args: [label] }],
    })
  ).resolves.toMatchObject({ ok: true });
};

const day = (name: string) => screen.getByRole("checkbox", { name });

describe(Schedule, () => {
  afterEach(() => {
    cleanup();
    vi.restoreAllMocks();
  });

  it("keeps the wall time while the household zone loads or is unavailable", () => {
    const time = vi.spyOn(settings, "useHouseholdTime");
    time.mockReturnValue({ status: "loading" });
    const view = render(<Harness expression="15 7 * * *" />);
    expect(screen.getByText("Loading household time zone…")).toBeTruthy();
    time.mockReturnValue({ status: "fallback" });
    view.rerender(<Harness expression="15 7 * * *" />);
    expect(screen.getByText("Household time zone unavailable.")).toBeTruthy();
    time.mockReturnValue({ status: "ready", zone: undefined });
    view.rerender(<Harness expression="15 7 * * *" />);
    expect(screen.getByText("Household time zone unavailable.")).toBeTruthy();
    time.mockReturnValue({ status: "ready", zone: "America/New_York" });
    view.rerender(<Harness expression="15 7 * * *" />);
    expect(screen.getByText("Household time (America/New_York)")).toBeTruthy();
    expect(screen.getByLabelText("Time")).toHaveProperty("value", "07:15");
  });

  it("opens clock change and missed time guidance from the keyboard", async () => {
    render(<Harness expression="15 7 * * *" />);
    const trigger = screen.getByRole("button", {
      name: "Clock changes and missed times",
      expanded: false,
    });
    trigger.focus();
    await userEvent.keyboard("{Enter}");
    expect(trigger.getAttribute("aria-expanded")).toBe("true");
    expect(screen.getByText(/Hearth skips times/u)).toBeTruthy();
    expect(screen.getByText(/both occurrences/u)).toBeTruthy();
    expect(screen.getByText(/never replays missed times/u)).toBeTruthy();
  });

  it("keeps empty required fields pending while the preview guides input", async () => {
    render(<Harness expression="" />);
    const cron = screen.getByLabelText("Exact cron");
    expect(cron).toHaveProperty("required", true);
    expect(cron.getAttribute("aria-invalid")).not.toBe("true");
    await choose("Selected days");
    const time = screen.getByLabelText("Time");
    expect(time).toHaveProperty("required", true);
    expect(time.getAttribute("aria-invalid")).not.toBe("true");
    expect(screen.queryByText("Choose a time.")).toBeNull();
  });

  it("keeps individual days across presets and allows clearing the last day", async () => {
    const view = render(<Harness expression="15 7 * * *" />);
    await choose("Selected days");
    fireEvent.click(day("Monday"));
    fireEvent.click(day("Thursday"));
    await choose("Advanced");
    expect(screen.getByLabelText("Exact cron")).toHaveProperty(
      "value",
      "15 7 * * MON,THU"
    );
    await choose("Weekends");
    await choose("Advanced");
    expect(screen.getByLabelText("Exact cron")).toHaveProperty(
      "value",
      "15 7 * * SAT,SUN"
    );
    view.rerender(<Harness expression="15 7 * * *" layout="phone" />);
    await choose("Selected days");
    expect(day("Thursday").getAttribute("aria-checked")).toBe("true");
    fireEvent.click(day("Thursday"));
    fireEvent.click(day("Monday"));
    expect(screen.getByText("Choose at least one day.")).toBeTruthy();
    expect(screen.getByLabelText("Time")).toHaveProperty("value", "07:15");
  });

  it("requires a new time and restores multi-time cron after remount", async () => {
    const view = render(<Harness expression="0 7,9 * * MON,FRI" />);
    await choose("Weekdays");
    view.rerender(<Harness expression="0 7,9 * * MON,FRI" layout="phone" />);
    expect(screen.getByLabelText("Time")).toHaveProperty("value", "");
    expect(screen.getByText(/with one time/u)).toBeTruthy();
    await choose("Advanced");
    expect(screen.getByLabelText("Exact cron")).toHaveProperty(
      "value",
      "0 7,9 * * MON,FRI"
    );
  });

  it("keeps unfinished cron through valid prefixes and a preset remount", async () => {
    const view = render(<Harness expression="0 7,9 * * MON,FRI" />);
    const cron = screen.getByLabelText("Exact cron");
    fireEvent.change(cron, { target: { value: "05 07 * * *" } });
    expect(screen.getByLabelText("Exact cron")).toBe(cron);
    const invalid = "05 07 * * */0 ";
    fireEvent.change(cron, { target: { value: invalid } });
    expect(cron.getAttribute("aria-invalid")).toBe("true");
    await choose("Every day");
    view.rerender(<Harness expression="0 7,9 * * MON,FRI" layout="phone" />);
    await choose("Advanced");
    expect(screen.getByLabelText("Exact cron")).toHaveProperty(
      "value",
      invalid
    );
  });
});
