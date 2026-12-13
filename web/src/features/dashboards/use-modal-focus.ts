import { bindLayer } from "@ui-sdk/core";
import { useEffect, useEffectEvent } from "react";
import type { RefObject } from "react";

/** Keep modal navigation inside its surface and restore the invoking control. */
export const useModalFocus = (
  container: RefObject<HTMLElement | null>,
  active: boolean,
  onClose: () => void,
  returnFocus: RefObject<HTMLElement | null>
) => {
  const close = useEffectEvent(onClose);
  useEffect(() => {
    const element = container.current;
    if (!active || !element) {
      return;
    }
    const previous = returnFocus.current;
    const siblings = new Map<HTMLElement, boolean>();
    // Inert siblings at every ancestor, without hiding the modal's own branch.
    for (
      let branch: HTMLElement | null = element;
      branch && branch !== document.body;
      branch = branch.parentElement
    ) {
      for (const sibling of branch.parentElement?.children ?? []) {
        if (sibling instanceof HTMLElement && sibling !== branch) {
          siblings.set(sibling, sibling.hasAttribute("inert"));
          sibling.toggleAttribute("inert", true);
        }
      }
    }
    const controls = () =>
      [
        ...element.querySelectorAll<HTMLElement>(
          'button:not(:disabled), a[href], input:not(:disabled), select:not(:disabled), textarea:not(:disabled), summary, [tabindex]:not([tabindex="-1"])'
        ),
      ].filter(
        (control) =>
          control.tabIndex >= 0 &&
          control.getClientRects().length > 0 &&
          !control.closest("[inert]")
      );
    element.focus();
    const unbindLayer = bindLayer(element, {
      onDismiss: (reason) => {
        if (reason === "escape-key") {
          close();
        }
      },
    });
    const keydown = (event: KeyboardEvent) => {
      if (event.key !== "Tab") {
        return;
      }
      const available = controls();
      const [first] = available;
      const last = available.at(-1);
      if (!(first && last)) {
        event.preventDefault();
        element.focus();
        return;
      }
      if (
        event.shiftKey &&
        (document.activeElement === first || document.activeElement === element)
      ) {
        event.preventDefault();
        last.focus();
      } else if (!event.shiftKey && document.activeElement === last) {
        event.preventDefault();
        first.focus();
      }
    };
    element.addEventListener("keydown", keydown);
    return () => {
      unbindLayer();
      element.removeEventListener("keydown", keydown);
      for (const [sibling, inert] of siblings) {
        sibling.toggleAttribute("inert", inert);
      }
      if (previous?.isConnected) {
        previous.focus();
      }
    };
  }, [active, container, returnFocus]);
};
