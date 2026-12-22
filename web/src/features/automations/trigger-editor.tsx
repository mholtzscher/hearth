import { useId, useState } from "react";

import { jsonSourceAt } from "../../api/automation-json";
import type { AutomationTrigger } from "../../api/types";
import { Button } from "../../components/button";
import { useHouseholdTime } from "../household/household-settings";
import type { Context } from "./condition-editor";
import { documentValue } from "./document";
import type { FlowWords } from "./flow/flow-summaries";
import { Pick, hint } from "./reading-fields";
import { newSequenceDraft } from "./sequence-draft";
import { SequenceEditor } from "./sequence-editor";
import { AdvancedFields } from "./trigger-advanced";
import { DeviceFields } from "./trigger-device-fields";
import {
  openTrigger,
  prepareTrigger,
  requiresReplacement,
} from "./trigger-draft";
import type { Candidate, TriggerDraft } from "./trigger-draft";
import { Schedule } from "./trigger-schedule";

const fields = "grid min-w-0 grid-cols-1 gap-3";
const kinds = [
  { value: "", label: "Choose…", disabled: true },
  { value: "cron", label: "Schedule" },
  { value: "observation", label: "Device reading" },
  { value: "entity_event", label: "Device event" },
  { value: "sequence", label: "Sequence" },
];

type Guided = Exclude<TriggerDraft, { kind: "advanced" }>;

export interface NewTriggerDraft {
  value?: Guided;
  change: (next: Guided) => void;
}

const blank = (kind: string): Guided => {
  switch (kind) {
    case "cron": {
      return { kind, repeat: "daily", days: [], time: "" };
    }
    case "entity_event":
    case "observation": {
      return { kind };
    }
    default: {
      return newSequenceDraft();
    }
  }
};

const sentence = (words: FlowWords, trigger: AutomationTrigger) => {
  const { subject, detail } = words.triggerCard(trigger);
  if (trigger.kind === "sequence" && trigger.stages.length > 1) {
    return `When ${subject}: ${detail}.`;
  }
  return `When ${subject}${detail ? ` ${detail}` : ""}.`;
};

const Preview = ({
  candidate,
  words,
}: {
  candidate: Candidate;
  words: FlowWords;
}) => (
  <p className="text-label border-t pt-3 wrap-anywhere" aria-live="polite">
    {candidate.ok ? sentence(words, candidate.trigger) : candidate.message}
  </p>
);

export interface TriggerContext extends Context {
  apply: (...args: Parameters<Context["apply"]>) => boolean;
}

interface EditorProps {
  ctx: TriggerContext;
  newTrigger?: NewTriggerDraft;
  words: FlowWords;
  triggerId: string | undefined;
  onAdd: (id: string, source: string) => boolean;
  onCancel: () => void;
  onRemove: (index: number) => void;
}

const GuidedFields = ({
  words,
  value,
  onChange,
}: {
  words: FlowWords;
  value: Guided;
  onChange: (next: Guided) => void;
}) => {
  if (value.kind === "sequence") {
    return (
      <SequenceEditor facts={words.facts} value={value} onChange={onChange} />
    );
  }
  if (value.kind === "cron") {
    return <Schedule value={value} onChange={onChange} />;
  }
  return (
    <DeviceFields
      facts={words.facts}
      value={value}
      onChange={(next) => {
        if (next.kind !== "stage") {
          onChange(next);
        }
      }}
    />
  );
};

const NewTrigger = ({
  ctx,
  words,
  onCancel,
  onAdd,
  newTrigger,
}: EditorProps) => {
  const [local, setLocal] = useState<Guided>();
  const { value: draft, change: setDraft } = newTrigger ?? {
    value: local,
    change: setLocal,
  };
  const household = useHouseholdTime();
  const zoneReady =
    draft?.kind !== "cron" ||
    (household.status === "ready" && Boolean(household.zone));
  const candidate = prepareTrigger(draft, words.facts, ctx.document);
  const add = () => {
    if (!zoneReady) {
      return;
    }
    const ready = prepareTrigger(draft, words.facts, ctx.document);
    if (ready.ok) {
      onAdd(ready.trigger.id, ready.source);
    }
  };
  return (
    <section className={fields}>
      <Pick
        label="Trigger type"
        options={kinds}
        value={draft?.kind ?? ""}
        change={(kind) => setDraft(blank(kind))}
      />
      {draft && (
        <>
          <GuidedFields
            key={draft.kind}
            words={words}
            value={draft}
            onChange={setDraft}
          />
          <Preview candidate={candidate} words={words} />
          <div className="flex flex-wrap gap-2">
            <Button
              variant="outline"
              size="touch"
              disabled={!candidate.ok || !zoneReady}
              onClick={add}
            >
              Add Trigger
            </Button>
            <Button variant="ghost" size="touch" onClick={onCancel}>
              Cancel
            </Button>
          </div>
        </>
      )}
    </section>
  );
};

