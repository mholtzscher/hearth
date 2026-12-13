import { onTestFinished, vi } from "vitest";

// jsdom lacks the observers and animations used for sheet travel.
export const stubSheetLayout = () => {
  class SheetObserver {
    observe = vi.fn<() => void>();
    disconnect = vi.fn<() => void>();
  }
  vi.stubGlobal("IntersectionObserver", SheetObserver);
  vi.stubGlobal("ResizeObserver", SheetObserver);
  if ("animate" in Element.prototype) {
    return;
  }
  Object.defineProperty(Element.prototype, "animate", {
    configurable: true,
    value: () => ({
      cancel: vi.fn<Animation["cancel"]>(),
      pause: vi.fn<Animation["pause"]>(),
      finished: Promise.resolve(),
    }),
  });
  onTestFinished(() => {
    Reflect.deleteProperty(Element.prototype, "animate");
  });
};
