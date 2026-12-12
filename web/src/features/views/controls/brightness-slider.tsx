import type { ReactNode } from "react";

import { LevelSlider } from "../../../components/level-slider";
import type { FieldEntity } from "../bindings/entity";
import { useControl } from "../data/provider";
import { useRefusal } from "./command-motion";
import { ControlStatus } from "./control-status";

export const BrightnessSlider = ({
  entity,
  label,
  feedback,
}: {
  entity: FieldEntity;
  label: string;
  feedback?: ReactNode;
}) => {
  const [state, request] = useControl({
    entityId: entity.id,
    operation: "set",
  });
  const working = state.phase === "pending" || state.phase === "confirming";
  const refusal = useRefusal(state);
  const observed =
    typeof entity.state?.value === "number" ? entity.state.value : undefined;
  // Only the power switch turns the light off. Preserve an observed 0% for
  // the readout even though the slider thumb stops at 1%.
  const target =
    working && typeof state.requested === "number" ? state.requested : observed;

  return (
    <div data-slot="brightness-control" className="mt-3">
      <div className="text-muted-foreground text-label mb-2">Brightness</div>
      <LevelSlider
        label={label}
        className={refusal}
        min={1}
        value={target}
        disabled={!entity.enabled}
        busy={working}
        onCommit={(value) => {
          if (value !== target) {
            request(value);
          }
        }}
      />
      {feedback ?? (
        <ControlStatus
          entityId={entity.id}
          pending={(requested) =>
            `Setting brightness to ${String(requested)} %…`
          }
        />
      )}
    </div>
  );
};
