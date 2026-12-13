import type { Meta, StoryObj } from "@storybook/react-vite";
import { http, HttpResponse } from "msw";
import { expect, waitFor, within } from "storybook/test";

import { withPendingCommand } from "../../../../../.storybook/command-gate";
import { deviceId, entityId } from "../../../../../.storybook/fixtures";
import {
  coreFixture,
  entityScenario,
} from "../../../../../.storybook/msw-handlers";
import { watchHeight } from "../../../../../.storybook/play";
import { BoundToggleTile } from "./toggle-tile";

const meta = {
  title: "Components/Cards/ToggleTile",
  component: BoundToggleTile,
  tags: ["ai-generated"],
  args: {
    label: "Office plug",
    source: {
      kind: "entity-state",
      entity_id: entityId(4),
      entity_type: "hearth.power/v1",
    },
    metric: {
      source: {
        kind: "entity-state",
        entity_id: entityId(6),
        entity_type: "hearth.numericsensor/v1",
      },
      window: "24h",
      detail: {
        source: {
          kind: "entity-state",
          entity_id: entityId(7),
          entity_type: "hearth.numericsensor/v1",
        },
        label: "Total energy",
      },
    },
  },
  parameters: {
    docs: {
      description: {
        component:
          "A single power target with optional independent metering. Command success refreshes observed State; it does not optimistically invent State.",
      },
    },
  },
} satisfies Meta<typeof BoundToggleTile>;
export default meta;
type Story = StoryObj<typeof meta>;

export const DeviceName: Story = {
  args: { label: undefined, metric: undefined },
  parameters: coreFixture({
    entities: (entity) => [{ ...entity(4), name: "Power" }],
  }),
  play: async ({ canvas }) => {
    await expect(
      await canvas.findByRole("article", { name: "Office plug" })
    ).toBeVisible();
    await expect(
      canvas.getByRole("switch", { name: "Office plug power" })
    ).toHaveAttribute("aria-checked", "false");
  },
};

export const MeteredPlug: Story = {
  play: async ({ canvas, userEvent }) => {
    const control = await canvas.findByRole("switch", {
      name: "Office plug power",
    });
    await canvas.findByText("7.9");
    await canvas.findByText("2.5");
    await canvas.findByText(/^24 h range/u);
    await expect(control).toHaveAttribute("aria-checked", "false");
    await watchHeight(canvas.getByRole("article"), async () => {
      await userEvent.click(control);
      await waitFor(() =>
        expect(control).toHaveAttribute("aria-checked", "true")
      );
    });
  },
};

export const MotionObservedSpread: Story = {
  name: "Motion · Press and observe",
  tags: ["motion"],
  args: { metric: undefined },
  play: async ({ canvas, msw, userEvent }) => {
    const control = await canvas.findByRole("switch", {
      name: "Office plug power",
    });
    const tile = canvas.getByRole("article", { name: "Office plug" });
    await expect(control).toHaveAttribute("data-slot", "switch");
    await expect(canvas.getAllByRole("switch")).toHaveLength(1);
    const { left, top, width, height } = tile.getBoundingClientRect();
    await watchHeight(tile, async () => {
      await withPendingCommand(
        msw,
        entityId(4),
        { operation: "set", parameters: { value: true } },
        {
          pending: async () => {
            await userEvent.pointer({
              keys: "[MouseLeft]",
              target: control,
              coords: {
                clientX: left + width * 0.25,
                clientY: top + height * 0.65,
              },
            });
            await expect(await canvas.findByText("Turning on…")).toBeVisible();
            await expect(control).toHaveAttribute("aria-checked", "false");
            await expect(tile).not.toHaveAttribute("data-on");
          },
          settled: async () => {
            await waitFor(() =>
              expect(control).not.toHaveAttribute("aria-busy")
            );
            await expect(tile).toHaveAttribute("data-on", "true");
            await expect(control).toHaveAttribute("aria-checked", "true");
            await expect(tile.style.getPropertyValue("--tile-origin")).toMatch(
              /^25% 65%$/u
            );
          },
        }
      );
    });
  },
};

