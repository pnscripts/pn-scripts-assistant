package tools

import "testing"

/*
 * What git is told to do stands behind its own options, and what stash is told
 * behind stash and its options (review pass 5 of 2.0.3).
 */
func TestAGitCommandBehindItsOptionsIsKnown(t *testing.T) {
	for _, argv := range [][]string{
		{"git", "stash", "drop"}, {"git", "stash", "clear"}, {"git", "stash", "-q", "drop"}, {"git", "stash", "drop", "stash@{1}"}, {"git", "-C", "x", "stash", "drop"}, {"git", "-c", "a.b=c", "stash", "clear"},
		{"git", "--no-pager", "stash", "drop"}, {"git", "--git-dir", "x/.git", "stash", "drop"}, {"git", "--git-dir=x/.git", "stash", "drop"},
		{"git", "--git-dir", "x/.git", "--work-tree", "x", "clean", "-fdx"}, {"git", "--git-dir=x/.git", "clean", "-fd"}, {"git", "--work-tree", "x", "reset", "--hard"}, {"git", "--namespace", "n", "push", "--force"},
		{"git", "--git-dir", "x", "branch", "-D", "y"}, {"git", "--git-dir", "x", "checkout", "--", "."}, {"git", "--work-tree", "x", "restore", "."}, {"git", "--git-dir", "x", "filter-branch"},
		{"bash", "-c", "git -C x stash drop"}, {"cmd", "/c", "git --git-dir x clean -fdx"}, {"bash", "-c", `git -C "my dir" stash drop`}, {"bash", "-c", `git --git-dir "my dir/.git" clean -fdx`},
	} {
		deletes(t, argv...)
	}

	for _, argv := range [][]string{
		{"git", "stash"}, {"git", "stash", "push", "-m", "drop"}, {"git", "-C", "x", "stash", "list"}, {"git", "--git-dir", "x", "status"}, {"git", "--git-dir", "clean", "log"}, {"git", "stash", "show", "-p"},
		{"git", "--git-dir=x/.git", "--work-tree=x", "clean", "-n"},
	} {
		if destructive, goal, _, consent, _ := questions(argv); destructive+goal+consent != "" {
			t.Errorf("%q: asked about: %q, %q, %q", argv, destructive, goal, consent)
		}
	}
}

// In a goal such a command stays inside or is asked about, also where the
// folder is written on to the option.
func TestAGoalAsksWhereGitIsToldToWork(t *testing.T) {
	for _, line := range []string{
		"git --git-dir /other/.git --work-tree /other clean -fdx", "git --work-tree=/other clean -fdx", "git --git-dir=/other/.git stash drop", "git -C ../other stash drop",
		"git -c core.worktree=/other clean -fdx", `git --work-tree="/other dir" reset --hard`, "git --work-tree=.. clean -fd", "git --work-tree=$D clean -fd", "cd build && git --work-tree=../.. clean -fd",
	} {
		if why := goalAsks("bash", "-c", line); why != AskDeleting {
			t.Errorf("%s: %q, want %q", line, why, AskDeleting)
		}
	}

	for _, line := range []string{
		"git stash drop", "git -C sub stash drop", "git --git-dir=.git --work-tree=. clean -fdx", "git --git-dir /goal/.git --work-tree /goal clean -fdx", `git --work-tree="/goal/my dir" clean -fd`,
		"git -c core.worktree=/goal/x clean -fdx",
	} {
		if why := goalAsks("bash", "-c", line); why != "" {
			t.Errorf("%s: asked about: %q", line, why)
		}
	}
}
