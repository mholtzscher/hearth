import { act, fireEvent, screen, waitFor } from "@testing-library/react";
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
 * Wait for the flow, which loads on first use, open the When card's panel if
 * needed, then commit a new name as a blur does.
 */
export const setAutomationName = async (value: string) => {
  if (!screen.queryByLabelText("Name")) {
    // Let React finish the lazy import before starting the card's DOM wait.
    await act(async () => {
      await vi.dynamicImportSettled();
    });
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
