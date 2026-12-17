import { ArrowRightIcon } from "lucide-react";

import { Button } from "../../components/button";
import {
  DecisionDialog,
  DecisionDialogCancel,
} from "../../components/decision-dialog";
import type { DraftChange } from "./draft-changes";

const marker = { Added: "+", Changed: "~", Removed: "−" };

export const SaveAutomationDialog = ({
  name,
  changes,
  onSave,
  onClose,
}: {
  name: string;
  changes: DraftChange[];
  onSave: () => void;
  onClose: () => void;
}) => (
  <DecisionDialog
    title={`Save ${changes.length} ${changes.length === 1 ? "change" : "changes"} to ${name}?`}
    onClose={onClose}
  >
    <ul className="text-label my-4 grid max-h-[min(45dvh,16rem)] gap-2 overflow-y-auto">
      {changes.map(({ key, kind, label, next }) => (
        <li
          key={key}
          data-change={kind}
          className="data-[change=Added]:text-success data-[change=Changed]:text-violet-text data-[change=Removed]:text-destructive flex min-w-0 gap-2"
        >
          <span
            aria-hidden="true"
            className="w-4 shrink-0 text-center font-mono font-bold"
          >
            {marker[kind]}
          </span>
          <span className="sr-only">{kind}: </span>
          <span
            title={next === undefined ? label : `${label} to ${next}`}
            className="min-w-0 [overflow-wrap:anywhere] sm:truncate"
          >
            {label}
            {next !== undefined && (
              <>
                {" "}
                <ArrowRightIcon
                  aria-hidden="true"
                  className="inline size-[1em] align-middle"
                />
                <span className="sr-only">to</span> {next}
              </>
            )}
          </span>
        </li>
      ))}
    </ul>
    <div className="flex flex-wrap justify-end gap-2">
      <DecisionDialogCancel render={<Button variant="outline" size="touch" />}>
        Keep editing
      </DecisionDialogCancel>
      <Button size="touch" onClick={onSave}>
        Save
      </Button>
    </div>
  </DecisionDialog>
);
