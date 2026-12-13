import { automationJsonText } from "../../../api/automation-json";
import type { AutomationRun } from "../../../api/types";
import {
  Collapsible,
  CollapsiblePanel,
  CollapsibleTrigger,
} from "../../../components/collapsible";
import { EmptyRow } from "../../../components/empty-row";
import { StatusChip } from "../../../components/status-chip";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "../../../components/table";
import { valueFailureLabel } from "../run-evidence";
import { StepExecutionEvidence } from "./execution-evidence";

export const StepExecutionTimeline = ({ run }: { run: AutomationRun }) => (
  <Table className="mt-1" aria-label="Step execution timeline">
    <TableHeader>
      <TableRow>
        <TableHead>Sequence</TableHead>
        <TableHead>Step id</TableHead>
        <TableHead>Kind</TableHead>
        <TableHead>Phase</TableHead>
        <TableHead>Evidence</TableHead>
        <TableHead>Started</TableHead>
        <TableHead>Completed</TableHead>
      </TableRow>
    </TableHeader>
    <TableBody>
      {run.executions.length === 0 && (
        <EmptyRow
          colSpan={7}
          message="This Run has no durably reached Steps."
        />
      )}
      {[...run.executions]
        .toSorted((a, b) => a.sequence - b.sequence)
        .map((execution) => (
          <TableRow key={execution.step_id}>
            <TableCell>{execution.sequence}</TableCell>
            <TableCell className="text-label font-mono">
              {execution.step_id}
            </TableCell>
            <TableCell>
              {execution.kind === "sub_automation"
                ? "Sub-automation"
                : execution.kind}
            </TableCell>
            <TableCell>
              <StatusChip status={execution.phase} />
            </TableCell>
            <TableCell>
              <StepExecutionEvidence
                execution={execution}
                snapshot={run.snapshot}
              />
              {"value_failure" in execution.evidence &&
                execution.evidence.value_failure && (
                  <p>
                    Step value failure:{" "}
                    {valueFailureLabel(execution.evidence.value_failure)}
                  </p>
                )}
              {execution.kind !== "if" && execution.kind !== "choose" && (
                <Collapsible>
                  <CollapsibleTrigger>
                    Exact execution JSON for {execution.step_id}
                  </CollapsibleTrigger>
                  <CollapsiblePanel hiddenUntilFound keepMounted>
                    <pre className="text-label max-h-96 overflow-auto font-mono break-all whitespace-pre-wrap">
                      {automationJsonText(execution)}
                    </pre>
                  </CollapsiblePanel>
                </Collapsible>
              )}
            </TableCell>
            <TableCell className="text-label font-mono">
              {execution.started_at}
            </TableCell>
            <TableCell className="text-label font-mono">
              {execution.completed_at ?? "—"}
            </TableCell>
          </TableRow>
        ))}
    </TableBody>
  </Table>
);
