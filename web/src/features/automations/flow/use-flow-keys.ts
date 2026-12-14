import type { KeyboardEvent as ReactKeyboardEvent } from "react";

import type { JsonPath } from "../../../api/automation-json";

const typing = (target: EventTarget | null) =>
  target instanceof HTMLElement &&
  (target.isContentEditable ||
    ["INPUT", "TEXTAREA", "SELECT"].includes(target.tagName));

/**
 * The canvas's keys, handled on its own element so two canvases on one page
 * never both react, and ignored while typing in a field: Enter or Space opens
 * the focused card, Escape closes the panel, Delete removes the selected Step,
 * and ⌘Z / Ctrl+Z undoes (with Shift, redoes).
 */
export const useFlowKeys = ({
  enabled,
  editable,
  opens,
  selectedPath,
  onOpen,
  onClose,
  onDelete,
  onUndo,
  onRedo,
}: {
  enabled: boolean;
  editable: boolean;
  /** Whether pressing Enter on this node id opens a panel. */
  opens: (id: string) => boolean;
  selectedPath: JsonPath | undefined;
  onOpen: (id: string) => void;
  onClose: () => void;
  onDelete: (path: JsonPath) => void;
  onUndo: () => void;
  onRedo: () => void;
}) => {
  const undoKey = (event: ReactKeyboardEvent) => {
    if (!editable || !(event.metaKey || event.ctrlKey)) {
      return false;
    }
    if (event.key.toLowerCase() !== "z") {
      return false;
    }
    event.preventDefault();
    if (event.shiftKey) {
      onRedo();
    } else {
      onUndo();
    }
    return true;
  };
  const openKey = (event: ReactKeyboardEvent) => {
    if (event.key !== "Enter" && event.key !== " ") {
      return false;
    }
    const id =
      event.target instanceof HTMLElement
        ? event.target.closest<HTMLElement>(".react-flow__node")?.dataset.id
        : undefined;
    if (!id || !opens(id)) {
      return false;
    }
    event.preventDefault();
    onOpen(id);
    return true;
  };
  const escape = (event: ReactKeyboardEvent) => {
    event.preventDefault();
    onClose();
  };
  return (event: ReactKeyboardEvent<HTMLElement>) => {
    if (!enabled || event.defaultPrevented) {
      return;
    }
    if (
      event.key === "Escape" &&
      event.target instanceof HTMLElement &&
      event.target.closest(".react-flow__node-toolbar") &&
      !event.target.closest(
        "[role=dialog], [role=menu], [role=listbox], [aria-haspopup][aria-expanded=true], [role=combobox][aria-expanded=true]"
      )
    ) {
      escape(event);
      return;
    }
    if (typing(event.target)) {
      return;
    }
    if (undoKey(event) || openKey(event)) {
      return;
    }
    // Panel and menu keys stay theirs: Escape in a menu closes only the menu,
    // and Delete on a focused button is not a request to delete the Step.
    const onCanvas =
      event.target instanceof HTMLElement &&
      event.target.closest(
        ".react-flow__node, .react-flow__pane, .react-flow"
      ) !== null &&
      event.target.closest(".react-flow__node-toolbar, [role=dialog]") === null;
    if (!onCanvas) {
      return;
    }
    if (event.key === "Escape") {
      escape(event);
      return;
    }
    if (
      editable &&
      selectedPath &&
      (event.key === "Delete" || event.key === "Backspace") &&
      // Only from a card or the canvas itself: never from a control on it,
      // such as Undo, JSON, a + button or the zoom controls.
      event.target instanceof HTMLElement &&
      event.target.closest(
        "button, a, [role=button], .react-flow__panel, .react-flow__controls"
      ) === null
    ) {
      event.preventDefault();
      onDelete(selectedPath);
    }
  };
};