type DeviceTrigger = Exclude<AutomationTrigger, { kind: "cron" }>;

const Advanced = ({
  trigger,
  source,
  words,
  change,
}: {
  trigger: DeviceTrigger;
  source: string;
  words: FlowWords;
  change: (next: TriggerDraft, error?: string) => void;
}) => {
  if (trigger.kind === "sequence") {
    return (
      <>
        <p className={hint}>
          Edit this sequence in Settings or choose a replacement.
        </p>
        <code className="text-label wrap-anywhere">{source}</code>
        <Button
          variant="outline"
          size="touch"
          onClick={() => change(newSequenceDraft())}
        >
          Choose a replacement
        </Button>
      </>
    );
  }
  const entity = words.facts.entities.find(
    (item) => item.id === trigger.entity_id
  );
  const selection = {
    deviceId: entity?.device_id,
    entityId: trigger.entity_id,
  };
  const replace = () => {
    if (trigger.kind === "entity_event") {
      change({
        ...selection,
        kind: trigger.kind,
        eventName: trigger.event_name,
      });
    } else {
      change({ ...selection, kind: trigger.kind });
    }
  };
  return (
    <>
      <h3 className="text-label font-semibold">Advanced</h3>
      <p className={hint}>{entity?.name ?? trigger.entity_id}</p>
      {trigger.kind === "entity_event" && (
        <p className="text-label wrap-anywhere">
          Saved event: <code>{trigger.event_name}</code>
        </p>
      )}
      <Button variant="outline" size="touch" onClick={replace}>
        Choose a replacement
      </Button>
      {!entity && <code className="text-label wrap-anywhere">{source}</code>}
      {trigger.kind !== "entity_event" && (
        <AdvancedFields
          source={source}
          trigger={trigger}
          entity={entity}
          onChange={(next, error) =>
            change({ kind: "advanced", source: next }, error)
          }
        />
      )}
    </>
  );
};

const lostStageComparison = (before: TriggerDraft, after: TriggerDraft) => {
  if (before.kind !== "sequence" || after.kind !== "sequence") {
    return false;
  }
  return after.stages.some((stage) => {
    const prior = before.stages.find((item) => item.key === stage.key);
    return (
      prior?.originalSource &&
      prior.entityId !== stage.entityId &&
      (prior.test !== stage.test ||
        prior.additionalTests.length > stage.additionalTests.length)
    );
  });
};

interface Session {
  lostComparison?: boolean;
  source: string;
  draft: TriggerDraft;
  error?: string;
  pending?: boolean;
}

type ExistingProps = EditorProps & {
  trigger: AutomationTrigger;
  index: number;
};

const changesField = (before: TriggerDraft, after: TriggerDraft) => {
  if (before.kind === "sequence" && after.kind === "sequence") {
    return after.stages.some((stage) => {
      const original = before.stages.find(
        (item) => item.originalSource === stage.originalSource
      );
      return (
        original &&
        (original.entityId !== stage.entityId ||
          original.test.pointer !== stage.test.pointer)
      );
    });
  }
  return (
    "test" in before &&
    "test" in after &&
    before.test?.pointer !== undefined &&
    before.test.pointer !== after.test?.pointer
  );
};

