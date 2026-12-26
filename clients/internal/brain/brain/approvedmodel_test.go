package brain

import (
	"testing"

	"pn-scripts-assistant/internal/brain/orchestrator"
	"pn-scripts-assistant/internal/brain/store"
	"pn-scripts-assistant/internal/brain/tasks"
)

// The model a proposal names is what its approval allows to be downloaded,
// and one that has to be asked about first is not allowed by it.
func TestTheApprovalOfAProjectNamesItsModel(t *testing.T) {
	plan := orchestrator.ModelPlan{Name: "qwen2.5-coder:7b", Size: 4683087561, Licence: "Apache License (2.0): a", Auto: true}

	got, named := approvedModel(stackLines(orchestrator.Decision{Install: &plan}, "godot"))
	if !named || got.Subject != tasks.ModelApproved+plan.Name || got.Kind != store.EvidenceApproval || !got.OK {
		t.Errorf("the proposal's model is approved as %+v, %v", got, named)
	}

	// A proposal 2.0.5 made and that is approved now named it too.
	before := `Would install qwen2.5-coder:7b (4.4 GB, licence "Apache"): installed without asking, within your policy`
	if got, named := approvedModel([]string{before}); !named || got.Subject != tasks.ModelApproved+plan.Name {
		t.Errorf("the model of a proposal from 2.0.5 is approved as %+v, %v", got, named)
	}

	plan.Auto, plan.Ask = false, "it is larger than allowed"

	if got, named := approvedModel(stackLines(orchestrator.Decision{Install: &plan}, "godot")); named {
		t.Errorf("a model that is asked about first was approved: %+v", got)
	}

	if _, named := approvedModel(stackLines(orchestrator.Decision{Blocked: "nothing"}, "")); named {
		t.Error("a proposal with no model approved one")
	}
}
