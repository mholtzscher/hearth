import { useQueryClient } from "@tanstack/react-query";
import { useEffect, useRef, useState } from "react";

import { ApiError, apiFetch, useBaseUrlVersion } from "../../api/client.ts";
import { reconcileEntity } from "../../api/device-queries.ts";
import type { Entity } from "../../api/types.ts";
import { Card } from "../../components/card.tsx";
import { ErrorBox } from "../../components/error-box.tsx";
import { Facts } from "../../components/facts.tsx";
import { Label } from "../../components/label.tsx";
import { Switch } from "../../components/switch.tsx";
import { formatStateSummary, stateFact } from "./state-summary.ts";

const EntityFactsCard = ({
  data,
  entityId,
}: {
  data: Entity;
  entityId: string;
}) => {
  const client = useQueryClient();
  const version = useBaseUrlVersion();
  const [toggleError, setToggleError] = useState<Error | null>(null);
  const [toggling, setToggling] = useState(false);
  const mountedRef = useRef(true);
  useEffect(() => {
    mountedRef.current = true;
    return () => {
      mountedRef.current = false;
    };
  }, []);

  const setEnabled = async (enabled: boolean) => {
    setToggleError(null);
    setToggling(true);
    try {
      await apiFetch(`/v1/entities/${entityId}`, {
        method: "PATCH",
        headers: { "content-type": "application/merge-patch+json" },
        body: JSON.stringify({ enabled }),
      });
      void reconcileEntity(client, version, entityId, data.device_id, {
        enabled,
      });
    } catch (error) {
      if (mountedRef.current) {
        setToggleError(
          error instanceof ApiError
            ? error
            : new Error(
                "Hearth could not confirm the change. Refresh to check the current status."
              )
        );
      }
    }
    if (mountedRef.current) {
      setToggling(false);
    }
  };

  const stateSummary = formatStateSummary(
    data.type,
    data.state?.value,
    data.quantities
  );
  return (
    <>
      <Card size="compact">
        <Facts
          rows={[
            ["Type", data.type],
            ["Device", data.device_id],
            ["Adapter", data.adapter_id],
            [
              "Availability",
              `${data.availability.source} since ${data.availability.since}${data.availability.reason ? ` (${data.availability.reason.code})` : ""}`,
            ],
            ["State", stateFact(data)],
            ...(stateSummary === null
              ? []
              : ([["State summary", stateSummary]] as [string, string][])),
          ]}
        />
        <div className="mt-3 flex items-center gap-2">
          <Switch
            id="entity-enabled"
            checked={data.enabled}
            disabled={toggling}
            onCheckedChange={(checked) => {
              void setEnabled(checked);
            }}
          />
          <Label htmlFor="entity-enabled" className="text-label">
            Enabled
          </Label>
          <span className="text-muted-foreground text-label font-mono">
            PATCH /v1/entities/{"{id}"}
          </span>
        </div>
      </Card>
      {toggleError && <ErrorBox error={toggleError} />}
    </>
  );
};

export default EntityFactsCard;
