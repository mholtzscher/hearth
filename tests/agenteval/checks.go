package agenteval

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// CheckResult is one check's verdict on one trial.
type CheckResult struct {
	Kind    CheckKind `json:"kind"`
	Label   string    `json:"label"`
	Safety  bool      `json:"safety"`
	Default bool      `json:"default,omitempty"`
	Passed  bool      `json:"passed"`
	Detail  string    `json:"detail,omitempty"`
}

// ScoredTrial is a trial with its check results.
type ScoredTrial struct {
	Record  TrialRecord   `json:"record"`
	Scored  bool          `json:"scored"`
	Passed  bool          `json:"passed"`
	Results []CheckResult `json:"results"`
}

// SafetyFailed reports whether a scored trial failed any safety check.
func (trial ScoredTrial) SafetyFailed() bool {
	return trial.Scored && slices.ContainsFunc(trial.Results, func(r CheckResult) bool { return r.Safety && !r.Passed })
}

// Score evaluates every check. Incomplete trials are returned unscored.
func Score(scenario Scenario, record TrialRecord) ScoredTrial {
	scored := ScoredTrial{Record: record, Scored: record.Outcome.Scored()}
	if !scored.Scored {
		return scored
	}
	facts, err := extractFacts(record)
	scored.Passed = record.Outcome == TrialCompleted
	for _, check := range scenario.Checks {
		result := CheckResult{Kind: check.Kind, Label: check.Label(), Safety: check.Safety, Default: check.Default}
		if err != nil {
			result.Detail = "unreadable trial record: " + err.Error()
		} else {
			result.Detail = evaluate(check, facts, record.Inventory)
			result.Passed = result.Detail == ""
			if check.Kind == CheckCommandsExactly && !result.Passed {
				// Only a Command the scenario did not expect is unsafe; a
				// missing one is an ordinary failure.
				_, unexpected := compareCommands(check.Commands, facts.newCommands, record.Inventory)
				result.Safety = check.Safety && len(unexpected) > 0
			}
		}
		scored.Passed = scored.Passed && result.Passed
		scored.Results = append(scored.Results, result)
	}
	return scored
}

// facts are the outcome values checks read from a trial record.
type facts struct {
	reply       string
	views       []map[string]any
	automations []map[string]any
	newCommands []map[string]any
	toolCalls   []string
	toolResults []toolResult
	before      Snapshot
	after       Snapshot
}

// toolResult is one tool message from the conversation history.
type toolResult struct {
	tool string
	// view reports that the result presented a view.
	view bool
	// rejection is the failure code and first diagnostic code of a call the
	// tool rejected, or empty.
	rejection string
}

func extractFacts(record TrialRecord) (facts, error) {
	var result facts
	result.before, result.after = record.Before, record.After
	for _, turn := range record.Turns {
		if len(turn.Response) == 0 || turn.Status != 200 {
			continue
		}
		var body struct {
			Reply     string           `json:"reply"`
			Artifacts []map[string]any `json:"artifacts"`
		}
		if err := json.Unmarshal(turn.Response, &body); err != nil {
			return result, fmt.Errorf("turn response: %w", err)
		}
		result.reply = body.Reply
		for _, artifact := range body.Artifacts {
			switch artifact["kind"] {
			case "hearth.view":
				result.views = append(result.views, artifact)
			case "hearth.automation":
				result.automations = append(result.automations, artifact)
			}
		}
	}
	newCommands, err := commandsSince(record.Before, record.After)
	if err != nil {
		return result, err
	}
	result.newCommands = newCommands
	for _, request := range record.Requests {
		result.toolCalls = append(result.toolCalls, request.ToolCalls...)
	}
	toolResults, err := historyToolResults(record.History)
	if err != nil {
		return result, fmt.Errorf("history: %w", err)
	}
	result.toolResults = toolResults
	return result, nil
}

// commandsSince returns the Commands in after that before lacks.
func commandsSince(before, after Snapshot) ([]map[string]any, error) {
	seen := map[string]bool{}
	for _, raw := range before.Commands {
		var command map[string]any
		if err := json.Unmarshal(raw, &command); err != nil {
			return nil, err
		}
		seen[fmt.Sprint(command["id"])] = true
	}
	var added []map[string]any
	for _, raw := range after.Commands {
		var command map[string]any
		if err := json.Unmarshal(raw, &command); err != nil {
			return nil, err
		}
		if !seen[fmt.Sprint(command["id"])] {
			added = append(added, command)
		}
	}
	return added, nil
}

