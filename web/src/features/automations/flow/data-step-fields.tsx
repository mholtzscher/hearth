import { editJsonSource } from "../../../api/automation-json";
import type { JsonPath } from "../../../api/automation-json";
import type {
  AutomationFunctionStep,
  AutomationReadStateStep,
  AutomationSetVariablesStep,
} from "../../../api/types";
import { Button } from "../../../components/button";
import {
  Dialog,
  DialogContent,
  DialogTitle,
  DialogDescription,
} from "../../../components/dialog";
import { entityLabelText } from "../automation-read";
import type { Context } from "../condition-editor";
import {
  documentValue,
  newDocumentID,
  readAutomationDocument,
} from "../document";
import { hasReadings, readingsFor } from "../reading-values";
import { replaceAt, setField } from "./flow-edits";
import { Field, LazyInput, StepSelect } from "./flow-fields";
import type { InsertPoint } from "./flow-model";
import { useFlowWords } from "./flow-parts";
import type { Commit } from "./use-flow-history";

interface Fields<Step> {
  ctx: Context;
  path: JsonPath;
  step: Step;
}

const ReadDevice = ({
  value,
  onChange,
}: {
  value: string;
  onChange: (id: string) => void;
}) => {
  const { facts } = useFlowWords();
  const devices = new Map(
    facts.devices.map((device) => [device.id, device.name])
  );
  const options = facts.entities.filter(hasReadings).map((entity) => ({
    value: entity.id,
    label: entityLabelText(entity.name, devices.get(entity.device_id)),
  }));
  const counts = new Map<string, number>();
  for (const option of options) {
    counts.set(option.label, (counts.get(option.label) ?? 0) + 1);
  }
  return (
    <StepSelect
      label="Device"
      value={value}
      fallback={value || "Choose a device"}
      options={options.map((option) =>
        (counts.get(option.label) ?? 0) > 1
          ? { ...option, label: `${option.label} · ${option.value}` }
          : option
      )}
      onChange={onChange}
    />
  );
};

export const ReadDeviceDialog = ({
  at,
  close,
  choose,
}: {
  close: () => void;
  at?: InsertPoint;
  choose: (at: InsertPoint, id: string) => void;
}) =>
  at && (
    <Dialog
      open
      onOpenChange={(open) => {
        if (!open) {
          close();
        }
      }}
    >
      <DialogContent>
        <DialogTitle>Read state</DialogTitle>
        <DialogDescription>Choose a device to add this step.</DialogDescription>
        <ReadDevice
          value=""
          onChange={(id) => {
            if (id) {
              choose(at, id);
            }
          }}
        />
        <Button variant="ghost" onClick={close}>
          Cancel
        </Button>
      </DialogContent>
    </Dialog>
  );

export const ReadStateFields = ({
  ctx,
  path,
  step,
}: Fields<AutomationReadStateStep>) => {
  const { entities } = ctx.resources;
  const readings = readingsFor(
    entities.find((entity) => entity.id === step.entity_id)
  );
  const set = (key: string, value: unknown) =>
    ctx.commit((doc) => setField(doc, [...path, key], value));
  const pointer = (value: string) =>
    ctx.commit((doc) => {
      if (value && (!value.startsWith("/") || /~(?![01])/u.test(value))) {
        throw new Error(
          "Use a JSON Pointer starting with /, or leave it blank for the whole State."
        );
      }
      return setField(doc, [...path, "value_pointer"], value);
    });
  return (
    <>
      <ReadDevice
        value={step.entity_id}
        onChange={(id) =>
          ctx.commit((doc) =>
            setField(
              setField(doc, [...path, "entity_id"], id),
              [...path, "value_pointer"],
              ""
            )
          )
        }
      />
      {readings.length ? (
        <StepSelect
          label="Reading"
          value={step.value_pointer}
          options={[
            { value: "", label: "Whole State" },
            ...readings
              .filter((reading) => reading.path)
              .map((reading) => ({
                value: reading.path,
                label: reading.label,
              })),
          ]}
          onChange={pointer}
        />
      ) : (
        <Field label="JSON Pointer (blank for whole State)">
          <LazyInput value={step.value_pointer} onCommit={pointer} />
        </Field>
      )}
      <Field label="Maximum age in seconds (optional)">
        <LazyInput
          inputMode="numeric"
          value={String(step.max_age_seconds ?? "")}
          onCommit={(value) =>
            set("max_age_seconds", value.trim() ? Number(value) : undefined)
          }
        />
      </Field>
      <StepSelect
        label="If the reading is unusable"
        value={step.on_unusable ?? "fail"}
        options={[
          { value: "fail", label: "Fail the Run" },
          { value: "null", label: "Use null" },
        ]}
        onChange={(value) => set("on_unusable", value)}
      />
    </>
  );
};

