package voiceprint

import (
	"os"
	"path/filepath"
	"testing"
)

// The voiceprint is not saved at the place a brain left: that would make
// the brain's folder again there (see inroot).
func TestTheVoiceprintIsNotSavedWhereTheBrainWas(t *testing.T) {
	here := t.TempDir()

	if err := save(here, &Known{Print: make([]float32, Dimensions), Samples: 1}); err != nil {
		t.Fatalf("not saved in a brain that is there: %v", err)
	}

	left := filepath.Join(t.TempDir(), "Brain")

	if err := save(left, &Known{Print: make([]float32, Dimensions), Samples: 1}); err == nil {
		t.Error("said it was saved where the brain is not")
	}

	if _, err := os.Stat(left); err == nil {
		t.Error("the place the brain left was made again")
	}
}