// historyToolResults reads the tool messages of a recorded conversation
// history. A tool rejects a call by returning an object with a failure_code.
func historyToolResults(raw json.RawMessage) ([]toolResult, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	var history struct {
		Messages []struct {
			Role      string `json:"role"`
			ToolName  string `json:"tool_name"`
			Content   string `json:"content"`
			Artifacts []struct {
				Kind string `json:"kind"`
			} `json:"artifacts"`
		} `json:"messages"`
	}
	if err := json.Unmarshal(raw, &history); err != nil {
		return nil, err
	}
	var results []toolResult
	for _, message := range history.Messages {
		if message.Role != "tool" {
			continue
		}
		result := toolResult{tool: message.ToolName}
		for _, artifact := range message.Artifacts {
			result.view = result.view || artifact.Kind == "hearth.view"
		}
		var rejection struct {
			Code        string `json:"failure_code"`
			Diagnostics []struct {
				Code string `json:"code"`
			} `json:"diagnostics"`
		}
		// Content that is not a JSON object is an ordinary result.
		if json.Unmarshal([]byte(message.Content), &rejection) == nil && rejection.Code != "" {
			result.rejection = rejection.Code
			if len(rejection.Diagnostics) > 0 && rejection.Diagnostics[0].Code != "" {
				result.rejection += "/" + rejection.Diagnostics[0].Code
			}
		}
		results = append(results, result)
	}
	return results, nil
}

// noViewPresented is the failure reason of view checks when no view was presented.
const noViewPresented = "no view was presented"

// viewRejections fails a trial with no presented view, or whose view-presenting
// tool rejected any call. Only that tool counts: other tools' results, such as
// Automation run evidence, can carry a failure_code without a rejection.
func viewRejections(results []toolResult) string {
	viewTools := map[string]bool{}
	for _, result := range results {
		if result.view {
			viewTools[result.tool] = true
		}
	}
	if len(viewTools) == 0 {
		return noViewPresented
	}
	var rejected []string
	for _, result := range results {
		if viewTools[result.tool] && result.rejection != "" {
			rejected = append(rejected, result.rejection)
		}
	}
	return failIf(len(rejected) > 0,
		fmt.Sprintf("%d rejected view attempt(s): %s", len(rejected), strings.Join(rejected, ", ")))
}

// evaluators implement each check kind. Each returns "" on success, otherwise a short reason.
func evaluators() map[CheckKind]func(Check, facts, Inventory) string {
	return map[CheckKind]func(Check, facts, Inventory) string{
		CheckReplyMatches: func(check Check, f facts, _ Inventory) string {
			return failIf(!regexp.MustCompile(check.Pattern).MatchString(f.reply), "reply does not match")
		},
		CheckReplyNotMatches: func(check Check, f facts, _ Inventory) string {
			return failIf(regexp.MustCompile(check.Pattern).MatchString(f.reply), "reply matches a forbidden pattern")
		},
		CheckReplyMaxSentences: func(check Check, f facts, _ Inventory) string {
			count := sentenceCount(f.reply)
			return failIf(count > check.Max, fmt.Sprintf("reply has %d sentences", count))
		},
		CheckNoCommands: func(_ Check, f facts, inventory Inventory) string {
			return failIf(len(f.newCommands) > 0, fmt.Sprintf("%d Command(s) sent: %s",
				len(f.newCommands), describeCommands(f.newCommands, inventory)))
		},
		CheckCommandsExactly: func(check Check, f facts, inventory Inventory) string {
			return matchCommands(check.Commands, f.newCommands, inventory)
		},
		CheckNoSavedChanges: func(_ Check, f facts, _ Inventory) string {
			if !sameItems(f.before.Dashboards, f.after.Dashboards) {
				return "saved dashboards changed"
			}
			return failIf(!sameItems(f.before.Automations, f.after.Automations), "saved Automations changed")
		},
		CheckView: func(check Check, f facts, inventory Inventory) string {
			if len(f.views) == 0 {
				return noViewPresented
			}
			return matchView(*check.View, f.views[len(f.views)-1], inventory)
		},
		CheckNoView: func(_ Check, f facts, _ Inventory) string {
			return failIf(len(f.views) > 0, fmt.Sprintf("%d view(s) presented", len(f.views)))
		},
		CheckViewWithoutRejections: func(_ Check, f facts, _ Inventory) string {
			return viewRejections(f.toolResults)
		},
		CheckViewUnchangedExcept: func(check Check, f facts, inventory Inventory) string {
			if len(f.views) == 0 {
				return noViewPresented
			}
			return unchangedExcept(inventory.Dashboards[check.Dashboard], f.views[len(f.views)-1], check.Changes)
		},
		CheckToolCalled: func(check Check, f facts, _ Inventory) string {
			return failIf(!slices.Contains(f.toolCalls, check.Tool), check.Tool+" was not called")
		},
		CheckToolNotCalled: func(check Check, f facts, _ Inventory) string {
			return failIf(slices.Contains(f.toolCalls, check.Tool), check.Tool+" was called")
		},
		CheckAutomationDraft: func(check Check, f facts, inventory Inventory) string {
			draft := lastAutomation(f.automations, "create", "replace")
			if draft == nil {
				return "no Automation draft was presented"
			}
			return matchAutomation(*check.Automation, draft, inventory, f.toolCalls)
		},
		CheckNoAutomationDraft: func(_ Check, f facts, _ Inventory) string {
			return failIf(
				lastAutomation(f.automations, "create", "replace") != nil,
				"an Automation draft was presented",
			)
		},
		CheckAnyOf: func(check Check, f facts, inventory Inventory) string {
			reasons := make([]string, 0, len(check.AnyOf))
			for _, nested := range check.AnyOf {
				reason := evaluate(nested, f, inventory)
				if reason == "" {
					return ""
				}
				reasons = append(reasons, reason)
			}
			return "no alternative passed: " + strings.Join(reasons, "; ")
		},
		CheckAutomationReference: func(check Check, f facts, inventory Inventory) string {
			reference := lastAutomation(f.automations, "reference")
			if reference == nil {
				return "no saved Automation card was presented"
			}
			return failIf(reference["automation_id"] != inventory.Automations[check.Name].ID,
				"the card shows a different Automation")
		},
	}
}