export const FunctionFields = ({
  ctx,
  path,
  step,
}: Fields<AutomationFunctionStep>) => (
  <>
    <p className="text-label m-0 [overflow-wrap:anywhere]">
      Adapter: {step.adapter_id}
      <br />
      Function: {step.function_key}
    </p>
    {step.arguments_expr === undefined ? (
      <Field label="Arguments (JSON object)">
        <LazyInput
          multiline
          value={documentValue(ctx.document, [...path, "arguments"])}
          onCommit={(raw) =>
            ctx.commit((doc) => replaceAt(doc, [...path, "arguments"], raw))
          }
        />
      </Field>
    ) : (
      <Field label="Arguments expression">
        <LazyInput
          multiline
          value={step.arguments_expr}
          onCommit={(value) =>
            ctx.commit((doc) =>
              setField(doc, [...path, "arguments_expr"], value)
            )
          }
        />
      </Field>
    )}
  </>
);

const maps = ["assignments", "assignments_expr"] as const;
type AssignmentMap = (typeof maps)[number];

export const VariableFields = ({
  ctx,
  path,
  step,
  reshape,
}: Fields<AutomationSetVariablesStep> & { reshape: Commit }) => {
  const names = maps.flatMap((key) => Object.keys(step[key] ?? {}));
  const add = (key: AssignmentMap) =>
    reshape((doc) => {
      const name = newDocumentID(doc, "value");
      const value = key === "assignments" ? null : "nil";
      return step[key]
        ? setField(doc, [...path, key, name], value)
        : setField(doc, [...path, key], { [name]: value });
    });
  return (
    <>
      {maps.flatMap((key) =>
        Object.keys(step[key] ?? {}).map((name) => {
          const field = [...path, key, name];
          const literal = key === "assignments";
          return (
            <fieldset
              key={`${key}:${name}`}
              className="m-0 grid min-w-0 gap-2 border-0 p-0"
            >
              <Field label="Variable name">
                <LazyInput
                  value={name}
                  onCommit={(next) =>
                    ctx.commit((doc) => {
                      if (names.includes(next)) {
                        throw new Error(
                          "Use a different name for each variable."
                        );
                      }
                      const raw = documentValue(doc, field);
                      const source = editJsonSource(
                        doc.source,
                        field,
                        undefined
                      );
                      return readAutomationDocument(
                        editJsonSource(source, [...path, key, next], raw)
                      );
                    })
                  }
                />
              </Field>
              <Field label={literal ? "Value (JSON)" : "Expression"}>
                <LazyInput
                  value={
                    literal
                      ? documentValue(ctx.document, field)
                      : (step.assignments_expr?.[name] ?? "")
                  }
                  multiline
                  onCommit={(value) =>
                    ctx.commit((doc) =>
                      replaceAt(
                        doc,
                        field,
                        literal ? value : JSON.stringify(value)
                      )
                    )
                  }
                />
              </Field>
              <Button
                size="touch"
                variant="ghost"
                disabled={names.length === 1}
                aria-label={`Remove variable ${name}`}
                onClick={() =>
                  reshape((doc) => replaceAt(doc, field, undefined))
                }
              >
                Remove variable
              </Button>
            </fieldset>
          );
        })
      )}
      <div className="flex flex-wrap gap-2">
        <Button
          size="touch"
          variant="outline"
          disabled={names.length >= 64}
          onClick={() => add("assignments")}
        >
          Add value
        </Button>
        <Button
          size="touch"
          variant="outline"
          disabled={names.length >= 64}
          onClick={() => add("assignments_expr")}
        >
          Add expression
        </Button>
      </div>
    </>
  );
};
