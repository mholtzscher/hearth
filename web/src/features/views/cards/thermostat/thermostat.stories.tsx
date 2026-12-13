import type { Meta, StoryObj } from "@storybook/react-vite";
import { delay, http, HttpResponse } from "msw";
import { expect, userEvent, waitFor } from "storybook/test";

import { entityId } from "../../../../../.storybook/fixtures";
import { pairedEntityResponse } from "../../../../../.storybook/paired-fixtures";
import {
  expectNoHorizontalOverflow,
  watchHeight,
} from "../../../../../.storybook/play";
import {
  applyThermostatCommand,
  thermostatEntities,
} from "../../../../../.storybook/thermostat-fixtures";
import type {
  ThermostatFixture,
  ThermostatState,
} from "../../../../../.storybook/thermostat-fixtures";
import type { ThermostatMode } from "./state";
import { BoundThermostat } from "./thermostat";
import { modeWords } from "./words";

const id = entityId(501);
const heatCool: ThermostatState = {
  mode: "heat_cool",
  activity: "heating",
  current_temperature: 20_000,
  target_temperature_low: 21_000,
  target_temperature_high: 24_444,
  fan_mode: "Automatic",
  current_humidity: 54,
};

/**
 * Story-local Core for one thermostat. Commands are satisfied, rejected, or
 * held open; synthetic State changes only in this story.
 */
const thermostatCore = (
  fixture: Omit<ThermostatFixture, "id">,
  outcome: "satisfy" | "reject" | "hold" = "satisfy"
) => {
  let current: ThermostatFixture = { id, ...fixture };
  return [
    http.get(`/v1/entities/${id}`, () => {
      const { display, canonical } = thermostatEntities(current);
      return HttpResponse.json(pairedEntityResponse(display, canonical));
    }),
    http.post(`/v1/entities/${id}/commands`, async ({ request }) => {
      const body = (await request.json()) as {
        operation: string;
        parameters: Record<string, unknown>;
      };
      if (outcome === "hold") {
        await delay("infinite");
      }
      if (outcome === "reject") {
        return HttpResponse.json({ detail: "Rejected" }, { status: 502 });
      }
      const next =
        current.state &&
        applyThermostatCommand(current.state, body.operation, body.parameters);
      if (!next) {
        return HttpResponse.json({ detail: "Unsupported" }, { status: 400 });
      }
      current = {
        ...current,
        state: next,
        observedAt: new Date().toISOString(),
      };
      return HttpResponse.json({
        command_id: "cmd_story_thermostat",
        status: "satisfied",
        observation_id: "obs_story_thermostat",
        value: body.parameters,
      });
    }),
  ];
};

const meta = {
  title: "Components/Cards/Thermostat",
  component: BoundThermostat,
  tags: ["ai-generated"],
  args: {
    label: "Hallway thermostat",
    source: {
      kind: "entity-state",
      entity_id: entityId(501),
      entity_type: "hearth.thermostat/v1",
    },
  },
  decorators: [
    (Story) => (
      <div className="w-80">
        <Story />
      </div>
    ),
  ],
  parameters: {
    docs: {
      description: {
        component:
          "A thermostat led by its targets, with −/+ controls for the targets the current mode uses. Fixtures are synthetic; Commands are simulated and prove no equipment effect.",
      },
    },
  },
} satisfies Meta<typeof BoundThermostat>;
export default meta;
type Story = StoryObj<typeof meta>;

/** A paired-target thermostat in Heat & cool: both targets apply. */
export const HeatAndCool: Story = {
  play: async ({ canvas }) => {
    await expect(
      await canvas.findByText("Heat & cool · Heating")
    ).toBeVisible();
    await expect(canvas.getByText("Heat to")).toBeVisible();
    await expect(canvas.getByText("Cool to")).toBeVisible();
  },
};

/** A single-target radiator in a Celsius household steps in half degrees. */
export const SingleTargetCelsius: Story = {
  args: { label: "Office radiator" },
  beforeEach: ({ msw }) => {
    msw.use(
      ...thermostatCore({
        name: "Office radiator",
        units: "metric",
        operations: ["set_mode", "set_target"],
        modes: ["off", "heat", "cool"],
        fanModes: [],
        state: {
          mode: "heat",
          activity: "idle",
          current_temperature: 21_000,
          target_temperature: 20_000,
        },
      })
    );
  },
  play: async ({ canvas, msw }) => {
    const raise = await canvas.findByRole("button", {
      name: /^Raise heat target/u,
    });
    const commands: unknown[] = [];
    let refreshed = false;
    // Fall through to the story's Core so the card reads back the new State.
    msw.use(
      http.post(`/v1/entities/${id}/commands`, async ({ request }) => {
        commands.push(await request.clone().json());
      }),
      http.get(`/v1/entities/${id}`, () => {
        refreshed = commands.length > 0;
      })
    );
    await watchHeight(canvas.getByRole("article"), async () => {
      await userEvent.click(raise);
      await waitFor(() => {
        expect(refreshed).toBe(true);
        expect(canvas.queryByText(/^Setting heat to/u)).toBeNull();
        expect(canvas.getByText("20.5")).toBeVisible();
      });
      await expect(commands).toStrictEqual([
        { operation: "set_target", parameters: { temperature: 20_500 } },
      ]);
    });
  },
};