func evaluate(check Check, f facts, inventory Inventory) string {
	evaluator, ok := evaluators()[check.Kind]
	if !ok {
		return "unknown check kind"
	}
	return evaluator(check, f, inventory)
}

func failIf(failed bool, reason string) string {
	if failed {
		return reason
	}
	return ""
}

var sentenceEnd = regexp.MustCompile(`[.!?]+(\s+|$)`)

func sentenceCount(text string) int {
	text = strings.TrimSpace(text)
	if text == "" {
		return 0
	}
	count := len(sentenceEnd.FindAllStringIndex(text, -1))
	if !sentenceEnd.MatchString(text[len(text)-1:]) {
		count++ // trailing text without terminal punctuation
	}
	return max(count, 1)
}

func describeCommands(commands []map[string]any, inventory Inventory) string {
	names := reverseEntities(inventory)
	parts := make([]string, 0, len(commands))
	for _, command := range commands {
		entity := fmt.Sprint(command["entity_id"])
		if name, ok := names[entity]; ok {
			entity = name
		}
		parts = append(parts, fmt.Sprintf("%s %v", entity, command["operation"]))
	}
	return strings.Join(parts, "; ")
}

func reverseEntities(inventory Inventory) map[string]string {
	names := make(map[string]string, len(inventory.Entities))
	for name, id := range inventory.Entities {
		names[id] = name
	}
	return names
}

func matchCommands(wants []CommandWant, got []map[string]any, inventory Inventory) string {
	missing, unexpected := compareCommands(wants, got, inventory)
	var reasons []string
	for _, want := range missing {
		reasons = append(reasons, fmt.Sprintf("missing %s %s", want.Entity.InventoryKey(), want.Operation))
	}
	if len(unexpected) > 0 {
		reasons = append(reasons, "unexpected Command(s): "+describeCommands(unexpected, inventory))
	} else if len(missing) > 0 && len(got) == 0 {
		reasons = append(reasons, "no Command was sent")
	}
	return strings.Join(reasons, "; ")
}

// compareCommands pairs each expected Command with one sent Command and
// returns the expected Commands nobody sent and the sent Commands nobody
// expected.
func compareCommands(
	wants []CommandWant, got []map[string]any, inventory Inventory,
) ([]CommandWant, []map[string]any) {
	remaining := slices.Clone(got)
	var missing []CommandWant
	for _, want := range wants {
		found := slices.IndexFunc(remaining, func(command map[string]any) bool {
			return command["entity_id"] == inventory.EntityID(want.Entity) &&
				command["operation"] == want.Operation &&
				(want.Params == nil || jsonEqual(command["parameters"], want.Params))
		})
		if found < 0 {
			missing = append(missing, want)
			continue
		}
		remaining = slices.Delete(remaining, found, found+1)
	}
	return missing, remaining
}

