import type { AutomationSequenceStatus } from "../../../api/types";

const localTime = (timestamp: string) => (
  <time dateTime={timestamp}>{new Date(timestamp).toLocaleString()}</time>
);

export const SequenceStatus = ({
  status,
  total,
}: {
  status: AutomationSequenceStatus;
  total: number;
}) => {
  if (status.rearming) {
    return (
      <p className="text-label">
        {total === 1
          ? "Waiting for this condition to clear before starting again."
          : "Waiting for the final condition to clear before stage 1 can start again."}
      </p>
    );
  }
  return (
    <div className="text-label">
      {status.due_at ? (
        <p>Timing · Due {localTime(status.due_at)}</p>
      ) : (
        <p>Waiting for a report</p>
      )}
      {total > 1 && status.deadline && (
        <p>Deadline {localTime(status.deadline)}</p>
      )}
    </div>
  );
};
