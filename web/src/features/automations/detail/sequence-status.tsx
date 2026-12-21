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
}) => (
  <div className="text-label">
    <strong>
      Stage {status.stage} of {total}
    </strong>
    {status.due_at ? (
      <p>Timing · Due {localTime(status.due_at)}</p>
    ) : (
      <p>Waiting for a report</p>
    )}
    {status.deadline && <p>Deadline {localTime(status.deadline)}</p>}
  </div>
);
