import type { AutomationStep } from "../../api/types";

export const kindLabel: Record<AutomationStep["kind"], string> = {
  command: "Action",
  delay: "Wait",
  notification: "Message",
  function: "Function",
  sub_automation: "Run automation",
  set_variables: "Set variables",
  read_state: "Read state",
  if: "Check",
  choose: "Choose",
};