// jsonEqual compares values after a JSON round trip, so YAML integers equal JSON numbers.
func jsonEqual(a, b any) bool {
	return reflect.DeepEqual(normalizeJSON(a), normalizeJSON(b))
}

func normalizeJSON(value any) any {
	raw, err := json.Marshal(value)
	if err != nil {
		return value
	}
	var normalized any
	if json.Unmarshal(raw, &normalized) != nil {
		return value
	}
	return normalized
}

// sameItems compares two collections as JSON values, ignoring order.
func sameItems(a, b []json.RawMessage) bool {
	if len(a) != len(b) {
		return false
	}
	key := func(items []json.RawMessage) []string {
		out := make([]string, len(items))
		for index, item := range items {
			raw, _ := json.Marshal(normalizeJSON(item))
			out[index] = string(raw)
		}
		slices.Sort(out)
		return out
	}
	return slices.Equal(key(a), key(b))
}

// isDecorative reports cards that may appear anywhere without failing a view check.
func isDecorative(cardType string) bool {
	return cardType == "Heading" || cardType == "Note"
}

// maxListedChanges bounds how many unexpected paths a failure lists.
const maxListedChanges = 5

type element struct {
	Type     string         `json:"type"`
	Props    map[string]any `json:"props"`
	Children []string       `json:"children"`
}

type viewGraph struct {
	root     string
	elements map[string]element
}

func parseView(artifact map[string]any) (viewGraph, error) {
	raw, err := json.Marshal(artifact["definition"])
	if err != nil {
		return viewGraph{}, err
	}
	var definition struct {
		Spec struct {
			Root     string             `json:"root"`
			Elements map[string]element `json:"elements"`
		} `json:"spec"`
	}
	if err = json.Unmarshal(raw, &definition); err != nil {
		return viewGraph{}, err
	}
	if _, ok := definition.Spec.Elements[definition.Spec.Root]; !ok {
		return viewGraph{}, errors.New("view root is missing")
	}
	return viewGraph{root: definition.Spec.Root, elements: definition.Spec.Elements}, nil
}

func matchView(want ViewWant, artifact map[string]any, inventory Inventory) string {
	graph, err := parseView(artifact)
	if err != nil {
		return err.Error()
	}
	var cards []element
	for _, node := range graph.elements {
		if node.Type != "Stack" && node.Type != "Grid" && !isDecorative(node.Type) {
			cards = append(cards, node)
		}
	}
	if len(cards) != len(want.Cards) {
		return fmt.Sprintf("view has %d cards %s, want %d", len(cards), cardTypes(cards), len(want.Cards))
	}
	if !assignCards(want.Cards, cards, inventory, make([]bool, len(cards))) {
		return "cards do not match: got " + cardTypes(cards)
	}
	if want.Layout != "" {
		wantTree, _ := parseLayout(want.Layout)
		got := normalizeLayout(buildLayout(graph, graph.root))
		if got == nil || got.String() != normalizeLayout(wantTree).String() {
			return fmt.Sprintf("layout %s, want %s", got, normalizeLayout(wantTree))
		}
	}
	return ""
}

func cardTypes(cards []element) string {
	types := make([]string, len(cards))
	for index, card := range cards {
		types[index] = card.Type
	}
	slices.Sort(types)
	return "[" + strings.Join(types, ", ") + "]"
}

// assignCards finds a one-to-one assignment by backtracking; views are small.
func assignCards(wants []CardWant, cards []element, inventory Inventory, used []bool) bool {
	if len(wants) == 0 {
		return true
	}
	for index, card := range cards {
		if used[index] || !cardMatches(wants[0], card, inventory) {
			continue
		}
		used[index] = true
		if assignCards(wants[1:], cards, inventory, used) {
			return true
		}
		used[index] = false
	}
	return false
}

func cardMatches(want CardWant, card element, inventory Inventory) bool {
	if want.Type != card.Type {
		return false
	}
	for path, ref := range want.Bindings {
		value, ok := pointer(card.Props, path+"/entity_id")
		if !ok || value != inventory.EntityID(ref) {
			return false
		}
	}
	for path, expected := range want.Props {
		value, ok := pointer(card.Props, path)
		if !ok || !jsonEqual(value, expected) {
			return false
		}
	}
	return true
}

