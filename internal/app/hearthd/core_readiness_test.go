package hearthd //nolint:testpackage // Tests exercise package-private readiness assembly.

import (
	"context"
	"errors"
	"testing"
)

type commandAdmissionStub struct{ open bool }

func (stub commandAdmissionStub) CommandAdmissionOpen() bool { return stub.open }

type operationAdmissionStub struct{ open bool }

func (stub operationAdmissionStub) AdmissionOpen() bool { return stub.open }

// TestCoreReadinessReportsEachDependencyAndAdmissionFault protects the single
// readiness computation shared by /readyz and hearth.core.ready: a dependency
// keeps its own code, and every closed admission gate names itself with a
// fixed code instead of collapsing into "unknown".
func TestCoreReadinessReportsEachDependencyAndAdmissionFault(t *testing.T) {
	t.Parallel()
	open := func() (commandAdmissionStub, operationAdmissionStub) {
		return commandAdmissionStub{open: true}, operationAdmissionStub{open: true}
	}
	t.Run("ready", func(t *testing.T) {
		t.Parallel()
		command, operation := open()
		readiness := NewCoreReadiness(&testReadiness{}, command, operation, operation, operation)
		if err := readiness.Check(context.Background()); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("dependency failure keeps its code", func(t *testing.T) {
		t.Parallel()
		command, operation := open()
		readiness := NewCoreReadiness(
			readinessStub{err: readinessError{code: "nats_disconnected"}},
			command, operation, operation, operation,
		)
		if got := readinessReason(readiness.Check(context.Background())); got != "nats_disconnected" {
			t.Fatalf("readiness reason = %q, want nats_disconnected", got)
		}
	})
	t.Run("missing dependency checker", func(t *testing.T) {
		t.Parallel()
		command, operation := open()
		readiness := NewCoreReadiness(nil, command, operation, operation, operation)
		if got := readinessReason(readiness.Check(context.Background())); got != "dependencies_uninitialized" {
			t.Fatalf("readiness reason = %q, want dependencies_uninitialized", got)
		}
	})
	for _, test := range []struct {
		name   string
		closed func(commandAdmissionStub, operationAdmissionStub) ReadinessChecker
		want   string
	}{
		{
			name: "command admission",
			closed: func(_ commandAdmissionStub, operation operationAdmissionStub) ReadinessChecker {
				return NewCoreReadiness(&testReadiness{}, commandAdmissionStub{}, operation, operation, operation)
			},
			want: "command_admission_closed",
		},
		{
			name: "automation admission",
			closed: func(command commandAdmissionStub, operation operationAdmissionStub) ReadinessChecker {
				return NewCoreReadiness(&testReadiness{}, command, operationAdmissionStub{}, operation, operation)
			},
			want: "automation_admission_closed",
		},
		{
			name: "function admission",
			closed: func(command commandAdmissionStub, operation operationAdmissionStub) ReadinessChecker {
				return NewCoreReadiness(&testReadiness{}, command, operation, operationAdmissionStub{}, operation)
			},
			want: "function_admission_closed",
		},
		{
			name: "agent admission",
			closed: func(command commandAdmissionStub, operation operationAdmissionStub) ReadinessChecker {
				return NewCoreReadiness(&testReadiness{}, command, operation, operation, operationAdmissionStub{})
			},
			want: "agent_admission_closed",
		},
		{
			name: "missing command gate",
			closed: func(_ commandAdmissionStub, operation operationAdmissionStub) ReadinessChecker {
				return NewCoreReadiness(&testReadiness{}, nil, operation, operation, operation)
			},
			want: "command_admission_closed",
		},
		{
			name: "missing automation gate",
			closed: func(command commandAdmissionStub, operation operationAdmissionStub) ReadinessChecker {
				return NewCoreReadiness(&testReadiness{}, command, nil, operation, operation)
			},
			want: "automation_admission_closed",
		},
		{
			name: "missing function gate",
			closed: func(command commandAdmissionStub, operation operationAdmissionStub) ReadinessChecker {
				return NewCoreReadiness(&testReadiness{}, command, operation, nil, operation)
			},
			want: "function_admission_closed",
		},
		{
			name: "missing agent gate",
			closed: func(command commandAdmissionStub, operation operationAdmissionStub) ReadinessChecker {
				return NewCoreReadiness(&testReadiness{}, command, operation, operation, nil)
			},
			want: "agent_admission_closed",
		},
	} {
		t.Run(test.name+" closed", func(t *testing.T) {
			t.Parallel()
			command, operation := open()
			readiness := test.closed(command, operation)
			if got := readinessReason(readiness.Check(context.Background())); got != test.want {
				t.Fatalf("readiness reason = %q, want %q", got, test.want)
			}
		})
	}
}

// TestCoreReadinessKeepsDependencyCauseBeforeAdmission protects ordering: a
// dependency fault is the reason even while admission is also closed, so the
// gauge keeps pointing at the first thing that must recover.
func TestCoreReadinessKeepsDependencyCauseBeforeAdmission(t *testing.T) {
	t.Parallel()
	readiness := NewCoreReadiness(
		readinessStub{err: readinessError{code: "sqlite_unavailable"}},
		commandAdmissionStub{},
		operationAdmissionStub{},
		operationAdmissionStub{},
		operationAdmissionStub{},
	)
	if got := readinessReason(readiness.Check(context.Background())); got != "sqlite_unavailable" {
		t.Fatalf("readiness reason = %q, want sqlite_unavailable", got)
	}
	if got := readinessReason(errors.Join(readinessError{code: "sqlite_unavailable"})); got != "sqlite_unavailable" {
		t.Fatalf("joined readiness reason = %q", got)
	}
}