/** Off uses no targets: the mode stands where the targets go. */
export const Off: Story = {
  beforeEach: ({ msw }) => {
    msw.use(
      ...thermostatCore({
        state: { ...heatCool, mode: "off", activity: "off" },
      })
    );
  },
  play: async ({ canvas }) => {
    await expect(
      await canvas.findByText("No target in this mode.")
    ).toBeVisible();
  },
};

/** While a target Command is pending, the requested value shows in violet. */
export const Pending: Story = {
  beforeEach: ({ msw }) => {
    msw.use(...thermostatCore({ state: heatCool }, "hold"));
  },
  play: async ({ canvas }) => {
    await userEvent.click(
      await canvas.findByRole("button", { name: /^Raise heat target/u })
    );
    await expect(
      await canvas.findByText("Setting heat to 70 °F…")
    ).toBeVisible();
  },
};

/** A rejected Command returns the target to observed State and says why. */
export const Rejected: Story = {
  name: "Motion · Rejected target",
  tags: ["motion"],
  beforeEach: ({ msw }) => {
    msw.use(...thermostatCore({ state: heatCool }, "reject"));
  },
  play: async ({ canvas }) => {
    const control = await canvas.findByRole("button", {
      name: /^Lower cool target/u,
    });
    const observedName = control.getAttribute("aria-label");
    await watchHeight(canvas.getByRole("article"), async () => {
      await userEvent.click(control);
      await expect(await canvas.findByRole("alert")).toHaveTextContent(
        "Targets: Change rejected. Try again."
      );
      await expect(control).toHaveAttribute("aria-label", observedName);
    });
  },
};

/** An unavailable thermostat dims its last values; Commands may not reach it. */
export const Unavailable: Story = {
  beforeEach: ({ msw }) => {
    msw.use(
      ...thermostatCore({
        state: heatCool,
        availability: "unavailable",
        observedAt: "2026-11-09T07:12:00Z",
      })
    );
  },
  play: async ({ canvas }) => {
    await expect(await canvas.findByText("Unavailable")).toBeVisible();
  },
};

const allModes: ThermostatMode[] = [
  "off",
  "heat",
  "cool",
  "heat_cool",
  "auto",
  "dry",
  "fan_only",
];

/**
 * Two widths of one thermostat stay one height each through every mode,
 * pending and settled, because the target block never changes height.
 */
export const StableHeight: Story = {
  decorators: [
    (Story) => (
      <div className="flex items-start gap-6">
        <div className="w-[248px] shrink-0">
          <Story />
        </div>
        <div className="w-80 shrink-0">
          <Story />
        </div>
      </div>
    ),
  ],
  beforeEach: ({ msw }) => {
    msw.use(...thermostatCore({ state: heatCool, modes: allModes }));
  },
  play: async ({ canvas }) => {
    await waitFor(() =>
      expect(canvas.getAllByText("Heat & cool · Heating")).toHaveLength(2)
    );
    const cards = canvas.getAllByRole("article");
    await expect(
      cards.map((card) => card.getBoundingClientRect().width)
    ).toStrictEqual([248, 320]);
    const modes = canvas.getAllByRole("combobox", { name: "Mode" });
    await expect(modes).toHaveLength(2);
    // Modes change one after another, each settling before the next.
    const visit = async (index: number): Promise<void> => {
      const mode = allModes[index];
      if (!mode) {
        return;
      }
      const name = modeWords[mode];
      await userEvent.click(modes[0]);
      await userEvent.click(await canvas.findByRole("option", { name }));
      await waitFor(() => {
        expect(modes[0].textContent).toBe(name);
        expect(modes[1].textContent).toBe(name);
        expect(canvas.queryAllByText(/^Switching to/u)).toHaveLength(0);
      });
      await visit(index + 1);
    };
    await watchHeight(cards[0], () => watchHeight(cards[1], () => visit(0)));
  },
};

/** One card at phone width, with 44px targets. */
export const Phone: Story = {
  globals: { viewport: { value: "phone", isRotated: false } },
  play: async ({ canvas, canvasElement }) => {
    await canvas.findByText("Heat & cool · Heating");
    await expectNoHorizontalOverflow(canvasElement);
  },
};
