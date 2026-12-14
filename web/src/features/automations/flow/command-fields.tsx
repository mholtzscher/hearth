import Ajv2020 from "ajv/dist/2020";
import { useState } from "react";

import type { JsonPath } from "../../../api/automation-json";
import type { AutomationCommandStep, Entity } from "../../../api/types";
import { Button } from "../../../components/button";
import { SegmentedControl } from "../../../components/segmented-control";
import { entityLabelText } from "../automation-read";
import { documentValue } from "../document";
import type { AutomationDocument } from "../document";
import { getOperationParametersSchema } from "../operation-parameters";
import {
  canonicalNumber,
  displayNumber,
  readingsFor,
  supportedNames,
} from "../reading-values";
import { replaceAt, setField } from "./flow-edits";
import { commandable, operationsOf } from "./flow-facts";
import {
  Disclosure,
  Field,
  LazyInput,
  StepSelect,
  useHeldBack,
} from "./flow-fields";
import { useFlowWords } from "./flow-parts";
import type { Commit } from "./use-flow-history";

const schemas = new Ajv2020({ strict: false });

const thermostatIssue = (
  entity: Entity,
  operation: string,
  parameters: Record<string, unknown>
) => {
  const { state } = entity.support;
  const value = (key: string) =>
    state && typeof state === "object"
      ? (state as Record<string, unknown>)[key]
      : undefined;
  const supported = (kind: "temperature" | "humidity", target: unknown) => {
    const min = value(`${kind}_minimum`);
    const max = value(`${kind}_maximum`);
    return (
      typeof target === "number" &&
      (typeof min !== "number" || target >= min) &&
      (typeof max !== "number" || target <= max)
    );
  };
  switch (operation) {
    case "set_range": {
      const { low, high } = parameters;
      if (!supported("temperature", low) || !supported("temperature", high)) {
        return "Both targets must be within the thermostat’s temperature range.";
      }
      return Number(low) > Number(high)
        ? "Heating must not be higher than cooling."
        : undefined;
    }
    case "set_target": {
      return supported("temperature", parameters.temperature)
        ? undefined
        : "Enter a temperature within the thermostat’s range.";
    }
    case "set_humidity": {
      return supported("humidity", parameters.humidity)
        ? undefined
        : "Enter a humidity within the thermostat’s range.";
    }
    case "set_mode":
    case "set_fan_mode": {
      const field = operation === "set_mode" ? "mode" : "fan_mode";
      const modes = value(`${field}s`);
      return Array.isArray(modes) && !modes.includes(parameters[field])
        ? "Choose a mode this thermostat supports."
        : undefined;
    }
    default: {
      break;
    }
  }
};

const parameterIssue = (
  entity: Entity,
  operation: string,
  parameters: Record<string, unknown>
) => {
  const schema = getOperationParametersSchema(entity.type, operation);
  if (schema) {
    const validate = schemas.compile(schema);
    if (!validate(parameters)) {
      const error = validate.errors?.[0];
      const field =
        error?.instancePath.slice(1).replaceAll("_", " ") || "Parameters";
      return `${field} ${error?.message ?? "are incompatible with this operation"}.`;
    }
  }
  if (entity.type === "hearth.enumsetting/v1" && operation === "set") {
    const choices = supportedNames(entity, "/state/choices");
    if (
      typeof parameters.value !== "string" ||
      !choices.includes(parameters.value)
    ) {
      return choices.length
        ? `Choose a supported value: ${choices.join(", ")}.`
        : "This device has no supported choices.";
    }
  }
  return entity.type === "hearth.thermostat/v1"
    ? thermostatIssue(entity, operation, parameters)
    : undefined;
};

interface Target {
  entityId: string;
  operation: string;
}
const setTarget = (doc: AutomationDocument, path: JsonPath, target: Target) =>
  setField(
    setField(doc, [...path, "entity_id"], target.entityId),
    [...path, "operation"],
    target.operation
  );
