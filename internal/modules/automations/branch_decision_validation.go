package automations

// ValidateBranchDecisionWithPreparedSnapshot validates arbitrary decision evidence
// and Run matches against an unchanged snapshot returned by DecodeDefinition,
// NormalizeDefinition, or NormalizeAndEncodeDefinition. It reuses that snapshot's
// structural preparation and size check. Freely constructed or edited snapshots
// must pass through one of those definition boundaries first. It never checks live
// definitions, Devices, or State. SQLite owns parent eligibility, duplicate
// rejection, and contiguous execution sequences.
func ValidateBranchDecisionWithPreparedSnapshot(
	decision BranchDecision,
	snapshot Definition,
	matchedTriggerIDs []TriggerID,
) error {
	if err := validateBranchDecisionShape(decision); err != nil {
		return err
	}
	return validateBranchDecisionSnapshot(decision, snapshot, matchedTriggerIDs)
}

// validateBranchDecisionSnapshot consumes shape-checked evidence and a prepared
// snapshot. The match set and snapshot-relative evidence are still unvalidated.
func validateBranchDecisionSnapshot(decision BranchDecision, snapshot Definition, matchedTriggerIDs []TriggerID) error {
	triggerIDs := make(map[TriggerID]bool)
	for _, trigger := range snapshot.Triggers {
		triggerIDs[trigger.ID] = true
	}
	matched := make(map[TriggerID]bool)
	if len(matchedTriggerIDs) > automationTriggerMaxCount {
		return invalid("Run match set exceeds Trigger bound")
	}
	for _, id := range matchedTriggerIDs {
		if !triggerIDs[id] || matched[id] {
			return invalid("Run matches must be unique immutable snapshot Trigger references")
		}
		matched[id] = true
	}
	step := findSnapshotStep(snapshot.Steps, decision.StepID)
	if step == nil || step.Kind() != decision.Kind() {
		return invalid("branch decision Step is not a matching branch in the immutable snapshot")
	}
	switch body := step.Body.(type) {
	case IfStep:
		return validateIfDecision(decision, body, matched)
	case ChooseStep:
		return validateChooseDecision(decision, body, matched)
	case CommandStep, DelayStep, NotificationStep, FunctionStep, SubAutomationStep, SetVariablesStep, ReadStateStep:
		return invalid("branch decision references nonbranch Step")
	default:
		return invalid("branch decision references unsupported Step")
	}
}

func validateIfDecision(decision BranchDecision, step IfStep, matched map[TriggerID]bool) error {
	body, ok := decision.Body.(IfDecision)
	if !ok {
		return invalid("unsupported If decision representation")
	}
	switch result := body.Result.(type) {
	case IfError:
		return nil
	case IfUnknown:
		return validateConditionRootEvidence(step.Conditions, result.Evaluation, matched)
	case IfSelected:
		if (result.Arm == IfElse && step.Else == nil) || (result.Arm == IfNoMatch && step.Else != nil) {
			return invalid("If fallback outcome disagrees with immutable Else presence")
		}
		return validateConditionRootEvidence(step.Conditions, result.Evaluation, matched)
	default:
		return invalid("unsupported If result representation")
	}
}

func validateChooseDecision(decision BranchDecision, step ChooseStep, matched map[TriggerID]bool) error {
	body, ok := decision.Body.(ChooseDecision)
	if !ok {
		return invalid("unsupported Choose decision representation")
	}
	var evaluations []ChooseEvaluation
	switch result := body.Result.(type) {
	case ChooseSelected:
		evaluations = result.Evaluations
	case ChooseFallback:
		evaluations = result.Evaluations
	case ChooseUnknown:
		evaluations = result.Evaluations
	case ChooseError:
		evaluations = result.Evaluations
	default:
		return invalid("unsupported Choose result representation")
	}
	count := len(evaluations)
	if count > len(step.Branches) {
		return invalid("Choose evaluated prefix exceeds immutable alternatives")
	}
	for index, item := range evaluations {
		branch := step.Branches[index]
		if item.BranchID != branch.ID {
			return invalid("Choose evaluations are not an immutable definition-order prefix")
		}
		if err := validateConditionRootEvidence(branch.Conditions, item.Evaluation, matched); err != nil {
			return err
		}
	}
	switch decision.Outcome() {
	case BranchDefault, BranchNoMatch:
		if count != len(step.Branches) || (decision.Outcome() == BranchDefault) != (step.Default != nil) {
			return invalid("Choose fallback requires all false alternatives and matching Default presence")
		}
	case BranchError:
		if count == len(step.Branches) {
			return invalid("Choose error cannot follow a complete false prefix")
		}
	case BranchChosen, BranchUnknown:
		// Selection and unknown already require a terminating root result.
	case BranchThen, BranchElse:
		return invalid("If outcome cannot belong to Choose")
	}
	return nil
}
