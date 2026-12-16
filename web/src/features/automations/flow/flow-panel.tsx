import { useCallback, useEffect, useRef, useState } from "react";
import type { ReactNode } from "react";

import type { JsonPath } from "../../../api/automation-json";
import type { AutomationStep } from "../../../api/types";
import { Button } from "../../../components/button";
import { usePhoneLayout } from "../../../components/details-surface";
import { Input } from "../../../components/input";
import { Switch } from "../../../components/switch";
import { useHouseholdTime } from "../../household/household-settings";
import type { ReadReferences } from "../automation-read";
import { Condition } from "../condition-editor";
import type { Context } from "../condition-editor";
import { editAutomationDocument, sequenceDocument } from "../document";
import type { AutomationDocument } from "../document";
import { graphAdmissionId } from "../graph/graph-model";
import { RunDetails } from "../graph/run-details";
import { TriggerEditor } from "../trigger-editor";
import { CommandFields } from "./command-fields";
import {
  addOnlyIf,
  addSide,
  deleteStep,
  moveStep,
  replaceAt,
  setField,
  siblingCount,
  within,
} from "./flow-edits";
import type { EditContext } from "./flow-edits";
import type { FlowFacts } from "./flow-facts";
import {
  DurationInput,
  Field,
  HeldBack,
  LazyInput,
  SourceEditor,
  StepSelect,
} from "./flow-fields";
import { focusTarget, startNodeId } from "./flow-model";
import type { FlowNodeData } from "./flow-model";
import { useFlowWords } from "./flow-parts";
import type { FlowRunNode } from "./flow-run";
import { PanelHeader, summaryTitle } from "./panel-header";
import { ExactConfiguration, PlanDetails } from "./plan-details";
import type { Commit } from "./use-flow-history";

export { panelTitle } from "./panel-header";

/** Whether a held-back field's path lies inside `path`; field keys are JSON paths. */
const heldInside = (invalid: Record<string, string>, path: JsonPath) =>
  Object.keys(invalid).some((key) => {
    if (!key.startsWith("[")) {
      return false;
    }
    const held: unknown = JSON.parse(key);
    return Array.isArray(held) && within(held as JsonPath, path);
  });

/** The production editors' context, plus the panel's own guarded edits. */
type EditorContext = Context & {
  hold: (key: string, held: boolean) => void;
  /** Commits a change that moves, removes or adds parts; refused while a field is held back. */
  reshape: Commit;
  applyChoiceCondition: Commit;
};