export const CommandFields = ({
  step,
  document,
  path,
  commit,
}: {
  step: AutomationCommandStep;
  document: AutomationDocument;
  path: JsonPath;
  commit: Commit;
}) => {
  const { facts } = useFlowWords();
  const [pending, setPending] = useState<Target>();
  const held = useHeldBack();
  const { entityId, operation: operationName } = pending ?? {
    entityId: step.entity_id,
    operation: step.operation,
  };
  const entity = facts.entities.find((item) => item.id === entityId);
  const operations = operationsOf(entity?.support);
  const { parameters } = step;
  const parameterPath = [...path, "parameters"];
  const reset = () => {
    held.hold(false);
    setPending(undefined);
  };
  const retarget = (target: Target) => {
    const next = facts.entities.find((item) => item.id === target.entityId);
    if (
      target.entityId === step.entity_id &&
      target.operation === step.operation
    ) {
      reset();
      return true;
    }
    if (
      next &&
      parameters &&
      parameterIssue(next, target.operation, parameters)
    ) {
      setPending(target);
      held.hold(true);
      return false;
    }
    const accepted = commit((doc) => setTarget(doc, path, target));
    if (accepted) {
      reset();
    }
    return accepted;
  };
  const applyParameters = (key: string | undefined, raw: string) => {
    const accepted = commit((doc) => {
      const updated = replaceAt(
        doc,
        key === undefined ? parameterPath : [...parameterPath, key],
        raw
      );
      if (entity) {
        const candidate = JSON.parse(
          documentValue(updated, parameterPath)
        ) as Record<string, unknown>;
        const issue = parameterIssue(entity, operationName, candidate);
        if (issue) {
          throw new Error(issue);
        }
      }
      return pending ? setTarget(updated, path, pending) : updated;
    });
    if (accepted && pending) {
      reset();
    }
    return accepted;
  };
  const change = (key: string, value: unknown) =>
    applyParameters(key, JSON.stringify(value));
  const chooseOperation = (operation: string) =>
    retarget({ entityId, operation });
  const singleOperation =
    operations.length === 1 && operations.includes(operationName);
  const operation = operations.length ? (
    <StepSelect
      label="Operation"
      value={operationName}
      options={operations.map((value) => ({
        value,
        label: value.replaceAll("_", " "),
      }))}
      onChange={(value) => chooseOperation(value)}
    />
  ) : (
    <Field label="Operation">
      <LazyInput
        value={operationName}
        onCommit={(value) => chooseOperation(value)}
      />
    </Field>
  );
  const parametersField = parameters && (
    <Field label="Parameters">
      <LazyInput
        className="font-mono"
        value={documentValue(document, parameterPath)}
        onCommit={(value) => applyParameters(undefined, value)}
      />
    </Field>
  );
  const advanced = (
    <Disclosure label="Advanced">
      {singleOperation && operation}
      {parametersField}
    </Disclosure>
  );
  const specific = () => {
    if (!entity || !parameters || !operations.includes(operationName)) {
      return null;
    }
    const percent = (key: string, label: string) => {
      const current = parameters[key];
      if (
        typeof current !== "number" ||
        !Number.isInteger(current) ||
        current < 0 ||
        current > 100
      ) {
        return null;
      }
      return (
        <Field label={label}>
          <LazyInput
            type="number"
            min={0}
            max={100}
            value={documentValue(document, [...parameterPath, key])}
            onCommit={(value) => applyParameters(key, value)}
          />
        </Field>
      );
    };
    const targetField = (key: string, pointer: string, label: string) => {
      const reading = readingsFor(entity).find((item) => item.path === pointer);
      if (!reading?.quantity || typeof parameters[key] !== "number") {
        return null;
      }
      const fieldPath = [...parameterPath, key];
      const { quantity } = reading;
      return (
        <Field label={`${label} (${quantity.label})`}>
          <LazyInput
            inputMode="decimal"
            value={displayNumber(documentValue(document, fieldPath), quantity)}
            onCommit={(value) => {
              const raw = canonicalNumber(value, reading);
              if (raw === undefined) {
                return commit(() => {
                  throw new Error("Enter a target this device can represent.");
                });
              }
              return applyParameters(key, raw);
            }}
          />
        </Field>
      );
    };
    switch (`${entity.type} ${operationName}`) {
      case "hearth.thermostat/v1 set_target": {
        return targetField("temperature", "/target_temperature", "Target");
      }
      case "hearth.thermostat/v1 set_range": {
        return (
          <div className="grid grid-cols-2 gap-3">
            {targetField("low", "/target_temperature_low", "Heating")}
            {targetField("high", "/target_temperature_high", "Cooling")}
          </div>
        );
      }
      case "hearth.power/v1 set":
      case "hearth.mediaplayer/v1 set_muted": {
        const power = entity.type === "hearth.power/v1";
        const key = power ? "value" : "muted";
        const label = power ? "Turn" : "Mute";
        if (typeof parameters[key] !== "boolean") {
          return null;
        }
        return (
          <div className="grid gap-1.5">
            <span className="text-label font-medium">{label}</span>
            <SegmentedControl
              size="touch"
              label={label}
              value={String(parameters[key])}
              options={[
                { label: "On", value: "true" },
                { label: "Off", value: "false" },
              ]}
              onValueChange={(value) => change(key, value === "true")}
            />
          </div>
        );
      }
      case "hearth.lock/v1 set": {
        return typeof parameters.value === "string" ? (
          <StepSelect
            label="Action"
            value={parameters.value}
            options={[
              { label: "Lock", value: "locked" },
              { label: "Unlock", value: "unlocked" },
            ]}
            onChange={(value) => change("value", value)}
          />
        ) : null;
      }
      case "hearth.brightness/v1 set": {
        return percent("value", "Brightness (%)");
      }
      case "hearth.cover/v1 set": {
        return percent("position", "Position (%)");
      }
      case "hearth.mediaplayer/v1 set_volume": {
        return percent("percent", "Volume (%)");
      }
      case "hearth.thermostat/v1 set_humidity": {
        return targetField("humidity", "/target_humidity", "Humidity");
      }
      default: {
        return null;
      }
    }
  };
  return (
    <>
      <StepSelect
        label="Device"
        value={entityId}
        fallback={entity?.name ?? entityId}
        options={facts.entities.filter(commandable).map((candidate) => ({
          value: candidate.id,
          label: entityLabelText(
            candidate.name,
            facts.devices.find((device) => device.id === candidate.device_id)
              ?.name
          ),
        }))}
        onChange={(value) => {
          const target = facts.entities.find((item) => item.id === value);
          const allowed = operationsOf(target?.support);
          const next = allowed.includes(operationName)
            ? operationName
            : allowed[0];
          if (next) {
            retarget({ entityId: value, operation: next });
          }
        }}
      />
      {!singleOperation && operation}
      {pending && parameters ? (
        <>
          <p className="text-label text-destructive" role="alert">
            {entity && parameterIssue(entity, operationName, parameters)} Update
            the parameters or reset the selection before saving.
          </p>
          {parametersField}
          <Button variant="ghost" size="touch" onClick={reset}>
            Reset selection
          </Button>
        </>
      ) : (
        specific()
      )}
      {step.parameters_expr !== undefined && (
        <Field label="Parameters expression">
          <LazyInput
            value={step.parameters_expr}
            onCommit={(value) =>
              commit((doc) =>
                setField(doc, [...path, "parameters_expr"], value)
              )
            }
          />
        </Field>
      )}
      {!pending && (parameters || singleOperation) && advanced}
    </>
  );
};
