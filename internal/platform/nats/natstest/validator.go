package natstest

import (
	"testing"

	contractsv1 "github.com/mholtzscher/hearth/sdk/contracts/v1"
)

// Validator compiles the embedded v1 contract schemas for tests that encode or
// decode protocol payloads.
func Validator(t *testing.T) *contractsv1.Validator {
	t.Helper()
	validator, err := contractsv1.Compile()
	if err != nil {
		t.Fatal(err)
	}
	return validator
}