const useTriggerSession = ({ ctx, words, trigger, index }: ExistingProps) => {
  const path = ["triggers", index];
  const key = JSON.stringify(path);
  const source = documentValue(ctx.document, path);
  const original = openTrigger(trigger, source, words.facts);
  const editorId = useId();
  if (original.kind === "sequence") {
    // Reopening unchanged JSON must not remount focused fields. Draft keys
    // travel with their stages from the first edit onward.
    for (const [i, stage] of original.stages.entries()) {
      stage.key = `${editorId}-saved-${i}`;
    }
  }
  const [session, setSession] = useState<Session>();
  const [revision, setRevision] = useState(0);
  if (session && session.source !== source) {
    setSession(undefined);
    setRevision(revision + 1);
  }
  const draft = session?.draft ?? original;
  const candidate: Candidate = session?.error
    ? { ok: false, field: "comparison", message: session.error }
    : prepareTrigger(draft, words.facts, ctx.document, trigger.id);

  const needsConfirmation = (next: TriggerDraft) =>
    requiresReplacement(original, next, words.facts) ||
    changesField(original, next);
  const replacing =
    session?.pending &&
    (candidate.ok || session.lostComparison || needsConfirmation(draft));
  const reset = () => {
    ctx.setInvalid(key, null);
    setSession(undefined);
    setRevision(revision + 1);
  };
  const apply = (next: TriggerDraft, raw: string, confirmed = false) => {
    ctx.setInvalid(key, null);
    if (raw !== source && !ctx.apply(path, raw)) {
      ctx.setInvalid(key, "");
      setSession({ source, draft: next, pending: true });
      return;
    }
    if (confirmed) {
      reset();
    } else if (next.kind === "sequence") {
      const stages = next.stages.map((stage, i) => ({
        ...stage,
        originalSource: jsonSourceAt(raw, ["stages", i]),
      }));
      setSession({ source: raw, draft: { ...next, stages } });
    } else {
      setSession({ source: raw, draft: next });
    }
  };
  const change = (next: TriggerDraft, error?: string) => {
    // Opening the exact editor is a mode change, not a rewrite of numeric days.
    if (
      trigger.kind === "cron" &&
      next.kind === "cron" &&
      next.repeat === "advanced" &&
      draft.kind === "cron" &&
      draft.repeat !== "advanced" &&
      !session?.pending
    ) {
      setSession({
        source,
        draft: { ...next, expression: trigger.expression },
      });
      return;
    }
    const ready = prepareTrigger(next, words.facts, ctx.document, trigger.id);
    const lostComparison =
      session?.lostComparison || lostStageComparison(draft, next);
    if (!error && ready.ok && !lostComparison && !needsConfirmation(next)) {
      apply(next, ready.source);
      return;
    }
    ctx.setInvalid(key, "");
    setSession({ source, draft: next, pending: true, error, lostComparison });
  };
  const replace = () => {
    const ready = prepareTrigger(draft, words.facts, ctx.document, trigger.id);
    if (!session?.error && ready.ok) {
      apply(draft, ready.source, true);
    }
  };

  return {
    revision,
    draft,
    source,
    candidate,
    replacing,
    reset,
    change,
    replace,
    pending: session?.pending,
    advanced: () => setSession({ source, draft: { kind: "advanced", source } }),
  };
};

const ExistingTrigger = (props: ExistingProps) => {
  const { words, trigger, index, onRemove } = props;
  const {
    revision,
    draft,
    source,
    candidate,
    replacing,
    reset,
    change,
    replace,
    pending,
    advanced,
  } = useTriggerSession(props);
  return (
    <section className={fields}>
      <div key={revision} className={fields}>
        {draft.kind !== "advanced" && (
          <GuidedFields words={words} value={draft} onChange={change} />
        )}
        {draft.kind === "advanced" && trigger.kind !== "cron" && (
          <Advanced
            key={source}
            trigger={trigger}
            source={source}
            words={words}
            change={change}
          />
        )}
      </div>
      {replacing && (
        <div className="text-label grid min-w-0 gap-1">
          <strong>Original</strong>
          <p className="wrap-anywhere">{sentence(words, trigger)}</p>
          <code className="wrap-anywhere whitespace-pre-wrap">
            {trigger.kind === "cron" ? trigger.expression : source}
          </code>
          <strong>Proposed</strong>
        </div>
      )}
      <Preview candidate={candidate} words={words} />
      {pending ? (
        <>
          {candidate.ok && draft.kind === "advanced" && (
            <code className="text-label wrap-anywhere whitespace-pre-wrap">
              {candidate.source}
            </code>
          )}
          <div className="flex flex-wrap gap-2">
            {replacing && (
              <Button
                variant="outline"
                size="touch"
                disabled={!candidate.ok}
                onClick={replace}
              >
                Replace
              </Button>
            )}
            <Button variant="ghost" size="touch" onClick={reset}>
              {replacing ? "Cancel" : "Reset"}
            </Button>
          </div>
        </>
      ) : (
        <>
          {draft.kind !== "advanced" && trigger.kind === "observation" && (
            <Button variant="outline" size="touch" onClick={advanced}>
              Advanced
            </Button>
          )}
          <Button variant="ghost" size="touch" onClick={() => onRemove(index)}>
            Remove Trigger
          </Button>
        </>
      )}
    </section>
  );
};

export const TriggerEditor = (props: EditorProps) => {
  if (props.triggerId === undefined) {
    return <NewTrigger {...props} />;
  }
  const { triggers } = props.ctx.document.definition;
  const index = triggers.findIndex((item) => item.id === props.triggerId);
  const trigger = triggers[index];
  return trigger ? (
    <ExistingTrigger
      {...props}
      key={trigger.id}
      trigger={trigger}
      index={index}
    />
  ) : null;
};
