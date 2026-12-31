package http

import (
	"os"
	"testing"
)

const setupSchemaFile = "../../website/public/setup.schema.json"

// UPDATE_SCHEMA=1 go test ./internal/http -run TestSetupSchemaIsCurrent
func TestSetupSchemaIsCurrent(t *testing.T) {
	want, err := SetupSchema()
	if err != nil {
		t.Fatal(err)
	}
	if os.Getenv("UPDATE_SCHEMA") != "" {
		if err := os.WriteFile(setupSchemaFile, want, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	have, err := os.ReadFile(setupSchemaFile)
	if err != nil || string(have) != string(want) {
		t.Fatalf("%s is not current (%v), run this test with UPDATE_SCHEMA=1", setupSchemaFile, err)
	}
}
