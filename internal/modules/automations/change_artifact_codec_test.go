package automations_test

import (
	"strings"
	"testing"

	"github.com/mholtzscher/hearth/internal/modules/automations"
)

func TestChangeArtifactCodec(t *testing.T) {
	t.Parallel()
	const raw = `{"kind":"hearth.automation_changes","schema_version":1,"artifact_id":"aart_01890f47-7a6b-7c4d-8e9f-0123456789ab","summary":"Rename","base":{"mode":"replace","automation_id":"aut_01890f47-7a6b-7c4d-8e9f-0123456789ab","expected_revision":2,"definition_sha256":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"},"changes":[{"op":"set","target":"automation","pointer":"/name","value":"New"}],"definition_json":"{\"name\":\"New\",\"enabled\":false,\"triggers\":[],\"steps\":[{\"id\":\"wait\",\"kind\":\"delay\",\"duration_ms\":1}]}"}`
	got, err := automations.ParseChangeArtifact([]byte(raw))
	if err != nil || got.Base.ExpectedRevision != 2 || len(got.Changes) != 1 {
		t.Fatalf("%+v %v", got, err)
	}
	for _, invalid := range []string{
		strings.Repeat(" ", 1<<20) + raw,
		strings.Replace(raw, "aaaa", "xyz", 1),
		strings.Replace(raw, "replace", "create", 1),
		strings.Replace(raw, "Rename", " ", 1),
		strings.Replace(raw, `"op":`, `"extra":1,"op":`, 1),
		strings.Replace(raw, `"kind":`, `"extra":1,"kind":`, 1),
		strings.Replace(raw, "duration_ms", "bad", 1),
	} {
		if _, err = automations.ParseChangeArtifact([]byte(invalid)); err == nil {
			t.Fatal("accepted malformed proposal")
		}
	}
}
