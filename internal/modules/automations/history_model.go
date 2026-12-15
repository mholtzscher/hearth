package automations

import (
	"time"
)

// HistoryKind discriminates a retained Run from a retained Skip.
type HistoryKind string

const (
	// HistoryRun identifies a retained Run.
	HistoryRun HistoryKind = "run"
	// HistorySkip identifies a retained Skip.
	HistorySkip HistoryKind = "skip"
)

// HistoryEntry is exactly one retained history record.
//
//sumtype:decl
type HistoryEntry interface{ isHistoryEntry() }

func (Run) isHistoryEntry()  {}
func (Skip) isHistoryEntry() {}

// HistorySummaryBody is the materialized Run-or-Skip projection.
//
//sumtype:decl
type HistorySummaryBody interface{ isHistorySummaryBody() }

type RunHistorySummary struct{ Status RunStatus }
type SkipHistorySummary struct{ Reason SkipReason }

func (RunHistorySummary) isHistorySummaryBody()  {}
func (SkipHistorySummary) isHistorySummaryBody() {}

// HistorySummary is the lightweight listing projection of one retained history record.
type HistorySummary struct {
	ID               string
	Body             HistorySummaryBody
	AutomationID     AutomationID
	AutomationName   string
	Revision         int64
	RecordedAt       time.Time
	Cause            AdmissionCause
	ConditionSummary ConditionDecisionSummary
}

// ListHistoryParams is a descending (recorded_at, id) keyset position scoped to one Automation.
type ListHistoryParams struct {
	AutomationID     AutomationID
	BeforeRecordedAt *time.Time
	BeforeID         *string
	Limit            int
}

// ActivityFilter selects matching Runs and Skips before pagination.
type ActivityFilter string

const (
	ActivityFilterAll       ActivityFilter = "all"
	ActivityFilterProblems  ActivityFilter = "problems"
	ActivityFilterCompleted ActivityFilter = "completed"
	ActivityFilterSkipped   ActivityFilter = "skipped"
	ActivityFilterRunning   ActivityFilter = "running"
)

// ActivityParams scopes a history page to an explicit Activity filter.
type ActivityParams struct {
	ListHistoryParams

	Filter ActivityFilter
}

// ActivityCounts covers all retained history for one Automation. Problems
// overlaps Skipped, so the individual counts need not sum to All.
type ActivityCounts struct {
	All, Problems, Completed, Skipped, Running int64
}

// ActivityContext identifies recorded Run or Step evidence for a summary.
type ActivityContext string

const (
	ActivityContextCommandFailed ActivityContext = "command_failed"
	ActivityContextWaiting       ActivityContext = "waiting"
	ActivityContextCoreStopping  ActivityContext = FailureCoreStopping
	ActivityContextCoreRestarted ActivityContext = FailureCoreRestarted
	ActivityContextExecutorFault ActivityContext = FailureExecutorFault
)

// ActivityItem adds optional Run evidence to a history summary.
type ActivityItem struct {
	HistorySummary

	StartedAt, CompletedAt *time.Time
	Context                *ActivityContext
}

// ActivityPage includes Automation-wide counts only on the first page.
type ActivityPage struct {
	Page[ActivityItem]

	Counts *ActivityCounts
}
