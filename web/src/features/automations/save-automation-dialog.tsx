import { Button } from "../../components/button";
import {
  DecisionDialog,
  DecisionDialogCancel,
} from "../../components/decision-dialog";
import type { DraftChange } from "./draft-changes";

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
    <ul className="text-foreground my-4 grid max-h-[45dvh] gap-2 overflow-y-auto [overflow-wrap:anywhere]">
      {changes.map(({ key, label }) => (
        <li key={key}>{label}</li>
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
