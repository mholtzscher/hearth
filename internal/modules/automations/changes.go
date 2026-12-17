package automations

import (
	"encoding/json"
	"fmt"
	"maps"
	"strings"
)

const (
	changeRoot     = "automation"
	changeStep     = "step"
	changeSteps    = "steps"
	changeBranch   = "branch"
	changeTriggers = "triggers"
	changeBranches = "branches"
	changeDefault  = "default"
	changeThen     = "then"
	changeElse     = "else"
	changeInsert   = "insert"
	changeRemove   = "remove"
	changeAfter    = "after"

	MaxChanges      = 32
	invalidPosition = "invalid_position"
	missingTarget   = "target_not_found"
	invalidPointer  = "invalid_pointer"
)

// Changes keeps JSON values (including large numbers) intact for replay.
type Changes []json.RawMessage

// ChangeError indexes the failed operation from zero.
type ChangeError struct {
	Change int    `json:"change"`
	Code   string `json:"code"`
}

func (e *ChangeError) Error() string { return fmt.Sprintf("changes[%d]: %s", e.Change, e.Code) }

func ValidChangeTarget(target string) bool {
	if target == changeRoot {
		return true
	}
	kind, id, _ := strings.Cut(target, ":")
	switch kind {
	case "trigger", changeStep:
		return subjectSlugPattern.MatchString(id)
	case changeBranch:
		choose, branch, _ := strings.Cut(id, "/")
		return subjectSlugPattern.MatchString(choose) && subjectSlugPattern.MatchString(branch)
	}
	return false
}

type changeObject = map[string]any

func changeFields(object changeObject, keys ...string) bool {
	if len(object) != len(keys) {
		return false
	}
	for _, key := range keys {
		if _, ok := object[key]; !ok {
			return false
		}
	}
	return true
}

func (changes Changes) decode() ([]changeObject, error) {
	if len(changes) == 0 || len(changes) > MaxChanges {
		return nil, fmt.Errorf("expected 1–%d changes", MaxChanges)
	}
	ops := make([]changeObject, len(changes))
	for i, raw := range changes {
		value, err := decodeJSONValue(raw)
		op, ok := value.(changeObject)
		if err != nil || !ok || !validChangeFields(op) {
			return nil, &ChangeError{i, "invalid_change"}
		}
		if pointer, hasPointer := op["pointer"].(string); hasPointer &&
			(!changePointerPattern.MatchString(pointer) || pointer == "" && op["op"] == changeRemove) {
			return nil, &ChangeError{i, invalidPointer}
		}
		if op["op"] != changeInsert {
			target, _ := op["target"].(string)
			if !ValidChangeTarget(target) {
				return nil, &ChangeError{i, "invalid_target"}
			}
		}
		if at, exists := op["at"]; exists && !validChangePosition(at) {
			return nil, &ChangeError{i, invalidPosition}
		}
		ops[i] = op
	}
	return ops, nil
}

func validChangeFields(op changeObject) bool {
	_, pointer := op["pointer"].(string)
	switch op["op"] {
	case "set":
		return pointer && changeFields(op, "op", "target", "pointer", "value")
	case changeRemove:
		return changeFields(op, "op", "target") || pointer && changeFields(op, "op", "target", "pointer")
	case changeInsert:
		return changeFields(op, "op", "value", "at")
	case "move":
		return changeFields(op, "op", "target", "at")
	}
	return false
}

func validChangePosition(value any) bool {
	at, _ := value.(changeObject)
	for _, key := range []string{"before", changeAfter} {
		if changeFields(at, key) {
			target, _ := at[key].(string)
			return target != changeRoot && ValidChangeTarget(target)
		}
	}
	if !changeFields(at, "into", "position") || at["position"] != "start" && at["position"] != "end" {
		return false
	}
	into, _ := at["into"].(string)
	if into == changeSteps || into == changeTriggers || strings.HasPrefix(into, "branch:") && ValidChangeTarget(into) {
		return true
	}
	target, arm, _ := strings.Cut(into, "/")
	if !strings.HasPrefix(target, "step:") || !ValidChangeTarget(target) {
		return false
	}
	switch arm {
	case changeThen, changeElse, changeDefault, changeBranches:
		return true
	}
	return false
}

// ApplyChanges edits a private JSON tree in order. Only the final result goes
// through presentation validation, so intermediate sequences can be empty.
func ApplyChanges(definition []byte, changes Changes) ([]byte, error) {
	ops, err := changes.decode()
	if err != nil {
		return nil, err
	}
	value, err := decodeJSONValue(definition)
	root, ok := value.(changeObject)
	if err != nil || !ok {
		return nil, fmt.Errorf("invalid draft definition")
	}
	for i, op := range ops {
		if code := applyChange(root, op); code != "" {
			return nil, &ChangeError{i, code}
		}
	}
	return json.Marshal(root)
}

func applyChange(root, op changeObject) string {
	target, _ := op["target"].(string)
	at, _ := op["at"].(changeObject)
	if op["op"] == changeInsert {
		return insertChange(root, at, op["value"], "")
	}
	loc, ok := findChangeTarget(root, target)
	if !ok {
		return missingTarget
	}
	if op["op"] == "move" {
		if target == changeRoot {
			return invalidPosition
		}
		// Resolve before detaching to distinguish a missing anchor from a
		// destination inside the moving subtree. Resolve again for shifted indexes.
		if _, code := changeDestination(root, at); code != "" {
			return code
		}
		loc.remove()
		code := insertChange(root, at, loc.node, loc.kind())
		if code == missingTarget {
			return invalidPosition
		}
		return code
	}
	pointer, hasPointer := op["pointer"].(string)
	if !hasPointer {
		if target == changeRoot {
			return invalidPosition
		}
		loc.remove()
		return ""
	}
	if pointer != "" {
		return editPointer(loc, pointer, op["value"], op["op"] == changeRemove)
	}
	replacement, ok := op["value"].(changeObject)
	oldID, _ := loc.node["id"].(string)
	if !ok || target != changeRoot && replacement["id"] != oldID {
		return "id_mismatch"
	}
	clear(loc.node)
	maps.Copy(loc.node, replacement)
	return ""
}
