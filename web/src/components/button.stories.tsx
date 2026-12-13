import type { Meta, StoryObj } from "@storybook/react-vite";
import { PlusIcon } from "lucide-react";
import { createRef } from "react";
import type { MouseEvent } from "react";
import { Link, Route, Routes } from "react-router-dom";
import { expect, fn, waitFor, within } from "storybook/test";

import { expectNoHorizontalOverflow } from "../../.storybook/play.ts";
import { Button } from "./button.tsx";

const meta = {
  title: "Components/Button",
  component: Button,
  tags: ["ai-generated"],
  args: { children: "Save dashboard" },
  parameters: {
    docs: {
      description: {
        component:
          "Use the primary variant for the main action; outline for secondary actions. Hearth is dark-only.",
      },
    },
  },
} satisfies Meta<typeof Button>;
export default meta;
type Story = StoryObj<typeof meta>;

/** The primary action sends one explicit user intent. */
export const Primary: Story = {
  args: { onClick: fn() },
  play: async ({ canvas, userEvent, args }) => {
    await userEvent.click(
      canvas.getByRole("button", { name: "Save dashboard" })
    );
    await expect(args.onClick).toHaveBeenCalledTimes(1);
  },
};
export const Secondary: Story = {
  args: { variant: "outline", children: "Discard changes" },
};
export const Disabled: Story = { args: { disabled: true } };

/** Proves Tailwind and the production theme loaded. */
export const CssCheck: Story = {
  play: async ({ canvas }) => {
    const button = canvas.getByRole("button", { name: "Save dashboard" });
    await expect(getComputedStyle(button).backgroundColor).toBe(
      "rgb(255, 138, 61)"
    );
    await expect(getComputedStyle(button).fontFamily).toContain(
      "Figtree Variable"
    );
  },
};

export const Variants: Story = {
  render: () => (
    <div className="flex flex-wrap gap-3">
      <Button>Save dashboard</Button>
      <Button variant="outline">Discard changes</Button>
      <Button variant="secondary">Refresh</Button>
      <Button variant="ghost">More details</Button>
      <Button variant="destructive">Delete dashboard</Button>
      <Button variant="link">View history</Button>
    </div>
  ),
  play: ({ canvasElement }) => expectNoHorizontalOverflow(canvasElement),
};

export const Sizes: Story = {
  render: () => (
    <div className="flex flex-wrap items-center gap-3">
      <Button>Default</Button>
      <Button size="touch">Touch</Button>
      <Button size="icon" aria-label="Default icon">
        <PlusIcon />
      </Button>
      <Button size="icon-touch" aria-label="Touch icon">
        <PlusIcon />
      </Button>
      <Button size="touch" aria-label="Save dashboard ready">
        Save dashboard
      </Button>
      <Button size="touch" variant="outline" aria-label="Discard changes ready">
        Discard changes
      </Button>
      <Button size="touch" disabled aria-label="Save dashboard disabled">
        Save dashboard
      </Button>
      <Button
        size="touch"
        variant="outline"
        disabled
        aria-label="Discard changes disabled"
      >
        Discard changes
      </Button>
    </div>
  ),
  play: async ({ canvas, canvasElement }) => {
    const checks: unknown[] = [];
    for (const [name, height] of [
      ["Default", "32px"],
      ["Touch", "44px"],
      ["Default icon", "32px"],
      ["Touch icon", "44px"],
    ]) {
      const button = canvas.getByRole("button", { name });
      checks.push(
        expect(getComputedStyle(button).height).toBe(height),
        expect(getComputedStyle(button).borderRadius).toBe("8px")
      );
      if (name.includes("icon")) {
        checks.push(expect(getComputedStyle(button).width).toBe(height));
      }
    }
    await canvasElement.ownerDocument.fonts.ready;
    for (const [name, background, color, border, weight, opacity] of [
      [
        "Save dashboard ready",
        "rgb(255, 138, 61)",
        "rgb(31, 13, 0)",
        "rgb(255, 138, 61)",
        "600",
        "1",
      ],
      [
        "Discard changes ready",
        "rgb(12, 12, 12)",
        "rgb(244, 244, 244)",
        "rgb(31, 31, 31)",
        "400",
        "1",
      ],
      [
        "Save dashboard disabled",
        "rgb(31, 31, 31)",
        "rgb(125, 125, 125)",
        "rgb(31, 31, 31)",
        "600",
        "1",
      ],
      [
        "Discard changes disabled",
        "rgb(12, 12, 12)",
        "rgb(244, 244, 244)",
        "rgb(31, 31, 31)",
        "400",
        "0.5",
      ],
    ] as const) {
      const button = canvas.getByRole("button", { name });
      const style = getComputedStyle(button);
      // Glyph advances differ across Chromium builds; the contract is content + 12px padding + 1px border on each side.
      const text = canvasElement.ownerDocument.createRange();
      text.selectNodeContents(button);
      checks.push(
        expect(button.getBoundingClientRect().width).toBeCloseTo(
          text.getBoundingClientRect().width + 26,
          1
        )
      );
      for (const [property, value] of Object.entries({
        height: "44px",
        backgroundColor: background,
        color,
        borderColor: border,
        borderWidth: "1px",
        borderStyle: "solid",
        borderRadius: "8px",
        fontSize: "14px",
        fontWeight: weight,
        lineHeight: "21px",
        padding: "10px 12px",
        opacity,
      })) {
        checks.push(
          expect(
            style.getPropertyValue(
              property.replaceAll(
                /[A-Z]/gu,
                (letter) => `-${letter.toLowerCase()}`
              )
            ),
            `${name}: ${property}`
          ).toBe(value)
        );
      }
      checks.push(expect(style.fontFamily).toContain("Figtree Variable"));
      if (name.endsWith("disabled")) {
        checks.push(expect(button).toBeDisabled());
      }
    }
    checks.push(expectNoHorizontalOverflow(canvasElement));
    await Promise.all(checks);
  },
};

