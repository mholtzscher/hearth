import { XIcon } from "lucide-react";

import { Button } from "../../../components/button";
import type { AutomationDocument } from "../document";
import type { FlowNodeData } from "./flow-model";
import { cardIdentity, kindLook, useFlowWords } from "./flow-parts";
import type { FlowSummary, FlowWords } from "./flow-summaries";

export const summaryTitle = ({ subject, detail }: FlowSummary) =>
  detail ? `${subject} ${detail}` : subject;

export const panelTitle = (
  data: FlowNodeData,
  words: FlowWords,
  triggers: AutomationDocument["definition"]["triggers"]
) => {
  const header = cardIdentity(data, words, triggers);
  if (!header) {
    return { label: "", title: "" };
  }
  return {
    label: header.label,
    title:
      data.kind === "step"
        ? words.step(data.step)
        : summaryTitle(header.summary),
  };
};

export const PanelHeader = ({
  data,
  document,
  onClose,
}: {
  data: FlowNodeData;
  document: AutomationDocument;
  onClose: () => void;
}) => {
  const header = cardIdentity(
    data,
    useFlowWords(),
    document.definition.triggers
  );
  if (!header) {
    return null;
  }
  const { kind, label, summary } = header;
  const { icon: Icon, tone } = kindLook[kind];
  return (
    <header className="bg-gray-2 sticky top-0 z-10 flex shrink-0 items-start gap-2.5 px-4 py-3">
      <span
        className={`grid size-7 shrink-0 place-items-center rounded-md ${tone}`}
      >
        <Icon aria-hidden="true" className="size-4" />
      </span>
      <div className="min-w-0 flex-1 [overflow-wrap:anywhere]">
        <p className="text-caption text-muted-foreground">{label}</p>
        <h2 className="text-label font-medium whitespace-pre-wrap">
          {summary.subject}
        </h2>
        {summary.detail && (
          <p className="text-caption text-muted-foreground whitespace-pre-wrap">
            {summary.detail}
          </p>
        )}
      </div>
      <Button
        className="-mt-2 -mr-2 shrink-0"
        variant="ghost"
        size="icon-touch"
        aria-label="Close"
        onClick={onClose}
      >
        <XIcon aria-hidden="true" className="size-4" />
      </Button>
    </header>
  );
};