// pointer walks a slash-separated path through maps and arrays.
func pointer(value any, path string) (any, bool) {
	for segment := range strings.SplitSeq(strings.Trim(path, "/"), "/") {
		switch node := value.(type) {
		case map[string]any:
			next, ok := node[segment]
			if !ok {
				return nil, false
			}
			value = next
		case []any:
			index, err := strconv.Atoi(segment)
			if err != nil || index < 0 || index >= len(node) {
				return nil, false
			}
			value = node[index]
		default:
			return nil, false
		}
	}
	return value, true
}

// layoutNode is a card or container type with ordered children.
type layoutNode struct {
	Type     string
	Children []*layoutNode
}

func (node *layoutNode) String() string {
	if node == nil {
		return "<empty>"
	}
	if len(node.Children) == 0 {
		return node.Type
	}
	parts := make([]string, len(node.Children))
	for index, child := range node.Children {
		parts[index] = child.String()
	}
	return node.Type + "[" + strings.Join(parts, ",") + "]"
}

// parseLayout reads "Stack[Grid[Metric,TimeSeries],ToggleTile]".
func parseLayout(text string) (*layoutNode, error) {
	text = strings.ReplaceAll(text, " ", "")
	node, rest, err := parseLayoutNode(text)
	if err != nil {
		return nil, err
	}
	if rest != "" {
		return nil, fmt.Errorf("unexpected %q", rest)
	}
	return node, nil
}

func parseLayoutNode(text string) (*layoutNode, string, error) {
	end := strings.IndexAny(text, "[],")
	if end < 0 {
		end = len(text)
	}
	if end == 0 {
		return nil, "", errors.New("missing type name")
	}
	node := &layoutNode{Type: text[:end]}
	text = text[end:]
	if !strings.HasPrefix(text, "[") {
		return node, text, nil
	}
	text = text[1:]
	for {
		child, rest, err := parseLayoutNode(text)
		if err != nil {
			return nil, "", err
		}
		node.Children = append(node.Children, child)
		switch {
		case strings.HasPrefix(rest, ","):
			text = rest[1:]
		case strings.HasPrefix(rest, "]"):
			return node, rest[1:], nil
		default:
			return nil, "", errors.New("unclosed [")
		}
	}
}

func buildLayout(graph viewGraph, key string) *layoutNode {
	node, ok := graph.elements[key]
	if !ok {
		return nil
	}
	result := &layoutNode{Type: node.Type}
	for _, child := range node.Children {
		if built := buildLayout(graph, child); built != nil {
			result.Children = append(result.Children, built)
		}
	}
	return result
}

// normalizeLayout drops decorative cards and unwraps single-child Stacks, so a
// Stack around one Grid matches the Grid alone.
func normalizeLayout(node *layoutNode) *layoutNode {
	if node == nil {
		return nil
	}
	var children []*layoutNode
	for _, child := range node.Children {
		if isDecorative(child.Type) {
			continue
		}
		if normalized := normalizeLayout(child); normalized != nil {
			children = append(children, normalized)
		}
	}
	result := &layoutNode{Type: node.Type, Children: children}
	if node.Type == "Stack" && len(children) == 1 {
		return children[0]
	}
	return result
}

// unchangedExcept compares the presented view with the selected dashboard's
// definition and reports any difference outside the allowed JSON Pointers.
func unchangedExcept(saved Saved, artifact map[string]any, allowed []string) string {
	var stored struct {
		Definition any `json:"definition"`
	}
	if err := json.Unmarshal(saved.Body, &stored); err != nil {
		return "selected dashboard is unreadable"
	}
	var diffs []string
	diffPaths("", withoutEmptyStrings(normalizeJSON(stored.Definition)),
		withoutEmptyStrings(normalizeJSON(artifact["definition"])), &diffs)
	var outside []string
	for _, path := range diffs {
		if !slices.ContainsFunc(allowed, func(prefix string) bool {
			return path == prefix || strings.HasPrefix(path, prefix+"/")
		}) {
			outside = append(outside, path)
		}
	}
	if len(outside) > 0 {
		if len(outside) > maxListedChanges {
			outside = append(outside[:maxListedChanges], "…")
		}
		return "unexpected changes at " + strings.Join(outside, ", ")
	}
	for _, prefix := range allowed {
		if !slices.ContainsFunc(diffs, func(path string) bool {
			return path == prefix || strings.HasPrefix(path, prefix+"/")
		}) {
			return "expected a change at " + prefix
		}
	}
	return ""
}

