// Command pn-scripts-assistant-doctor reports what PN Scripts Assistant needs from this machine and can
// install the missing pieces from a terminal.
//
// The desktop app does the same job in a window, sharing the same preflight
// package. This exists for headless machines, for servers, and for diagnosing
// a setup where the window itself will not open.
package main

import (
	"bufio"
	"flag"
	"fmt"
	"os"
	"strings"

	"pn-scripts-assistant/internal/brain/config"
	"pn-scripts-assistant/internal/brain/paths"
	"pn-scripts-assistant/internal/brain/release"
	"pn-scripts-assistant/internal/preflight"
)

const (
	green  = "\033[32m"
	yellow = "\033[33m"
	red    = "\033[31m"
	dim    = "\033[2m"
	bold   = "\033[1m"
	reset  = "\033[0m"
)

func colourFor(r preflight.Result) string {
	switch {
	case r.Satisfied():
		return green
	case r.Requirement.Optional:
		return yellow
	default:
		return red
	}
}

func markFor(r preflight.Result) string {
	switch {
	case r.Satisfied():
		return "✓"
	case r.Requirement.Optional:
		return "!"
	default:
		return "✗"
	}
}

// reportMachine states what the machine can actually do, because the honest
// answer to "which model should I use?" depends entirely on it.
func reportMachine() {
	hw := preflight.DetectHardware()
	gpu := "no discrete GPU"

	if hw.HasGPU {
		gpu = "GPU: " + hw.GPUName
	}

	fmt.Printf("  %s%s%s\n", dim, machineLine(hw, gpu), reset)

	choice := preflight.RecommendModel(hw)

	if preflight.CanRunLocalModels(hw) {
		fmt.Printf("  %ssuggested local model: %s (%s), %s%s\n\n",
			dim, choice.Model, choice.SizeNote, choice.SpeedNote, reset)

		return
	}

	fmt.Printf("  %stoo little memory for a local model to be pleasant; an API key is the better route%s\n\n", yellow, reset)
}

func report(results []preflight.Result) (blocking, fixable int) {
	fmt.Printf("\n%sPN Scripts Assistant: system check%s\n\n", bold, reset)
	reportMachine()

	for _, r := range results {
		fmt.Printf("  %s%s%s  %-22s %s%s%s\n",
			colourFor(r), markFor(r), reset,
			r.Requirement.Name,
			dim, preflight.Describe(r.State, r.Detail), reset,
		)

		if r.Satisfied() {
			continue
		}

		fmt.Printf("     %s%s%s\n", dim, r.Requirement.Consequence, reset)

		if !r.Requirement.Installable() && r.Requirement.ManualHint != "" {
			fmt.Printf("     %s→ %s%s\n", yellow, r.Requirement.ManualHint, reset)
		}

		if r.Blocking() {
			blocking++
		}

		if r.Requirement.Installable() {
			fixable++
		}
	}

	return blocking, fixable
}

func confirm(prompt string) bool {
	fmt.Printf("\n%s [y/N]: ", prompt)

	answer, err := bufio.NewReader(os.Stdin).ReadString('\n')
	if err != nil {
		return false
	}

	answer = strings.ToLower(strings.TrimSpace(answer))

	return answer == "y" || answer == "yes"
}

