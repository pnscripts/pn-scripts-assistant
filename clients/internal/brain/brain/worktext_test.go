package brain

import (
	"context"
	"testing"
)

// The words of a pasted text are not a request: "after that" in it started an
// automatic task, and "the game" was answered with where projects are switched
// on, before the model had seen "make this friendlier".
func TestThePastedTextIsNotARequestOfItsOwn(t *testing.T) {
	b := quietBrain(t)

	conv, err := b.DB.NewConversation("t")
	if err != nil {
		t.Fatal(err)
	}

	for _, off := range []bool{false, true} {
		b.Agent.Registry.Hide(off, "confirm_hire", "start_project")

		for _, said := range []string{
			"Make this friendlier: I finished the report, and after that I sent it to Bob so that he can read it",
			"Make this shorter: the game is on Friday and we need all of you there",
			"Направи това по-мило: завърших отчета и после го изпратих на Борис, така че всичко е готово",
		} {
			if request, forced, worth := b.worthPlanning(ChatRequest{Message: said}); worth {
				t.Errorf("%q started a task: %q (%v)", said, request, forced)
			}

			if reply, pending, handled := b.handleOrganising(context.Background(), conv, said); handled || len(pending) != 0 {
				t.Errorf("%q was answered %q", said, reply)
			}
		}
	}

	// What was asked for as a job is one, a text in it or not.
	for _, said := range []string{
		"Go through every file in my Documents folder and then tell me which are old",
		"As a task: make this friendlier: I finished the report",
	} {
		if _, _, worth := b.worthPlanning(ChatRequest{Message: said}); !worth {
			t.Errorf("%q is no longer a job", said)
		}
	}
}