export const DisabledVariants: Story = {
  render: () => (
    <div className="flex flex-wrap gap-3">
      <Button disabled>Save dashboard</Button>
      <Button variant="outline" disabled>
        Discard changes
      </Button>
      <Button variant="secondary" disabled>
        Refresh
      </Button>
      <Button variant="ghost" disabled>
        More details
      </Button>
      <Button variant="destructive" disabled>
        Delete dashboard
      </Button>
      <Button variant="link" disabled>
        View history
      </Button>
    </div>
  ),
  play: async ({ canvas }) => {
    const checks: unknown[] = [];
    for (const button of canvas.getAllByRole("button")) {
      checks.push(expect(button).toBeDisabled());
    }
    await Promise.all(checks);
  },
};

export const KeyboardActivation: Story = {
  args: { size: "touch", onClick: fn() },
  play: async ({ canvas, userEvent, args }) => {
    await userEvent.tab();
    const button = canvas.getByRole("button", { name: "Save dashboard" });
    await expect(button).toHaveFocus();
    const style = getComputedStyle(button);
    await expect(style.height).toBe("44px");
    await expect(style.borderRadius).toBe("8px");
    await expect(style.outlineWidth).toBe("2px");
    await expect(style.outlineStyle).toBe("solid");
    await expect(style.outlineOffset).toBe("3px");
    await waitFor(() =>
      expect(getComputedStyle(button).outlineColor).toBe("rgb(167, 123, 255)")
    );
    await userEvent.keyboard("{Enter}");
    await userEvent.keyboard(" ");
    await expect(args.onClick).toHaveBeenCalledTimes(2);
  },
};

export const RouterLink: Story = {
  play: async ({ mount, userEvent }) => {
    const ref = createRef<HTMLAnchorElement>();
    const onClick = fn().mockImplementationOnce(
      (event: MouseEvent<HTMLElement>) => {
        event.preventDefault();
      }
    );
    const canvas = await mount(
      <Routes>
        <Route
          path="/"
          element={
            <Button
              size="touch"
              variant="outline"
              onClick={onClick}
              render={<Link ref={ref} to="/details" />}
            >
              Open details
            </Button>
          }
        />
        <Route path="/details" element={<h2>Dashboard details</h2>} />
      </Routes>
    );
    const link = canvas.getByRole("link", { name: "Open details" });
    await expect(canvas.queryByRole("button")).not.toBeInTheDocument();
    await expect(link).toBe(ref.current);
    await expect(link).toHaveAttribute("href", "/details");
    await expect(link).toHaveAttribute("data-variant", "outline");
    await expect(getComputedStyle(link).height).toBe("44px");
    await userEvent.tab();
    await expect(link).toHaveFocus();
    await userEvent.keyboard("{Enter}");
    await expect(onClick).toHaveBeenCalledTimes(1);
    await expect(link).toHaveFocus();
    await userEvent.click(link);
    await expect(
      await canvas.findByRole("heading", { name: "Dashboard details" })
    ).toBeVisible();
  },
};

export const ExplicitSubmit: Story = {
  play: async ({ mount, userEvent }) => {
    const submit = fn();
    const canvas = await mount(
      <form
        onSubmit={(event) => {
          event.preventDefault();
          submit();
        }}
      >
        <Button variant="outline">Preview</Button>
        <Button type="submit">Save dashboard</Button>
      </form>
    );
    await userEvent.click(canvas.getByRole("button", { name: "Preview" }));
    await expect(submit).not.toHaveBeenCalled();
    await userEvent.click(
      canvas.getByRole("button", { name: "Save dashboard" })
    );
    await expect(submit).toHaveBeenCalledTimes(1);
  },
};

export const PendingAndRetry: Story = {
  play: async ({ mount, userEvent, canvasElement }) => {
    const request = Promise.withResolvers<undefined>();
    const save = fn(() => Promise.resolve()).mockReturnValueOnce(
      request.promise
    );
    const canvas = await mount(
      <Button onClick={save}>
        {({ error }) => (error ? "Retry save" : "Save dashboard")}
      </Button>
    );
    const button = canvas.getByRole("button", { name: "Save dashboard" });
    const body = within(canvasElement.ownerDocument.body);
    await userEvent.click(button);
    await expect(button).toHaveFocus();
    await expect(button).toHaveAttribute("aria-busy", "true");
    await expect(button).toHaveAttribute("aria-disabled", "true");
    await expect(body.queryByText("Loading")).not.toBeInTheDocument();
    await userEvent.keyboard("{Enter} ");
    await userEvent.click(button);
    await expect(save).toHaveBeenCalledTimes(1);
    const announcement = await body.findByText(
      "Loading",
      {},
      { timeout: 2500 }
    );
    await expect(
      announcement.closest('[aria-live="polite"], [role="status"]')
    ).not.toBeNull();
    await expect(button).toHaveFocus();
    request.reject(new Error("Save failed"));
    await canvas.findByRole("button", { name: "Retry save" });
    await expect(button).not.toHaveAttribute("aria-busy", "true");
    await expect(button).toHaveFocus();
    await userEvent.keyboard("{Enter}");
    await expect(save).toHaveBeenCalledTimes(2);
    await expect(button).toHaveAccessibleName("Save dashboard");
    await expect(button).not.toHaveAttribute("aria-disabled", "true");
  },
};

export const Invalid: Story = {
  args: {
    variant: "outline",
    "aria-invalid": true,
    children: "Choose a destination",
  },
};
