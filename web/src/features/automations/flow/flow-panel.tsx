import { XIcon } from "lucide-react";
import { useCallback, useEffect, useRef, useState } from "react";
import type { ReactNode } from "react";

import type { JsonPath } from "../../../api/automation-json";
import type { AutomationStep } from "../../../api/types";
import { Button } from "../../../components/button";
import { usePhoneLayout } from "../../../components/details-surface";
import { Select } from "../../../components/select";
import type { SelectOption } from "../../../components/select";
import { Switch } from "../../../components/switch";
import { useHouseholdTime } from "../../household/household-settings";
import type { ReadReferences } from "../automation-read";
import {
  ConditionText,
  StepCopy,
  TriggerText,
  entityLabelText,
} from "../automation-read";
import { Condition } from "../condition-editor";
import type { Context } from "../condition-editor";
import {
  documentValue,
  editAutomationDocument,
  sequenceDocument,
} from "../document";
import type { AutomationDocument } from "../document";
import { RunDetails } from "../graph/run-details";
import { TriggerEditor } from "../trigger-editor";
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
import { commandable, operationsOf } from "./flow-facts";
import {
  DurationInput,
  Field,
  HeldBack,
  LazyInput,
  SourceEditor,
} from "./flow-fields";
import type { FlowNodeData } from "./flow-model";
import { kindLabel } from "./flow-parts";
import type { FlowRunNode } from "./flow-run";
import { useFlowWords } from "./flow-words";
import type { FlowFacts, FlowSummary } from "./flow-words";
import type { Commit } from "./use-flow-history";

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
};

