// jsdom hides even open UI SDK popups because it lacks the native top layer.
if ("jsdom" in globalThis && !("showPopover" in HTMLElement.prototype)) {
  const style = document.createElement("style");
  style.textContent = "[popover][data-open] { display: block !important }";
  document.head.append(style);
}
