package tools

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

// A question with no path searches the learned documents; neither, or no
// index, says what to give instead.
func TestReadDocumentWithoutAPathSearchesTheLearnedDocuments(t *testing.T) {
	var asked string

	tool := ReadDocument{Learned: func(_ context.Context, q string) (string, error) {
		asked = q

		return "Passages of the learned documents", nil
	}}

	out, err := tool.Execute(context.Background(), json.RawMessage(`{"question":"  Колко е депозитът? "}`))
	if err != nil || out != "Passages of the learned documents" || asked != "Колко е депозитът?" {
		t.Fatalf("%q %v asked %q", out, err, asked)
	}

	if _, err := tool.Execute(context.Background(), json.RawMessage(`{}`)); err == nil ||
		!strings.Contains(err.Error(), "question to search the learned documents") {
		t.Errorf("%v", err)
	}

	if _, err := (ReadDocument{}).Execute(context.Background(), json.RawMessage(`{"question":"депозит"}`)); err == nil ||
		!strings.Contains(err.Error(), "no learned documents") {
		t.Errorf("%v", err)
	}

	if got := tool.SummarizeIn(json.RawMessage(`{"question":"депозит"}`), "bg"); got != "Търсене в научените документи: депозит" {
		t.Errorf("%q", got)
	}

	var schema struct {
		Required []string `json:"required"`
	}

	_ = json.Unmarshal(tool.Parameters(), &schema)

	if len(schema.Required) != 0 {
		t.Errorf("path is still required: %v", schema.Required)
	}
}
