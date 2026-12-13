import type { FieldEntity } from "../bindings/entity";
import { useControl } from "../data/provider";
import { useRefusal } from "./command-motion";
import type { ControlValue } from "./queue";

export const useColorSetting = <T extends ControlValue>({
  entity,
  read,
  fallback,
}: {
  entity: FieldEntity;
  read: (value: unknown) => T | undefined;
  fallback: T;
}) => {
  const [state, request] = useControl({
    entityId: entity.id,
    operation: "set",
  });
  const pending = state.phase === "pending" || state.phase === "confirming";
  const refusal = useRefusal(state);
  const observed = read(entity.state?.value);
  const target = (pending ? read(state.requested) : undefined) ?? observed;
  return {
    value: target ?? fallback,
    observed,
    pending,
    failed: state.phase === "failed",
    refusal,
    commit: (next: T) => {
      // An explicit same-value set can switch back from another mode's pending Command.
      if (entity.enabled) {
        request(next);
      }
    },
  };
};
