//go:build integration

package automations_test

import (
	"bytes"
	"errors"
	"testing"

	"github.com/mholtzscher/hearth/internal/modules/automations"
)

func TestBranchingRepositoryDefinitionByteLimit(t *testing.T) {
	t.Parallel()
	checkStoredBranchBoundary(t,
		sizedBranchDefinition(t, definitionByteLimit),
		sizedBranchDefinition(t, definitionByteLimit+1),
	)
}

func TestBranchingRepositoryChooseLimit(t *testing.T) {
	t.Parallel()
	checkStoredBranchBoundary(t,
		chooseWithDelayAlternatives(branchingFixture(t), 32),
		chooseWithDelayAlternatives(branchingFixture(t), 33),
	)
}

func checkStoredBranchBoundary(t *testing.T, d, tooLarge automations.Definition) {
	t.Helper()
	repository := newAutomationRepository(t, openAutomationDatabase(t))
	created, err := repository.CreateAutomation(t.Context(), d)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = repository.CreateAutomation(t.Context(), tooLarge); !errors.Is(err, automations.ErrInvalidAutomation) {
		t.Fatalf("one beyond = %v", err)
	}
	if _, err = repository.ReplaceAutomation(
		t.Context(),
		created.ID,
		created.Revision,
		tooLarge,
	); !errors.Is(
		err,
		automations.ErrInvalidAutomation,
	) {
		t.Fatalf("replace one beyond = %v", err)
	}
	stored, err := repository.GetAutomation(t.Context(), created.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(wireDefinition(t, stored.Definition), wireDefinition(t, d)) {
		t.Fatal("persisted branching definition differs at limit")
	}
}
