import type { Entity } from "../../api/types.ts";
import { Button } from "../../components/button.tsx";
import { Card } from "../../components/card.tsx";
import { ErrorBox } from "../../components/error-box.tsx";
import { Input } from "../../components/input.tsx";
import { Label } from "../../components/label.tsx";
import { RawJson } from "../../components/raw-json.tsx";
import { StatusChip } from "../../components/status-chip.tsx";
import { Textarea } from "../../components/textarea.tsx";
import {
  defaultOperation,
  exampleParams,
  presetsFor,
} from "./command-presets.ts";
import { useEntityCommand } from "./use-entity-command.ts";

/** True when the Entity type declares at least one command operation.
    Read-only types such as color mode and sensors carry empty operations. */
const hasOperations = (support?: Record<string, unknown>): boolean => {
  const operations = support?.operations as Record<string, unknown> | undefined;
  return !!operations && Object.keys(operations).length > 0;
};

const ReadOnlyPanel = ({
  eventNames,
  type,
}: {
  eventNames: string[];
  type: string;
}) => {
  if (eventNames.length === 0) {
    return (
      <Card size="compact">
        <span className="text-label font-medium">Read-only entity</span>
        <p className="text-muted-foreground text-label mt-1.5">
          {`This ${type} entity declares no command operations.`}
        </p>
      </Card>
    );
  }
  return (
    <Card size="compact">
      <span className="text-label font-medium">Event source</span>
      <p className="text-muted-foreground text-label mt-1.5">
        {`This ${type} entity sources Entity Events and declares no command operations. Supported event names:`}
      </p>
      <ul className="mt-1.5 flex flex-wrap gap-1.5">
        {eventNames.map((name, index) => (
          <li
            key={`${index}-${name}`}
            className="text-label rounded-md border px-1.5 py-0.5 font-mono"
          >
            {name}
          </li>
        ))}
      </ul>
    </Card>
  );
};

const CommandPanel = ({
  entityId,
  data,
  eventNames,
}: {
  entityId: string;
  data: Entity;
  eventNames: string[];
}) => {
  const { type, support } = data;
  // A refresh can change support without resetting this Entity's draft.
  const {
    operation,
    paramsText,
    paramsError,
    sending,
    result,
    sendError,
    setOperationDraft,
    setParamsDraft,
    sendCommand,
  } = useEntityCommand(entityId, data);
  if (!hasOperations(support)) {
    return <ReadOnlyPanel eventNames={eventNames} type={type} />;
  }
  const presets = presetsFor(type, support);
  return (
    <Card size="compact">
      <div className="flex items-center justify-between gap-2">
        <span className="text-label font-medium">Send command</span>
        <span className="text-muted-foreground text-label font-mono">
          POST /v1/entities/{"{id}"}/commands
        </span>
      </div>
      <div className="mt-3 flex flex-col gap-3">
        {presets.length > 0 && (
          <div className="flex flex-wrap gap-1.5">
            {presets.map((preset) => (
              <Button
                key={preset.label}
                size="default"
                variant="outline"
                onClick={() => {
                  setParamsDraft(preset.params);
                }}
              >
                {preset.label}
              </Button>
            ))}
          </div>
        )}
        <div className="grid gap-3 sm:grid-cols-[10rem_1fr]">
          <div className="grid content-start gap-1.5">
            <Label htmlFor="cmd-operation">operation</Label>
            <Input
              id="cmd-operation"
              className="text-label font-mono"
              value={operation}
              onChange={(event) => {
                setOperationDraft(event.target.value);
              }}
            />
          </div>
          <div className="grid gap-1.5">
            <Label htmlFor="cmd-params">parameters (JSON)</Label>
            <Textarea
              id="cmd-params"
              className="text-label font-mono"
              value={paramsText}
              rows={2}
              aria-invalid={!!paramsError}
              onChange={(event) => {
                setParamsDraft(event.target.value);
              }}
            />
            <p
              className={`text-label ${paramsError ? "text-destructive" : "text-muted-foreground"}`}
            >
              {paramsError ??
                `e.g. ${exampleParams(type, support)}${type ? ` for ${type} ${defaultOperation(type)}` : ""}`}
            </p>
          </div>
        </div>
        <div>
          <Button
            size="default"
            disabled={sending}
            onClick={() => {
              void sendCommand();
            }}
          >
            {sending ? "Sending…" : "Send command"}
          </Button>
        </div>
        {sendError && <ErrorBox error={sendError} />}
        {result && (
          <div>
            <div className="flex items-center gap-2">
              <StatusChip status={result.status} />
              {result.status === "satisfied" ? (
                <span className="text-muted-foreground text-label font-mono">
                  obs={result.observation_id} value=
                  {JSON.stringify(result.value)}
                </span>
              ) : (
                <span className="text-muted-foreground text-label">
                  dispatched — accepted with no observation; the effect was not
                  verified.
                </span>
              )}
            </div>
            <RawJson value={result} title="Command result JSON" />
          </div>
        )}
      </div>
    </Card>
  );
};

export default CommandPanel;
