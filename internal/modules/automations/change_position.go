package automations

import (
	"slices"
	"strings"
)

type changeLocation struct {
	node   changeObject
	parent changeObject
	key    string
	index  int
}

func (loc changeLocation) kind() string {
	switch loc.key {
	case "":
		return changeRoot
	case changeTriggers:
		return "trigger"
	case changeBranches:
		return changeBranch
	default:
		return changeStep
	}
}

func (loc changeLocation) items() []any {
	items, _ := loc.parent[loc.key].([]any)
	return items
}

func (loc changeLocation) remove() {
	items := slices.Delete(loc.items(), loc.index, loc.index+1)
	if len(items) == 0 && (loc.key == changeElse || loc.key == changeDefault) {
		delete(loc.parent, loc.key)
		return
	}
	loc.parent[loc.key] = items
}

func findChangeTarget(root changeObject, target string) (changeLocation, bool) {
	if target == changeRoot {
		return changeLocation{node: root}, true
	}
	if strings.HasPrefix(target, "trigger:") {
		return searchChangeList(root, changeTriggers, "trigger:", target)
	}
	return searchChangeList(root, changeSteps, "step:", target)
}

func searchChangeList(parent changeObject, key, prefix, target string) (changeLocation, bool) {
	items, _ := parent[key].([]any)
	for i, item := range items {
		node, _ := item.(changeObject)
		id, _ := node["id"].(string)
		if prefix+id == target {
			return changeLocation{node, parent, key, i}, true
		}
		if key == changeBranches {
			if found, ok := searchChangeList(node, changeSteps, "step:", target); ok {
				return found, true
			}
		} else if key != changeTriggers {
			if found, ok := searchChangeList(node, changeBranches, "branch:"+id+"/", target); ok {
				return found, true
			}
			for _, arm := range []string{changeThen, changeElse, changeDefault} {
				if found, ok := searchChangeList(node, arm, "step:", target); ok {
					return found, true
				}
			}
		}
	}
	return changeLocation{}, false
}

func changeDestination(root, at changeObject) (changeLocation, string) {
	for _, key := range []string{"before", changeAfter} {
		if target, ok := at[key].(string); ok {
			loc, found := findChangeTarget(root, target)
			if !found {
				return changeLocation{}, missingTarget
			}
			if key == changeAfter {
				loc.index++
			}
			return loc, ""
		}
	}
	return changeContainer(root, at)
}

func changeContainer(root, at changeObject) (changeLocation, string) {
	into, _ := at["into"].(string)
	loc := changeLocation{parent: root, key: into}
	if strings.Contains(into, ":") {
		target, arm, _ := strings.Cut(into, "/")
		if strings.HasPrefix(into, "branch:") {
			target, arm = into, changeSteps
		}
		owner, ok := findChangeTarget(root, target)
		if !ok {
			return changeLocation{}, missingTarget
		}
		loc.parent, loc.key = owner.node, arm
		if (arm == changeThen || arm == changeElse) && owner.node["kind"] != "if" ||
			(arm == changeDefault || arm == changeBranches) && owner.node["kind"] != "choose" {
			return changeLocation{}, invalidPosition
		}
	}
	if _, ok := loc.parent[loc.key].([]any); !ok && loc.key != changeElse && loc.key != changeDefault {
		return changeLocation{}, invalidPosition
	}
	if at["position"] == "end" {
		loc.index = len(loc.items())
	}
	return loc, ""
}

func insertChange(root, at changeObject, value any, kind string) string {
	loc, code := changeDestination(root, at)
	if code != "" {
		return code
	}
	if kind != "" && kind != loc.kind() {
		return invalidPosition
	}
	loc.parent[loc.key] = slices.Insert(loc.items(), loc.index, value)
	return ""
}