func main() {
	autoInstall := flag.Bool("install", false, "Install what is missing, asking first")
	assumeYes := flag.Bool("yes", false, "With --install, don't ask")
	quiet := flag.Bool("quiet", false, "Print nothing when everything is fine")
	version := flag.Bool("version", false, "Say which version this is, and nothing else")
	flag.Parse()

	// Which copy this is, the first thing asked when something went wrong.
	// Answered before anything is checked, so it works on any machine.
	if *version {
		fmt.Println(release.Full("PN Scripts Assistant doctor"))

		return
	}

	away := sayWhichBrainThisIs()

	results := preflight.Check()

	if preflight.BlockingCount(results) == 0 && *quiet && !*autoInstall {
		return
	}

	blocking, fixable := report(results)

	if away != "" {
		fmt.Printf("\n  %s%s%s\n", yellow, away, reset)
	}

	if blocking == 0 {
		fmt.Printf("\n%s✓ Ready.%s\n\n", green, reset)
	} else {
		fmt.Printf("\n%s%d requirement(s) must be met before PN Scripts Assistant can run.%s\n", red, blocking, reset)
	}

	if !*autoInstall {
		if fixable > 0 {
			fmt.Printf("%sRun 'pn-scripts-assistant-doctor --install' to fix %d of them automatically.%s\n\n", dim, fixable, reset)
		}

		if blocking > 0 {
			os.Exit(1)
		}

		return
	}

	if fixable == 0 {
		fmt.Printf("%sNothing here can be installed automatically.%s\n\n", dim, reset)

		if blocking > 0 {
			os.Exit(1)
		}

		return
	}

	for _, r := range results {
		if r.Satisfied() || !r.Requirement.Installable() {
			continue
		}

		if !*assumeYes && !confirm(fmt.Sprintf("Install %s? (%s)", r.Requirement.Name, r.Requirement.Why)) {
			fmt.Printf("%s  skipped%s\n", dim, reset)

			continue
		}

		fmt.Printf("\n%s→ %s%s\n", bold, r.Requirement.Name, reset)

		if err := preflight.Install(r.Requirement, os.Stdout); err != nil {
			fmt.Printf("%s  failed: %v%s\n", red, err, reset)
		}
	}

	// Re-check rather than trusting exit codes: apt can succeed while leaving
	// the requirement still unmet, and reporting success on that would be a lie.
	fmt.Printf("\n%sRe-checking…%s\n", dim, reset)

	if blockingAfter, _ := report(preflight.Check()); blockingAfter > 0 {
		fmt.Printf("\n%s%d still unmet.%s\n\n", red, blockingAfter, reset)
		os.Exit(1)
	}

	fmt.Printf("\n%s✓ Ready.%s\n\n", green, reset)
}

/*
 * sayWhichBrainThisIs tells the checks which model the brain on this
 * computer remembers with, and returns what there is to tell the person.
 */
func sayWhichBrainThisIs() string {
	return sayWhichBrain(paths.Find, paths.LastKnown)
}

/*
 * sayWhichBrain is sayWhichBrainThisIs with the two questions it asks of
 * the computer handed in.
 *
 * A brain that is here: the model its settings name (for a brain from
 * before 1.6 that names none, the model of then), read without changing
 * the file. No brain was ever here: nothing is said, and the checks ask
 * for the model of a new one. A brain that was here and is away (its
 * drive is not connected): nothing says which model its memory was made
 * by, so any model for memory that is installed counts, and the person is
 * told why.
 */
func sayWhichBrain(find func() (paths.Root, error), lastKnown func() (string, bool)) string {
	root, err := find()
	if err != nil {
		if was, ok := lastKnown(); ok {
			preflight.RememberWithAny()

			return "The assistant's data was last at " + was + " and is not there now (a drive that is not connected?). " +
				"Which model its memory was made with cannot be read, so any installed model for memory is counted."
		}

		return ""
	}

	// And the Ollama they name, which may be on another computer.
	preflight.AskOllamaAt(config.OllamaNamed(root.Path))

	model, err := config.MemoryModelNamed(root.Path)
	if err != nil {
		return ""
	}

	preflight.RememberWith(model)

	return ""
}

// machineLine is the computer in one line. Memory the system did not report
// is said so and never shown as 0.
func machineLine(hw preflight.Hardware, gpu string) string {
	memory := fmt.Sprintf("%dGB RAM", hw.RAMGB)
	if hw.RAMUnread {
		memory = "memory could not be read"
	}

	return fmt.Sprintf("%d cores  ·  %s  ·  %s", hw.CPUCores, memory, gpu)
}