export const MotionKeyboardSpread: Story = {
  ...MotionObservedSpread,
  name: "Motion · Keyboard press",
  play: async ({ canvas, msw, userEvent }) => {
    const control = await canvas.findByRole("switch", {
      name: "Office plug power",
    });
    const tile = canvas.getByRole("article", { name: "Office plug" });
    await watchHeight(tile, async () => {
      await withPendingCommand(
        msw,
        entityId(4),
        { operation: "set", parameters: { value: true } },
        {
          pending: async () => {
            control.focus();
            await userEvent.keyboard("{Enter}");
            await expect(control).not.toHaveAttribute("aria-busy");
            await expect(
              canvas.queryByText("Turning on…")
            ).not.toBeInTheDocument();
            await userEvent.keyboard(" ");
            await expect(await canvas.findByText("Turning on…")).toBeVisible();
            await expect(control).toHaveAttribute("aria-checked", "false");
          },
          settled: async () => {
            await waitFor(() =>
              expect(control).not.toHaveAttribute("aria-busy")
            );
            await expect(tile).toHaveAttribute("data-on", "true");
            await expect(tile.style.getPropertyValue("--tile-origin")).toBe("");
            await expect(control).toHaveFocus();
          },
        }
      );
    });
  },
};
export const Disabled: Story = {
  beforeEach: ({ msw }) => {
    msw.use(entityScenario(4, "disabled"));
  },
  play: async ({ canvas }) => {
    await expect(await canvas.findByText("Disabled")).toBeVisible();
    await expect(canvas.getByRole("switch")).toBeDisabled();
  },
};
/** An Entity without a set Operation shows its State and offers no control. */
export const ReadOnly: Story = {
  beforeEach: ({ msw }) => {
    msw.use(entityScenario(4, "read-only"));
  },
  play: async ({ canvas }) => {
    await expect(await canvas.findByText("Read-only")).toBeVisible();
    await expect(canvas.queryByRole("switch")).not.toBeInTheDocument();
  },
};
export const Rejected: Story = {
  name: "Motion · Rejected tile",
  tags: ["motion"],
  args: { metric: undefined },
  decorators: [
    (Story) => (
      <div className="w-40">
        <Story />
      </div>
    ),
  ],
  beforeEach: ({ msw }) => {
    msw.use(
      http.post("/v1/entities/:id/commands", () =>
        HttpResponse.json({ detail: "Rejected" }, { status: 502 })
      )
    );
  },
  play: async ({ canvas, userEvent }) => {
    const control = await canvas.findByRole("switch");
    await watchHeight(canvas.getByRole("article"), async () => {
      await userEvent.click(control);
      const alert = await canvas.findByRole("alert");
      await expect(alert).toHaveTextContent("Change rejected. Try again.");
      await expect(within(alert).getByText("Rejected.")).toHaveAttribute(
        "title",
        "Change rejected. Try again."
      );
      await expect(control).toHaveAttribute("aria-checked", "false");
    });
  },
};
export const SourceDetails: Story = {
  args: { metric: undefined },
  play: async ({ canvas, msw, userEvent }) => {
    const control = await canvas.findByRole("switch");
    const tile = canvas.getByRole("article");
    const trigger = within(tile).getByRole("button", { name: "Source" });
    const commands: Request[] = [];
    msw.use(
      http.post("/v1/entities/:id/commands", ({ request }) => {
        commands.push(request);
      })
    );
    const clickTarget = async (element: HTMLElement) => {
      element.scrollIntoView({ block: "nearest" });
      const { left, top, width, height } = element.getBoundingClientRect();
      const coords = { clientX: left + width / 2, clientY: top + height / 2 };
      const hit = element.ownerDocument.elementFromPoint(
        coords.clientX,
        coords.clientY
      );
      if (!hit || !element.contains(hit)) {
        throw new Error(
          `Expected a hit on ${element.outerHTML}, got ${hit?.tagName}`
        );
      }
      await userEvent.pointer({ target: hit, coords, keys: "[MouseLeft]" });
    };
    const open = async () => {
      await clickTarget(trigger);
      return within(tile).findByRole("dialog", { name: "Reading details" });
    };
    await watchHeight(tile, async () => {
      const panel = await open();
      await clickTarget(
        within(panel).getByRole("button", { name: "Close details" })
      );
      await waitFor(() => expect(trigger).toHaveFocus());
      const followSourceLink = async (href: string) => {
        const details = await open();
        const link = await waitFor(() => {
          const match = within(details)
            .getAllByRole("link", { name: /Office plug/u })
            .find((item) => item.getAttribute("href") === href);
          if (!match) {
            throw new Error(`Missing Office plug link to ${href}`);
          }
          return match;
        });
        await expect(link).toHaveAttribute("href", href);
        await clickTarget(link);
        await waitFor(() => expect(details).not.toBeInTheDocument());
      };
      await followSourceLink(`/entities/${entityId(4)}`);
      await followSourceLink(`/devices/${deviceId(4)}`);
      await expect(control).toHaveAttribute("aria-checked", "false");
      await expect(commands).toHaveLength(0);
    });
  },
};
export const MeteringUnavailable: Story = {
  beforeEach: ({ msw }) => {
    msw.use(entityScenario(6, "unavailable"));
  },
  play: async ({ canvas }) => {
    await expect(await canvas.findByText("Unavailable")).toBeVisible();
    await expect(canvas.getByText("7.9")).toBeVisible();
  },
};