/** Adapt the canvas's commit to the production editors' context. */
const useEditorContext = (
  document: AutomationDocument,
  facts: FlowFacts,
  commit: Commit,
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
    apply: (path, raw) => {
      commit((doc) => {
        // A field applies its own value at the root; anything narrower replaces
        // a part, and would orphan a held-back field inside it.
        if (path.length > 0 && heldInside(latest.current, path)) {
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
    invalid: invalidFields,
    setInvalid,
    hold,
  };
};

const Section = ({
  title,
  children,
}: {
  title?: ReactNode;
  children: ReactNode;
}) => (
  <section className="border-border grid gap-2.5 border-t px-4 py-3.5 first:border-t-0">
    {title && (
      <h3 className="text-caption text-muted-foreground font-semibold tracking-wide [overflow-wrap:anywhere] uppercase">
        {title}
      </h3>
    )}
    {children}
  </section>
);

const StepSelect = ({
  label,
  value,
  fallback = value,
  options,
  onChange,
}: {
  label: string;
  value: string;
  fallback?: string;
  options: SelectOption[];
  onChange: (value: string) => void;
}) => (
  <Field label={label}>
    <Select
      aria-label={label}
      value={value}
      options={
        options.some((option) => option.value === value)
          ? options
          : [{ value, label: fallback }, ...options]
      }
      onValueChange={(next) => {
        if (next !== null) {
          onChange(next);
        }
      }}
    />
  </Field>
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
        <Field label="How long">
          <DurationInput
            ms={step.duration_ms}
            onCommit={(ms) => set("duration_ms", ms)}
          />
        </Field>
      );
    }
    case "command": {
      const entity = facts.entities.find((e) => e.id === step.entity_id);
      const operations = operationsOf(entity?.support);
      // Only Entities with Operations can take a Command; one already set stays.
      const targets = facts.entities.filter(commandable);
      return (
        <>
          <StepSelect
            label="Device"
            value={step.entity_id}
            fallback={entity?.name ?? step.entity_id}
            options={targets.map((candidate) => ({
              value: candidate.id,
              label: entityLabelText(
                candidate.name,
                facts.devices.find(
                  (device) => device.id === candidate.device_id
                )?.name
              ),
            }))}
            onChange={(value) => set("entity_id", value)}
          />
          {operations.length ? (
            <StepSelect
              label="Operation"
              value={step.operation}
              options={operations.map((value) => ({ value, label: value }))}
              onChange={(value) => set("operation", value)}
            />
          ) : (
            <Field label="Operation">
              <LazyInput
                value={step.operation}
                onCommit={(value) => set("operation", value)}
              />
            </Field>
          )}
          {step.parameters !== undefined && (
            <Field label="Parameters">
              <LazyInput
                className="font-mono"
                value={documentValue(document, [...path, "parameters"])}
                onCommit={(value) =>
                  commit((doc) =>
                    replaceAt(doc, [...path, "parameters"], value)
                  )
                }
              />
            </Field>
          )}
        </>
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
          {step.title !== undefined && (
            <Field label="Title">
              <LazyInput
                value={step.title}
                onCommit={(value) => set("title", value)}
              />
            </Field>
          )}
          {step.message !== undefined && (
            <Field label="Message">
              <LazyInput
                value={step.message}
                onCommit={(value) => set("message", value)}
              />
            </Field>
          )}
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
  onTriggerAdded: (id: string) => void;
  onClose: () => void;
}

const Header = ({
  label,
  title,
  onClose,
}: {
  label: string;
  title: string;
  onClose: () => void;
}) => (
  <header className="bg-gray-2/95 border-border sticky top-0 z-10 flex items-start gap-2 border-b px-4 py-3 backdrop-blur">
    <div className="min-w-0 flex-1">
      <p className="text-caption text-violet-text">{label}</p>
      <h2 className="text-label font-semibold [overflow-wrap:anywhere]">
        {title}
      </h2>
    </div>
    <Button variant="ghost" size="icon" aria-label="Close" onClick={onClose}>
      <XIcon />
    </Button>
  </header>
);

/** The card as configured, in the read view's exact wording. */
const Exact = ({
  data,
  refs,
}: {
  data: FlowNodeData;
  refs: ReadReferences;
}) => {
  switch (data.kind) {
    case "start": {
      const { trigger, definition } = data;
      if (!trigger) {
        return <>No Triggers: started by hand or by another Automation</>;
      }
      const index = definition.triggers.findIndex(
        ({ id }) => id === trigger.id
      );
      return (
        <TriggerText ctx={refs} trigger={trigger} path={["triggers", index]} />
      );
    }
    case "admission": {
      return (
        <ConditionText ctx={refs} condition={data.condition} path={data.path} />
      );
    }
    case "step": {
      return <StepCopy ctx={refs} step={data.step} path={data.path} />;
    }
    case "check": {
      const { step, path } = data;
      return step.kind === "if" ? (
        <ConditionText
          ctx={refs}
          condition={step.conditions}
          path={[...path, "conditions"]}
        />
      ) : (
        <ol className="m-0 grid gap-1 ps-5">
          {step.branches.map((branch, index) => (
            <li key={branch.id}>
              <ConditionText
                ctx={refs}
                condition={branch.conditions}
                path={[...path, "branches", index, "conditions"]}
              />
            </li>
          ))}
        </ol>
      );
    }
    default: {
      return null;
    }
  }
};

const summaryTitle = ({ subject, detail }: FlowSummary) =>
  detail ? `${subject} ${detail}` : subject;

/** What a card's panel is called: its kind, and what it does. */
export const panelTitle = (
  data: FlowNodeData,
  words: ReturnType<typeof useFlowWords>,
  triggers: AutomationDocument["definition"]["triggers"]
): { label: string; title: string } => {
  switch (data.kind) {
    case "start": {
      return {
        label: "When",
        title: data.trigger
          ? summaryTitle(words.triggerCard(data.trigger))
          : "What starts it",
      };
    }
    case "admission": {
      return {
        label: "Only if",
        title: summaryTitle(
          words.conditionCard(data.condition, data.path, triggers)
        ),
      };
    }
    case "step": {
      return { label: kindLabel[data.step.kind], title: words.step(data.step) };
    }
    case "check": {
      return data.step.kind === "if"
        ? {
            label: "Check",
            title: summaryTitle(
              words.conditionCard(
                data.step.conditions,
                [...data.path, "conditions"],
                triggers
              )
            ),
          }
        : { label: "Choose", title: "Do the first of these that applies" };
    }
    default: {
      return { label: "", title: "" };
    }
  }
};

/** Reading a card: what a drawn Run did there, else exactly what is configured. */
const ViewPanel = ({ data, document, refs, run, onClose }: FlowPanelProps) => {
  const words = useFlowWords();
  const household = useHouseholdTime();
  const { label, title } = panelTitle(
    data,
    words,
    document.definition.triggers
  );
  const exact = <Exact data={data} refs={refs} />;
  return (
    <>
      <Header label={label} title={title} onClose={onClose} />
      <Section>
        {run?.details ? (
          <RunDetails
            refs={refs}
            zone={household.zone}
            words={run.details.words}
            times={run.details.times}
            exact={exact}
          />
        ) : (
          <dl className="m-0 grid gap-[3px]">
            <dt className="text-label text-muted-foreground">Configured as</dt>
            <dd className="m-0">{exact}</dd>
          </dl>
        )}
      </Section>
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
        variant="outline"
        disabled={index === 0}
        onClick={() => reshape((doc) => moveStep(doc, path, -1))}
      >
        Move up
      </Button>
      <Button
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
  const ctx = useEditorContext(
    props.document,
    words.facts,
    props.commit,
    props.onValidityChange
  );
  return (
    <HeldBack.Provider value={ctx.hold}>
      <Header
        {...panelTitle(props.data, words, props.document.definition.triggers)}
        onClose={props.onClose}
      />
      <EditPanelBody {...props} ctx={ctx} />
    </HeldBack.Provider>
  );
};

const EditPanelBody = ({
  data,
  document,
  editContext,
  commit,
  onClose,
  onTriggerAdded,
  ctx,
}: FlowPanelProps & { ctx: EditorContext }) => {
  const phone = usePhoneLayout();
  const words = useFlowWords();
  const { reshape } = ctx;
  switch (data.kind) {
    case "start": {
      return (
        <>
          <Section title="Automation">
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
                aria-label="Automatic Runs"
                checked={document.definition.enabled}
                onCheckedChange={(checked) =>
                  commit((doc) => setField(doc, ["enabled"], checked))
                }
              />
            </div>
          </Section>
          <Section>
            <TriggerEditor
              ctx={ctx}
              triggerId={data.trigger?.id}
              onAdd={(id, source) => {
                const added = reshape((doc) =>
                  sequenceDocument(doc, ["triggers"], (children) => [
                    ...children,
                    source,
                  ])
                );
                if (added) {
                  onTriggerAdded(id);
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
            {!document.definition.conditions && editContext.entityId && (
              <Button
                variant="outline"
                onClick={() => reshape((doc) => addOnlyIf(doc, editContext))}
              >
                Add an Only if
              </Button>
            )}
          </Section>
          <Section>
            {/* What no form covers, such as the starting variables, edits here. */}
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
          </Section>
          <Section>
            <Button
              variant="destructive"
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
            <div className="flex flex-wrap gap-2">
              <StepMoves document={document} path={path} reshape={reshape} />
              <Button
                variant="destructive"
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
            <SourceEditor
              document={document}
              path={path}
              commit={commit}
              label="Edit as JSON"
            />
          </Section>
        </>
      );
    }
    case "check": {
      const { step, path } = data;
      const remove = (
        <Button
          variant="destructive"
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
            </Section>
            <Section>
              <div className="flex flex-wrap gap-2">
                {step.else ? (
                  <Button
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
              <Section key={branch.id} title={title}>
                <Condition
                  ctx={ctx}
                  value={branch.conditions}
                  path={conditionPath}
                  reached
                />
                {step.branches.length > 1 && (
                  <div className="flex flex-wrap gap-2">
                    {/* The first choice that matches runs, so order matters. */}
                    <Button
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
            <div className="flex flex-wrap gap-2">
              <Button
                variant="outline"
                onClick={() =>
                  reshape((doc) => addSide(doc, path, "branch", editContext))
                }
              >
                Add choice
              </Button>
              {step.default ? (
                <Button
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