/** Adapt the canvas's commit to the production editors' context. */
const useEditorContext = (
  document: AutomationDocument,
  facts: FlowFacts,
  submit: Commit,
  onValidityChange: ((valid: boolean) => void) | undefined
): EditorContext => {
  const [invalidFields, setInvalidFields] = useState<Record<string, string>>(
    {}
  );
  // Text a field can't accept yet holds Save back; closing the panel drops it.
  const valid = Object.keys(invalidFields).length === 0;
  // The guards read the latest map, so a field that releases its own hold and
  // then applies in the same click is not refused by its stale self.
  const latest = useRef(invalidFields);
  const setInvalid = useCallback((key: string, value: string | null) => {
    const previous = latest.current;
    const next =
      value === null
        ? Object.fromEntries(
            Object.entries(previous).filter(([field]) => field !== key)
          )
        : { ...previous, [key]: value };
    latest.current = next;
    setInvalidFields(next);
  }, []);
  const commit: Commit = (update) =>
    submit((doc) => {
      if (
        Object.keys(latest.current).some((key) => key.startsWith("source:"))
      ) {
        throw new Error(
          "Apply or reset the JSON draft before editing other fields."
        );
      }
      return update(doc);
    });
  const settled = () => Object.keys(latest.current).length === 0;
  const hold = useCallback(
    (key: string, held: boolean) => setInvalid(key, held ? "" : null),
    [setInvalid]
  );
  // The host may pass a new callback each render; only closing resets validity.
  const report = useRef(onValidityChange);
  useEffect(() => {
    report.current = onValidityChange;
  });
  useEffect(() => {
    report.current?.(valid);
  }, [valid]);
  useEffect(() => () => report.current?.(true), []);
  return {
    document,
    resources: {
      entities: [...facts.entities],
    },
    commit,
    apply: (path, raw) => {
      commit((doc) => {
        // Replacing a part would orphan any held-back field inside it.
        if (heldInside(latest.current, path)) {
          throw new Error(
            "Fix or reset the highlighted field before changing what holds it."
          );
        }
        return editAutomationDocument(doc, path, raw);
      });
    },
    sequence: (path, update) => {
      commit((doc) => {
        // Keys hold array indices, so a held-back draft could land elsewhere.
        if (!settled()) {
          throw new Error(
            "Fix or reset the highlighted field before adding or removing parts."
          );
        }
        return sequenceDocument(doc, path, update);
      });
    },
    // Moving, removing or adding parts shifts the paths held-back fields are
    // keyed by, so it waits until every field holds text it can apply.
    reshape: (update) =>
      commit((doc) => {
        if (!settled()) {
          throw new Error(
            "Fix or reset the highlighted field before moving, adding or removing parts."
          );
        }
        return update(doc);
      }),
    // Replacing one condition preserves the paths and keys of sibling JSON drafts.
    applyChoiceCondition: (update) =>
      submit((doc) => {
        if (
          Object.keys(latest.current).some((key) => !key.startsWith("source:"))
        ) {
          throw new Error(
            "Fix or reset the highlighted field before applying this condition."
          );
        }
        return update(doc);
      }),
    invalid: invalidFields,
    setInvalid,
    hold,
  };
};

const Section = ({
  onFocus,
  title,
  children,
}: {
  title?: ReactNode;
  onFocus?: () => void;
  children: ReactNode;
}) => (
  <section
    onFocusCapture={onFocus}
    className="border-border mx-4 grid min-w-0 grid-cols-1 gap-3 border-t py-3"
  >
    {title && (
      <h3 className="text-label font-medium [overflow-wrap:anywhere]">
        {title}
      </h3>
    )}
    {children}
  </section>
);

const StepFields = ({
  document,
  step,
  path,
  commit,
}: {
  document: AutomationDocument;
  step: AutomationStep;
  path: JsonPath;
  commit: Commit;
}) => {
  const { facts } = useFlowWords();
  const set = (key: string, value: unknown) =>
    commit((doc) => setField(doc, [...path, key], value));
  switch (step.kind) {
    case "delay": {
      return (
        <DurationInput
          labeled
          ms={step.duration_ms}
          onCommit={(ms) => set("duration_ms", ms)}
        />
      );
    }
    case "command": {
      return (
        <CommandFields
          step={step}
          document={document}
          path={path}
          commit={commit}
        />
      );
    }
    case "notification": {
      return (
        <>
          <StepSelect
            label="Send to"
            value={step.destination_id}
            options={facts.destinations.map(({ id, name }) => ({
              value: id,
              label: name,
            }))}
            onChange={(value) => set("destination_id", value)}
          />
          <Field
            label={step.title === undefined ? "Title expression" : "Title"}
          >
            <LazyInput
              value={step.title === undefined ? step.title_expr : step.title}
              onCommit={(value) =>
                set(step.title === undefined ? "title_expr" : "title", value)
              }
            />
          </Field>
          <Field
            label={
              step.message === undefined ? "Message expression" : "Message"
            }
          >
            <LazyInput
              multiline
              value={
                step.message === undefined ? step.message_expr : step.message
              }
              onCommit={(value) =>
                set(
                  step.message === undefined ? "message_expr" : "message",
                  value
                )
              }
            />
          </Field>
        </>
      );
    }
    case "sub_automation": {
      return (
        <StepSelect
          label="Automation"
          value={step.automation_id}
          options={facts.automations.map(({ id, name }) => ({
            value: id,
            label: name,
          }))}
          onChange={(value) => set("automation_id", value)}
        />
      );
    }
    default: {
      return (
        <p className="text-label text-muted-foreground">
          No form for this kind of Step yet; edit it as JSON below.
        </p>
      );
    }
  }
};

