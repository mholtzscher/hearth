import { useState } from "react";
import type { ComponentType } from "react";

export const editorGrid = (Story: ComponentType) => (
  <div className="text-label grid gap-3">
    <Story />
  </div>
);

export const useEditorDraft = <Value,>(args: {
  value: Value;
  onChange: (next: Value) => void;
}) => {
  const [value, setValue] = useState(args.value);
  const [previous, setPrevious] = useState(args.value);
  if (args.value !== previous) {
    setPrevious(args.value);
    setValue(args.value);
  }
  return {
    value,
    onChange: (next: Value) => {
      args.onChange(next);
      setValue(next);
    },
  };
};
