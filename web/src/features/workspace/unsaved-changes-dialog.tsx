import { Button } from "../../components/button";
import {
  DecisionDialog,
  DecisionDialogCancel,
  DecisionDialogDescription,
} from "../../components/decision-dialog";
import { SaveDiagnostics } from "./save-diagnostics";
import { useWorkspace } from "./workspace-context";

export const UnsavedChangesDialog = ({
  stay,
  proceed,
  discardAndLeave,
}: {
  stay: () => void;
  proceed: () => void;
  discardAndLeave: () => void;
}) => {
  const {
    automationDraft,
    canvasDraft: draft,
    context,
    diagnostics,
    editorValid,
    error,
    reload,
    save,
    saving,
  } = useWorkspace();
  const canSave = editorValid && (!!automationDraft || !!context);
  return (
    <DecisionDialog title="Keep your changes?" onClose={stay} pending={saving}>
      <DecisionDialogDescription>
        This draft has unsaved changes. Save it, discard it, or stay here.
      </DecisionDialogDescription>
      {!editorValid && (
        <output className="text-muted-foreground mt-[14px] mb-5 block">
          Fix or discard the invalid editor values before saving.
        </output>
      )}
      {error && (
        <p className="text-muted-foreground mt-[14px] mb-5" role="alert">
          {error}
        </p>
      )}
      <SaveDiagnostics issues={diagnostics} />
      <div className="flex flex-wrap justify-end gap-2">
        <DecisionDialogCancel
          render={<Button variant="outline" size="touch" disabled={saving} />}
        >
          Stay
        </DecisionDialogCancel>
        <Button
          variant="outline"
          size="touch"
          disabled={saving}
          onClick={discardAndLeave}
        >
          Discard
        </Button>
        {error && draft?.base && (
          <>
            <Button
              variant="outline"
              size="touch"
              disabled={saving}
              onClick={() => {
                reload().catch(() => null);
                stay();
              }}
            >
              Reload saved version
            </Button>
            <Button
              variant="outline"
              size="touch"
              disabled={saving || !canSave}
              onClick={async () => {
                const ok = await save(true);
                if (ok) {
                  proceed();
                }
              }}
            >
              Save as new
            </Button>
          </>
        )}
        <Button
          size="touch"
          disabled={saving || !canSave}
          onClick={async () => {
            const ok = await save();
            if (ok) {
              proceed();
            }
          }}
        >
          {automationDraft?.document.definition.enabled
            ? "Save and enable"
            : "Save"}
        </Button>
      </div>
    </DecisionDialog>
  );
};