export interface FlowPanelProps {
  data: FlowNodeData;
  tool?: "settings" | "add-trigger";
  document: AutomationDocument;
  /** Names for the exact configuration and Run evidence. */
  refs: ReadReferences;
  editable: boolean;
  editContext: EditContext;
  commit: Commit;
  /** What a drawn Run did at this card. */
  run?: FlowRunNode;
  /** Whether every field holds text it can apply; false holds Save back. */
  onValidityChange?: (valid: boolean) => void;
  onInserted: (id: string) => void;
  onAsk?: (text: string, focus: string) => void;
  askDisabled?: boolean;
  onBranchFocus?: (target: string) => void;
  onClose: () => void;
}

/** Reading a card: what a drawn Run did there, else exactly what is configured. */
const ViewPanel = ({ data, document, refs, run, onClose }: FlowPanelProps) => {
  const household = useHouseholdTime();
  return (
    <>
      <PanelHeader data={data} document={document} onClose={onClose} />
      {run?.details ? (
        <Section>
          <RunDetails
            refs={refs}
            zone={household.zone}
            words={run.details.words}
            times={run.details.times}
            exact={<ExactConfiguration data={data} refs={refs} />}
          />
        </Section>
      ) : (
        <PlanDetails
          refs={refs}
          data={data}
          document={document}
          zone={household.zone}
        />
      )}
    </>
  );
};

/** Move a Step, or a whole check, one place within its sequence. */
const StepMoves = ({
  document,
  path,
  reshape,
}: {
  document: AutomationDocument;
  path: JsonPath;
  reshape: Commit;
}) => {
  const index = Number(path.at(-1));
  return (
    <>
      <Button
        size="touch"
        variant="outline"
        disabled={index === 0}
        onClick={() => reshape((doc) => moveStep(doc, path, -1))}
      >
        Move up
      </Button>
      <Button
        size="touch"
        variant="outline"
        disabled={index === siblingCount(document, path) - 1}
        onClick={() => reshape((doc) => moveStep(doc, path, 1))}
      >
        Move down
      </Button>
    </>
  );
};

/** What the floating panel beside the selected card shows. */
export const FlowPanel = (props: FlowPanelProps) =>
  props.editable ? <EditPanel {...props} /> : <ViewPanel {...props} />;

/** Holds the panel's field validity, which Save waits on, around its body. */
const EditPanel = (props: FlowPanelProps) => {
  const words = useFlowWords();
  const [question, setQuestion] = useState("");
  const focus =
    props.tool === "settings" ? "automation" : focusTarget(props.data);
  const ctx = useEditorContext(
    props.document,
    words.facts,
    props.commit,
    props.onValidityChange
  );
  return (
    <HeldBack.Provider value={ctx.hold}>
      <PanelHeader
        tool={props.tool}
        data={props.data}
        document={props.document}
        onClose={props.onClose}
      />
      {props.onAsk && focus && props.tool !== "add-trigger" && (
        <form
          className="flex gap-2 px-4 py-2"
          onSubmit={(event) => {
            event.preventDefault();
            if (question.trim() && !props.askDisabled) {
              props.onClose();
              props.onAsk?.(question.trim(), focus);
            }
          }}
        >
          <Input
            size="touch"
            className="min-w-0 flex-1"
            aria-label="Ask Hearth about this"
            placeholder="Ask Hearth about this…"
            maxLength={4000}
            value={question}
            onValueChange={setQuestion}
          />
          <Button
            type="submit"
            variant="outline"
            size="touch"
            disabled={!question.trim() || props.askDisabled}
          >
            Ask
          </Button>
        </form>
      )}
      <EditPanelBody {...props} ctx={ctx} />
    </HeldBack.Provider>
  );
};

