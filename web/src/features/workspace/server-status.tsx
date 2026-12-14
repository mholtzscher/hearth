import { useQuery } from "@tanstack/react-query";
import { useEffect, useState } from "react";

import { useBaseUrlVersion } from "../../api/client";
import { readyOptions } from "../../api/queries";
import { cn } from "../../lib/utils";

export const serverLabels = {
  ready: "Ready",
  "not-ready": "Limited",
  unavailable: "Unavailable",
};

export type ServerState = keyof typeof serverLabels | "checking";

const stateForCheck = (
  status: string | undefined,
  error: Error | null
): ServerState => {
  if (!error && status === "ready") {
    return "ready";
  }
  if (!error && status === "not_ready") {
    return "not-ready";
  }
  return "unavailable";
};

const tone =
  "group-data-[state=ready]/server:text-success group-data-[state=not-ready]/server:text-warning group-data-[state=unavailable]/server:text-destructive";

const ConnectedServerStatus = ({
  version,
  onChange,
  rail,
  className,
}: {
  onChange?: (state: ServerState) => void;
  version: number;
  rail: boolean;
  className?: string;
}) => {
  const { data, error, isPending } = useQuery(readyOptions(version));
  // Retrying a failed first check returns the query to pending without data.
  const [settled, setSettled] = useState<ServerState>("checking");
  const state = isPending ? settled : stateForCheck(data?.status, error);
  if (state !== settled) {
    setSettled(state);
  }
  useEffect(() => onChange?.(state), [onChange, state]);

  const checking = state === "checking";
  return (
    <output
      data-slot="server-status"
      className={cn(
        "group/server border-border text-label text-muted-foreground m-0 flex shrink-0 items-center gap-2 border-t px-3 pt-3 aria-busy:invisible",
        rail && "text-caption mt-auto flex-col gap-1 px-0 text-center",
        className
      )}
      data-state={state}
      aria-busy={checking}
      aria-hidden={checking}
    >
      <span
        className={cn("size-1.5 shrink-0 rounded-full bg-current", tone)}
        aria-hidden="true"
      />
      <span className={rail ? "min-h-[2lh]" : "min-h-[1lh]"}>
        {!checking && (
          <>
            Hearth{" "}
            <strong className={cn("ms-2 font-medium", rail && "ms-0", tone)}>
              {serverLabels[state]}
            </strong>
          </>
        )}
      </span>
    </output>
  );
};

/** onChange lets the phone bar reflect a problem without polling again. */
export const ServerStatus = ({
  onChange,
  rail = false,
  className,
}: {
  onChange?: (state: ServerState) => void;
  rail?: boolean;
  className?: string;
}) => {
  const version = useBaseUrlVersion();
  return (
    <ConnectedServerStatus
      key={version}
      version={version}
      onChange={onChange}
      rail={rail}
      className={className}
    />
  );
};
