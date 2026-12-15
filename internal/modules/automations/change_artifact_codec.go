package automations

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"
)

const ChangeArtifactKind = "hearth.automation_changes"
const MaxChangeSummary = 240

var definitionHashPattern = regexp.MustCompile(`^[0-9a-f]{64}$`)

type ChangeBase struct {
	Mode             string `json:"mode"`
	AutomationID     string `json:"automation_id,omitempty"`
	ExpectedRevision int64  `json:"expected_revision,omitempty"`
	DefinitionSHA256 string `json:"definition_sha256"`
}

type ChangeArtifact struct {
	Kind           string     `json:"kind"`
	ArtifactID     string     `json:"artifact_id"`
	SchemaVersion  int        `json:"schema_version"`
	Base           ChangeBase `json:"base"`
	Summary        string     `json:"summary"`
	Changes        Changes    `json:"changes"`
	DefinitionJSON string     `json:"definition_json"`
}

func ValidChangeSummary(summary string) bool {
	return strings.TrimSpace(summary) != "" && utf8.RuneCountInString(summary) <= MaxChangeSummary
}

// ParseChangeArtifact validates a bounded v1 proposal for stream and history.
//
//nolint:goconst // Wire field names are clearer as literals.
func ParseChangeArtifact(raw []byte) (ChangeArtifact, error) {
	var artifact ChangeArtifact
	if len(raw) > 1<<20 {
		return artifact, fmt.Errorf("automation change artifact too large")
	}
	var fields map[string]json.RawMessage
	required := []string{"kind", "artifact_id", "schema_version", "base", "summary", "changes", "definition_json"}
	if json.Unmarshal(raw, &fields) != nil || decodeArtifactFields(fields, &artifact, required...) != nil ||
		artifact.Kind != ChangeArtifactKind ||
		artifact.SchemaVersion != 1 ||
		validateAutomationUUID(artifact.ArtifactID, "aart") != nil ||
		!ValidChangeSummary(artifact.Summary) {
		return ChangeArtifact{}, fmt.Errorf("invalid automation change artifact")
	}
	if err := validateChangeBase(fields["base"], artifact.Base); err != nil {
		return ChangeArtifact{}, err
	}
	if _, err := artifact.Changes.decode(); err != nil {
		return ChangeArtifact{}, err
	}
	if _, err := DecodeDefinition([]byte(artifact.DefinitionJSON)); err != nil {
		return ChangeArtifact{}, err
	}
	return artifact, nil
}

//nolint:goconst // Wire field names are clearer as literals.
func validateChangeBase(raw []byte, base ChangeBase) error {
	value, err := decodeJSONValue(raw)
	fields, _ := value.(changeObject)
	if err != nil || !definitionHashPattern.MatchString(base.DefinitionSHA256) {
		return fmt.Errorf("invalid draft hash")
	}
	switch base.Mode {
	case "create":
		if changeFields(fields, "mode", "definition_sha256") {
			return nil
		}
	case "replace":
		if changeFields(fields, "mode", "definition_sha256", "automation_id", "expected_revision") &&
			base.ExpectedRevision > 0 {
			_, err = ParseAutomationID(base.AutomationID)
			return err
		}
	}
	return fmt.Errorf("invalid automation change base")
}