const EditPanelBody = ({
  data,
  document,
  editContext,
  onClose,
  onInserted,
  onBranchFocus,
  tool,
  ctx,
}: FlowPanelProps & { ctx: EditorContext }) => {
  const phone = usePhoneLayout();
  const words = useFlowWords();
  const { reshape, commit } = ctx;
  if (tool === "settings") {
    return (
      <>
        <Section>
          <Field label="Name">
            <LazyInput
              value={document.definition.name}
              onCommit={(value) =>
                commit((doc) => setField(doc, ["name"], value))
              }
            />
          </Field>
          <div className="text-label flex items-center justify-between gap-3">
            <span>Automatic Runs</span>
            <Switch
              size="touch"
              aria-label="Automatic Runs"
              checked={document.definition.enabled}
              onCheckedChange={(checked) =>
                commit((doc) => setField(doc, ["enabled"], checked))
              }
            />
          </div>
        </Section>
        {!document.definition.conditions && (
          <Section>
            <Button
              size="touch"
              variant="outline"
              disabled={!editContext.entityId}
              onClick={() => {
                if (reshape((doc) => addOnlyIf(doc, editContext))) {
                  onInserted(graphAdmissionId);
                }
              }}
            >
              Add an Only if
            </Button>
          </Section>
        )}
        <Section>
          <SourceEditor
            document={document}
            path={[]}
            commit={reshape}
            label="Edit the whole Automation as JSON"
          />
        </Section>
      </>
    );
  }
  switch (data.kind) {
    case "start": {
      return (
        <Section>
          <TriggerEditor
            ctx={ctx}
            triggerId={tool === "add-trigger" ? undefined : data.trigger?.id}
            onAdd={(id, source) => {
              const added = reshape((doc) =>
                sequenceDocument(doc, ["triggers"], (children) => [
                  ...children,
                  source,
                ])
              );
              if (added) {
                onInserted(
                  startNodeId(id, document.definition.triggers.length + 1)
                );
              }
            }}
            onRemove={(index) => {
              const removed = reshape((doc) =>
                sequenceDocument(doc, ["triggers"], (children) =>
                  children.filter((_, i) => i !== index)
                )
              );
              if (removed) {
                onClose();
              }
            }}
          />
        </Section>
      );
    }
    case "admission": {
      return (
        <>
          <Section>
            <Condition
              ctx={ctx}
              value={data.condition}
              path={data.path}
              reached={false}
            />
            <SourceEditor
              document={document}
              path={data.path}
              commit={reshape}
              label="Edit condition as JSON"
            />
          </Section>
          <Section>
            <Button
              size="touch"
              variant="ghost"
              className="text-destructive ml-auto"
              onClick={() =>
                reshape((doc) => replaceAt(doc, ["conditions"], undefined)) &&
                onClose()
              }
            >
              Remove Only if
            </Button>
          </Section>
        </>
      );
    }
    case "step": {
      const { step, path } = data;
      return (
        <>
          <Section>
            <StepFields
              document={document}
              step={step}
              path={path}
              commit={commit}
            />
          </Section>
          <Section>
            <SourceEditor
              document={document}
              path={path}
              commit={reshape}
              label="Edit as JSON"
            />
          </Section>
          <Section>
            <div className="flex flex-wrap items-center gap-1">
              <StepMoves document={document} path={path} reshape={reshape} />
              <Button
                size="touch"
                variant="ghost"
                className="text-destructive ml-auto"
                onClick={() =>
                  reshape((doc) => deleteStep(doc, path)) && onClose()
                }
              >
                Delete
              </Button>
            </div>
            {!phone && (
              <p className="text-caption text-muted-foreground">
                Or drag the card onto any + to move it.
              </p>
            )}
          </Section>
        </>
      );
    }
    case "check": {
      const { step, path } = data;
      const remove = (
        <Button
          size="touch"
          variant="ghost"
          className="text-destructive ml-auto"
          onClick={() => reshape((doc) => deleteStep(doc, path)) && onClose()}
        >
          Delete with its Steps
        </Button>
      );
      if (step.kind === "if") {
        return (
          <>
            <Section title="Continue on Yes when">
              <Condition
                ctx={ctx}
                value={step.conditions}
                path={[...path, "conditions"]}
                reached
              />
              <SourceEditor
                document={document}
                path={[...path, "conditions"]}
                commit={reshape}
                label="Edit condition as JSON"
              />
            </Section>
            <Section>
              <div className="flex flex-wrap items-center gap-1">
                {step.else ? (
                  <Button
                    size="touch"
                    variant="outline"
                    onClick={() =>
                      reshape((doc) =>
                        replaceAt(doc, [...path, "else"], undefined)
                      )
                    }
                  >
                    Remove the No Steps
                  </Button>
                ) : (
                  <Button
                    size="touch"
                    variant="outline"
                    onClick={() =>
                      reshape((doc) => addSide(doc, path, "else", editContext))
                    }
                  >
                    Add Steps for No
                  </Button>
                )}
                <StepMoves document={document} path={path} reshape={reshape} />
                {remove}
              </div>
            </Section>
          </>
        );
      }
      return (
        <>
          {step.branches.map((branch, index) => {
            const branchPath = [...path, "branches", index];
            const conditionPath = [...branchPath, "conditions"];
            const title = summaryTitle(
              words.conditionCard(
                branch.conditions,
                conditionPath,
                document.definition.triggers
              )
            );
            return (
              <Section
                key={branch.id}
                title={title}
                onFocus={() =>
                  onBranchFocus?.(`branch:${step.id}/${branch.id}`)
                }
              >
                <Condition
                  ctx={ctx}
                  value={branch.conditions}
                  path={conditionPath}
                  reached
                />
                <SourceEditor
                  document={document}
                  path={conditionPath}
                  commit={ctx.applyChoiceCondition}
                  label={`Edit condition as JSON: ${title}`}
                />
                {step.branches.length > 1 && (
                  <div className="flex flex-wrap items-center gap-1">
                    {/* The first choice that matches runs, so order matters. */}
                    <Button
                      size="touch"
                      variant="outline"
                      aria-label={`Move up: ${title}`}
                      disabled={index === 0}
                      onClick={() =>
                        reshape((doc) => moveStep(doc, branchPath, -1))
                      }
                    >
                      Move up
                    </Button>
                    <Button
                      size="touch"
                      variant="outline"
                      aria-label={`Move down: ${title}`}
                      disabled={index === step.branches.length - 1}
                      onClick={() =>
                        reshape((doc) => moveStep(doc, branchPath, 1))
                      }
                    >
                      Move down
                    </Button>
                    <Button
                      size="touch"
                      variant="ghost"
                      aria-label={`Remove choice: ${title}`}
                      onClick={() =>
                        reshape((doc) => replaceAt(doc, branchPath, undefined))
                      }
                    >
                      Remove choice
                    </Button>
                  </div>
                )}
              </Section>
            );
          })}
          <Section>
            <div className="flex flex-wrap items-center gap-1">
              <Button
                size="touch"
                variant="outline"
                disabled={!editContext.entityId}
                onClick={() =>
                  reshape((doc) => addSide(doc, path, "branch", editContext))
                }
              >
                Add choice
              </Button>
              {step.default ? (
                <Button
                  size="touch"
                  variant="outline"
                  onClick={() =>
                    reshape((doc) =>
                      replaceAt(doc, [...path, "default"], undefined)
                    )
                  }
                >
                  Remove Otherwise
                </Button>
              ) : (
                <Button
                  size="touch"
                  variant="outline"
                  onClick={() =>
                    reshape((doc) => addSide(doc, path, "default", editContext))
                  }
                >
                  Add Otherwise
                </Button>
              )}
              <StepMoves document={document} path={path} reshape={reshape} />
              {remove}
            </div>
          </Section>
        </>
      );
    }
    default: {
      return null;
    }
  }
};
