package automations

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
)

var changePointerPattern = regexp.MustCompile(`^(/([^~/]|~[01])*)*$`)

func editPointer(node changeObject, pointer string, value any, remove bool) string {
	tokens := strings.Split(pointer[1:], "/")
	for i, t := range tokens {
		tokens[i] = strings.ReplaceAll(strings.ReplaceAll(t, "~1", "/"), "~0", "~")
	}
	_, ok := editPointerValue(node, tokens, value, remove)
	if !ok {
		return invalidPointer
	}
	return ""
}

func editPointerValue(current any, tokens []string, value any, remove bool) (any, bool) {
	key := tokens[0]
	last := len(tokens) == 1
	switch container := current.(type) {
	case changeObject:
		child, exists := container[key]
		if !exists && (!last || remove) {
			return nil, false
		}
		switch {
		case !last:
			next, ok := editPointerValue(child, tokens[1:], value, remove)
			if !ok {
				return nil, false
			}
			if remove && emptyOptionalArm(container, key, next) {
				delete(container, key)
				return current, true
			}
			container[key] = next
		case remove:
			delete(container, key)
		default:
			container[key] = value
		}
	case []any:
		return editArray(container, tokens, value, remove)
	default:
		return nil, false
	}
	return current, true
}

func editArray(container []any, tokens []string, value any, remove bool) (any, bool) {
	key, last := tokens[0], len(tokens) == 1
	if last && !remove && key == "-" {
		return append(container, value), true
	}
	i, err := strconv.Atoi(key)
	if err != nil || i < 0 || i >= len(container) || strconv.Itoa(i) != key {
		return nil, false
	}
	switch {
	case !last:
		next, ok := editPointerValue(container[i], tokens[1:], value, remove)
		if !ok {
			return nil, false
		}
		container[i] = next
	case remove:
		return slices.Delete(container, i, i+1), true
	default:
		container[i] = value
	}
	return container, true
}

func emptyOptionalArm(node changeObject, key string, value any) bool {
	items, ok := value.([]any)
	return ok && len(items) == 0 &&
		((key == changeElse && node["kind"] == "if") || (key == changeDefault && node["kind"] == "choose"))
}