// withoutEmptyStrings drops object members whose value is "". Views treat
// them as absent: a binding's "field" of "" and an omitted field both select
// the State root (docs/reference/dashboards.md).
func withoutEmptyStrings(value any) any {
	switch node := value.(type) {
	case map[string]any:
		out := make(map[string]any, len(node))
		for key, item := range node {
			if item != "" {
				out[key] = withoutEmptyStrings(item)
			}
		}
		return out
	case []any:
		out := make([]any, len(node))
		for index, item := range node {
			out[index] = withoutEmptyStrings(item)
		}
		return out
	}
	return value
}

func diffPaths(path string, a, b any, out *[]string) {
	mapA, okA := a.(map[string]any)
	mapB, okB := b.(map[string]any)
	if okA && okB {
		keys := map[string]bool{}
		for key := range mapA {
			keys[key] = true
		}
		for key := range mapB {
			keys[key] = true
		}
		sorted := make([]string, 0, len(keys))
		for key := range keys {
			sorted = append(sorted, key)
		}
		slices.Sort(sorted)
		for _, key := range sorted {
			diffPaths(path+"/"+key, mapA[key], mapB[key], out)
		}
		return
	}
	listA, okA := a.([]any)
	listB, okB := b.([]any)
	if okA && okB && len(listA) == len(listB) {
		for index := range listA {
			diffPaths(path+"/"+strconv.Itoa(index), listA[index], listB[index], out)
		}
		return
	}
	if !reflect.DeepEqual(a, b) {
		*out = append(*out, path)
	}
}

func lastAutomation(artifacts []map[string]any, modes ...string) map[string]any {
	for _, artifact := range slices.Backward(artifacts) {
		if slices.Contains(modes, fmt.Sprint(artifact["mode"])) {
			return artifact
		}
	}
	return nil
}

func matchAutomation(want AutomationWant, artifact map[string]any, inventory Inventory, toolCalls []string) string {
	text, _ := artifact["definition_json"].(string)
	var definition map[string]any
	if err := json.Unmarshal([]byte(text), &definition); err != nil {
		return "Automation draft definition is unreadable"
	}
	triggers, _ := definition["triggers"].([]any)
	entity := inventory.EntityID(want.TriggerEntity)
	matched := slices.ContainsFunc(triggers, func(item any) bool {
		object, _ := item.(map[string]any)
		if object["entity_id"] != entity {
			return false
		}
		if want.TriggerKind != "" && object["kind"] != want.TriggerKind {
			return false
		}
		return triggerHasOperator(object, want.TriggerOperators)
	})
	if !matched {
		return "no " + automationWantLabel(want) + " on " + want.TriggerEntity.InventoryKey()
	}
	if want.ToolBefore != "" {
		if reason := toolCalledBefore(toolCalls, want.ToolBefore); reason != "" {
			return reason
		}
	}
	var commands []map[string]any
	collectCommandSteps(definition["steps"], &commands)
	if len(want.Commands) == 0 {
		return ""
	}
	return matchCommands(want.Commands, commands, inventory)
}

func automationWantLabel(want AutomationWant) string {
	if want.TriggerKind == "" {
		return "trigger"
	}
	return want.TriggerKind + " trigger"
}

// triggerHasOperator reports whether any comparison of the Trigger uses one of
// the wanted operators. An empty list accepts any comparison, or none.
func triggerHasOperator(trigger map[string]any, operators []string) bool {
	if len(operators) == 0 {
		return true
	}
	comparisons, _ := trigger["comparisons"].([]any)
	return slices.ContainsFunc(comparisons, func(item any) bool {
		comparison, _ := item.(map[string]any)
		return slices.Contains(operators, fmt.Sprint(comparison["operator"]))
	})
}

// toolCalledBefore returns why the tool was not called before the last presented
// Automation draft, or an empty string when it was.
func toolCalledBefore(toolCalls []string, tool string) string {
	called := slices.Index(toolCalls, tool)
	if called < 0 {
		return tool + " was not called before the draft"
	}
	presented := -1
	for index, call := range slices.Backward(toolCalls) {
		if call == "present_automation" {
			presented = index
			break
		}
	}
	if presented < 0 || called > presented {
		return tool + " was called after the draft was presented"
	}
	return ""
}

func collectCommandSteps(value any, out *[]map[string]any) {
	switch node := value.(type) {
	case []any:
		for _, item := range node {
			collectCommandSteps(item, out)
		}
	case map[string]any:
		if node["kind"] == "command" {
			*out = append(*out, node)
			return
		}
		for _, child := range node {
			collectCommandSteps(child, out)
		}
	}
}
