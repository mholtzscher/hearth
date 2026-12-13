import type { Meta, StoryObj } from "@storybook/react-vite";
import { delay, http, HttpResponse } from "msw";
import { expect, waitFor } from "storybook/test";

import { withPendingCommand } from "../../../../../.storybook/command-gate";
import { entityId } from "../../../../../.storybook/fixtures";
import {
  coreFixture,
  entityScenario,
} from "../../../../../.storybook/msw-handlers";
import { watchHeight } from "../../../../../.storybook/play";
import { BoundCover } from "./cover";

const meta = {
  title: "Components/Cards/Cover",
  component: BoundCover,
  tags: ["ai-generated"],
  args: {
    layout: "card",
    label: "Garage door",
    source: {
      kind: "entity-state",
      entity_id: entityId(401),
      entity_type: "hearth.cover/v1",
    },
  },
  parameters: {
    docs: {
      description: {
        component:
          "Reported cover position and motion. Interactive fixtures simulate Command rejection or a pending request, not physical motion.",
      },
    },
  },
} satisfies Meta<typeof BoundCover>;
export default meta;
type Story = StoryObj<typeof meta>;

export const Closed: Story = {
  play: async ({ canvas }) => {
    await expect(await canvas.findByText("Closed")).toBeVisible();
    await expect(canvas.getByText("0 % open")).toBeVisible();
  },
};
export const Tile: Story = {
  args: { layout: "tile" },
  play: async ({ canvas }) => {
    await expect(await canvas.findByText("Closed")).toBeVisible();
  },
};
export const NeverObserved: Story = {
  beforeEach: ({ msw }) => {
    msw.use(entityScenario(401, "unobserved"));
  },
  play: async ({ canvas }) => {
    await expect(await canvas.findByText("Never observed")).toBeVisible();
  },
};
const writableCover = coreFixture({
  entities: (entity) => {
    const cover = entity(401);
    cover.support.operations = { set: {}, stop: {} };
    return [cover];
  },
});

export const MotionCoverTile: Story = {
  name: "Motion · Tile opens",
  tags: ["motion"],
  args: { layout: "tile", confirm_open: false },
  parameters: writableCover,
  play: async ({ canvas, msw, userEvent }) => {
    const tile = canvas.getByRole("article", { name: "Garage door" });
    const control = await canvas.findByRole("button", {
      name: /Garage door, Closed/u,
    });
    await watchHeight(tile, async () => {
      await withPendingCommand(
        msw,
        entityId(401),
        { operation: "set", parameters: { position: 100 } },
        {
          pending: async () => {
            await userEvent.click(control);
            await expect(control).toHaveAttribute("aria-busy", "true");
            await expect(canvas.getByText("0 % open")).toBeVisible();
            await expect(tile).not.toHaveAttribute("data-on");
          },
          settled: async () => {
            await expect(await canvas.findByText("100 % open")).toBeVisible();
            await waitFor(() =>
              expect(control).not.toHaveAttribute("aria-busy")
            );
            await expect(tile).toHaveAttribute("data-on", "true");
          },
        }
      );
    });
  },
};

