package automations_test

import (
	"errors"
	"testing"
	"time"

	"github.com/mholtzscher/hearth/internal/modules/automations"
)

func TestSubAutomationCompletionRequiresLocalStop(t *testing.T) {
	t.Parallel()
	const child automations.RunID = "arn_01890f47-7a6b-7c4d-8e9f-0123456789ab"
	at := time.Now().UTC()
	running := automations.SubAutomationExecutionDetails{
		StartedAt: at, State: automations.SubAutomationRunning{ChildRunID: child},
	}
	completion := automations.StepExecutionCompletion{
		RunID: "arn_01890f47-7a6b-7c4d-8e9f-0123456789ac", StepID: "call",
		Evidence: automations.SubAutomationStopped{At: at, ReasonCode: automations.FailureExecutorFault},
	}
	if _, _, err := automations.CompleteStepDetails(
		running,
		completion,
	); !errors.Is(
		err,
		automations.ErrInvalidAutomation,
	) {
		t.Fatalf("executor fault as local stop = %v", err)
	}
	completion.Evidence = automations.SubAutomationStopped{At: at, ReasonCode: automations.FailureCoreStopping}
	got, _, err := automations.CompleteStepDetails(running, completion)
	want := automations.SubAutomationExecutionDetails{
		StartedAt: at,
		State: automations.SubAutomationInterrupted{
			ChildRunID: child, CompletedAt: at, ReasonCode: automations.FailureCoreStopping,
		},
	}
	if err != nil || got != want {
		t.Fatalf("local stop = %#v, %v", got, err)
	}
}
