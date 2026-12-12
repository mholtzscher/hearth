import { useQueryClient } from "@tanstack/react-query";
import { useEffect, useRef, useState } from "react";

import { ApiError, apiFetch, useBaseUrlVersion } from "../../api/client.ts";
import { resultBody } from "../../api/commands.ts";
import { entityDetailOptions } from "../../api/device-queries.ts";
import { refreshAfterEdit } from "../../api/query-client.ts";
import type { CommandResult, Entity } from "../../api/types.ts";
import { defaultOperation, exampleParams } from "./command-presets.ts";

export const useEntityCommand = (entityId: string, data: Entity) => {
  const client = useQueryClient();
  const version = useBaseUrlVersion();
  const [operationDraft, setOperationDraft] = useState<string | null>(null);
  const [paramsDraft, setParamsDraft] = useState<string | null>(null);
  const [paramsError, setParamsError] = useState<string | null>(null);
  const [sending, setSending] = useState(false);
  const [result, setResult] = useState<CommandResult | null>(null);
  const [sendError, setSendError] = useState<Error | null>(null);
  const mountedRef = useRef(true);
  useEffect(() => {
    mountedRef.current = true;
    return () => {
      mountedRef.current = false;
    };
  }, []);
  const operation = operationDraft ?? defaultOperation(data.type);
  const paramsText = paramsDraft ?? exampleParams(data.type, data.support);

  const sendCommand = async () => {
    setParamsError(null);
    setSendError(null);
    setResult(null);
    let params: unknown;
    try {
      params = paramsText.trim() ? JSON.parse(paramsText) : {};
    } catch {
      setParamsError("Parameters must be valid JSON.");
      return;
    }
    setSending(true);
    try {
      const body = await apiFetch(`/v1/entities/${entityId}/commands`, {
        method: "POST",
        body: JSON.stringify({ operation, parameters: params }),
      });
      const outcome = resultBody.parse(body);
      void refreshAfterEdit(
        client,
        entityDetailOptions(version, entityId).queryKey
      );
      void refreshAfterEdit(client, [
        "core",
        version,
        "entities",
        "commands",
        entityId,
      ]);
      if (mountedRef.current) {
        setResult(outcome);
      }
    } catch (error) {
      if (mountedRef.current) {
        setSendError(
          error instanceof ApiError && error.status !== 504
            ? error
            : new Error(
                "Hearth could not confirm the Command outcome. Use Refresh history to check before sending another Command."
              )
        );
      }
    }
    if (mountedRef.current) {
      setSending(false);
    }
  };

  return {
    operation,
    paramsText,
    paramsError,
    sending,
    result,
    sendError,
    setOperationDraft,
    setParamsDraft,
    sendCommand,
  };
};