export const StopPendingOpening: Story = {
  args: { layout: "tile", confirm_open: false },
  parameters: writableCover,
  play: async ({ canvas, msw, userEvent }) => {
    const opening = Promise.withResolvers<undefined>();
    const commands: unknown[] = [];
    msw.use(
      http.post(
        `/v1/entities/${entityId(401)}/commands`,
        async ({ request }) => {
          commands.push(await request.json());
          if (commands.length === 1) {
            await opening.promise;
            return HttpResponse.json(
              { detail: "Interrupted" },
              { status: 502 }
            );
          }
          return HttpResponse.json({
            command_id: "cmd_story_stop",
            status: "dispatched",
          });
        }
      )
    );
    const control = await canvas.findByRole("button", {
      name: /Garage door, Closed.*Press to open/u,
    });
    await expect(control).toHaveAttribute("data-slot", "button");
    await watchHeight(canvas.getByRole("article"), async () => {
      try {
        control.focus();
        await userEvent.keyboard("{Enter}");
        await waitFor(() => expect(commands).toHaveLength(1));
        await expect(control).toHaveAccessibleName(/Press to stop/u);
        await expect(control).toHaveAttribute("aria-busy", "true");
        await expect(control).toHaveFocus();
        await userEvent.keyboard(" ");
        await waitFor(() =>
          expect(canvas.getByText("Stop sent.")).toBeVisible()
        );
        await expect(commands).toStrictEqual([
          { operation: "set", parameters: { position: 100 } },
          { operation: "stop", parameters: {} },
        ]);
        await expect(canvas.getByText("0 % open")).toBeVisible();
      } finally {
        opening.resolve(undefined);
      }
    });
  },
};

export const ConfirmOpening: Story = {
  name: "Motion · Rejected tile opening",
  tags: ["motion"],
  args: { layout: "tile" },
  decorators: [
    (Story) => (
      <div className="w-40">
        <Story />
      </div>
    ),
  ],
  parameters: writableCover,
  beforeEach: ({ msw }) => {
    msw.use(
      http.post(`/v1/entities/${entityId(401)}/commands`, () =>
        HttpResponse.json({ detail: "Rejected" }, { status: 502 })
      )
    );
  },
  play: async ({ canvas, userEvent }) => {
    const control = await canvas.findByRole("button", { name: /Garage door/u });
    await watchHeight(canvas.getByRole("article"), async () => {
      await userEvent.click(control);
      await expect(
        await canvas.findByText("Press again within 4 s to open.")
      ).toBeInTheDocument();
      await userEvent.click(
        canvas.getByRole("button", { name: /Garage door/u })
      );
      await expect(await canvas.findByRole("alert")).toHaveTextContent(
        "Change rejected. Try again."
      );
      await waitFor(() => expect(canvas.getByText("Rejected.")).toBeVisible());
    });
  },
};
export const ConfirmOpeningCard: Story = {
  name: "Motion · Rejected Open control",
  tags: ["motion"],
  decorators: [
    (Story) => (
      <div className="w-[248px]">
        <Story />
      </div>
    ),
  ],
  parameters: writableCover,
  beforeEach: ({ msw }) => {
    msw.use(
      http.post(`/v1/entities/${entityId(401)}/commands`, () =>
        HttpResponse.json({ detail: "Rejected" }, { status: 502 })
      )
    );
  },
  play: async ({ canvas, userEvent }) => {
    const open = await canvas.findByRole("button", {
      name: "Open Garage door",
    });
    await watchHeight(canvas.getByRole("article"), async () => {
      await userEvent.click(open);
      const confirm = await canvas.findByRole("button", {
        name: "Confirm open Garage door",
      });
      await expect(confirm).toBeVisible();
      await expect(confirm).toHaveTextContent("Confirm");
      await expect(getComputedStyle(confirm).backgroundColor).toBe(
        "rgb(255, 138, 61)"
      );
      await userEvent.click(confirm);
      await expect(await canvas.findByRole("alert")).toHaveTextContent(
        "Change rejected. Try again."
      );
    });
  },
};
export const RequestedPosition: Story = {
  args: { confirm_open: false },
  parameters: writableCover,
  beforeEach: ({ msw }) => {
    msw.use(
      http.post(`/v1/entities/${entityId(401)}/commands`, async () => {
        await delay("infinite");
        return HttpResponse.json({});
      })
    );
  },
  play: async ({ canvas, userEvent }) => {
    const open = await canvas.findByRole("button", {
      name: "Open Garage door",
    });
    await watchHeight(canvas.getByRole("article"), async () => {
      await userEvent.click(open);
      await expect(await canvas.findByText(/Opening/u)).toBeVisible();
      await expect(canvas.getByText("0 % open")).toBeVisible();
    });
  },
};
