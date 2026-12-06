import { fireEvent, screen, waitFor } from "@testing-library/react";
import { vi } from "vitest";

class ResizeObserverStub {
  observe() {
    return this;
  }
  unobserve() {
    return this;
  }
  disconnect() {
    return this;
  }
}

/**
 * jsdom lacks the layout APIs React Flow reads. With these stand-ins the
 * canvas renders its cards without measuring them, which is enough for tests
 * that act through the cards and their panel.
 */
export const stubFlowLayout = () => {
  vi.stubGlobal("ResizeObserver", ResizeObserverStub);
};

/**
 * Import the flow module that LazyAutomationFlow loads on first use. Awaiting
 * it in a hook keeps the cold module load, which can take seconds on a starved
 * CPU, out of the 1 s findBy/waitFor window of the first test that renders it.
 */
export const preloadFlow = () => import("./automation-flow");

/**
 * Wait for the flow, which loads on first use, open the When card's panel if
 * needed, then commit a new name as a blur does.
 */
export const setAutomationName = async (value: string) => {
  if (!screen.queryByLabelText("Name")) {
    const when = await waitFor(() => {
      const card = document.querySelector('[data-node-id="#start"]');
      if (!card) {
        throw new Error("The flow has no When card yet");
      }
      return card;
    });
    fireEvent.click(when);
  }
  const field = screen.getByLabelText("Name");
  fireEvent.change(field, { target: { value } });
  fireEvent.blur(field);
};
