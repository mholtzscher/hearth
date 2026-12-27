import type { Meta, StoryObj } from "@storybook/react-vite";
import { expect } from "storybook/test";

import { expectNoHorizontalOverflow } from "../../.storybook/play";
import DeviceFactsPage from "./device-facts-page";

const uuid = "01912345-6789-7abc-8def-0123456789ab";
const reading = {
  entity_id: `ent_${uuid}`,
  report_id: `obs_${uuid}`,
  received_at: "2026-02-01T10:15:30.000Z",
  sequence: 42,
  body: {
    kind: "reading",
    disposition: "applied",
    value: 21_500,
    previous_value: null,
  },
};
const meta = {
  title: "Pages/DeviceFactsPage",
  component: DeviceFactsPage,
  tags: ["ai-generated"],
  parameters: {
    docs: {
      description: {
        component:
          "Live Device Facts with connection gaps and a bounded list of recent arrivals.",
      },
    },
  },
  beforeEach: () => {
    const original = window.EventSource;
    class Feed extends EventTarget {
      constructor(url: string | URL) {
        super();
        if (!String(url).endsWith("/v1/debug/device-facts/stream")) {
          return;
        }
        queueMicrotask(() => {
          const send = (type: string, data: unknown) =>
            this.dispatchEvent(
              new MessageEvent(type, { data: JSON.stringify(data) })
            );
          send("open", null);
          send("gap", { reason: "connected" });
          send("fact", reading);
          send("gap", { reason: "overflow" });
          send("fact", {
            ...reading,
            sequence: 109,
            report_id: `evt_${uuid}`,
            body: { kind: "event", name: "pressed" },
          });
          send("fact", {});
        });
      }
      close() {
        this.dispatchEvent(new Event("close"));
      }
    }
    Object.defineProperty(window, "EventSource", {
      configurable: true,
      writable: true,
      value: Feed,
    });
    return () => {
      window.EventSource = original;
    };
  },
} satisfies Meta<typeof DeviceFactsPage>;
export default meta;
type Story = StoryObj<typeof meta>;
export const Live: Story = {
  play: async ({ canvas, userEvent }) => {
    const row = await canvas.findByRole("row", { name: /pressed/u });
    await expect(canvas.getByText(/1 malformed skipped/u)).toBeVisible();
    await expect(canvas.getByText(/1 overflow/u)).toBeVisible();
    row.focus();
    await userEvent.keyboard("{Enter}{ArrowDown}");
    await expect(canvas.getByText("Previous value")).toBeVisible();
    await userEvent.type(canvas.getByRole("searchbox"), "pressed");
    await expect(canvas.getAllByRole("row")).toHaveLength(2);
  },
};
export const Narrow: Story = {
  globals: { viewport: { value: "smallPhone", isRotated: false } },
  play: async ({ canvas, canvasElement, userEvent }) => {
    await userEvent.click(await canvas.findByText("pressed"));
    await expect(canvas.getByText("Process sequence")).toBeVisible();
    await expectNoHorizontalOverflow(canvasElement);
  },
};
