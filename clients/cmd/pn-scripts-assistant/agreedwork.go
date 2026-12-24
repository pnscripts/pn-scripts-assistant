package main

import (
	"context"
	"errors"
	"log/slog"

	"pn-scripts-assistant/internal/brain/brain"
	"pn-scripts-assistant/internal/brain/config"
	"pn-scripts-assistant/internal/brain/models"
	"pn-scripts-assistant/internal/brain/paths"
	"pn-scripts-assistant/internal/brain/progress"
	"pn-scripts-assistant/internal/brain/terms"
)

/*
 * What a start of the program does of its own accord, beside the brain's own
 * background work: all of it given to brain.WhenAgreed, so none of it runs
 * before the terms of use are accepted.
 *
 * Until 2.0.3 the two starts did these themselves, straight away: a model
 * wrote the greeting, lessons were embedded and a missing model was fetched
 * for somebody still reading the agreement (review of 2.0.2, F22).
 */

// readyBeforeAsked reads in whatever job classification setup downloaded that
// this brain has not read yet, looks at the machine, and puts the greeting
// and the introduction into the brain's own words before anybody asks.
func readyBeforeAsked(b *brain.Brain) func(context.Context) {
	return func(context.Context) {
		b.ImportDownloaded()
		b.WarmWorld()
		b.WarmGreeting()
		b.WarmIntroduction()
	}
}

/*
 * finishPromoting finishes anything the last run validated but never promoted.
 *
 * A lesson goes validated, then promoted, and a scan killed between the
 * two leaves it stranded: checked against reality, waiting for a step that
 * nothing was ever going to run again. Four were found sitting from
 * yesterday's interrupted scans, and nothing but a command nobody knows
 * about would have moved them.
 *
 * In the background, because promoting means embedding and embedding is the
 * slow thing on this machine: a start that waits for it is a start that looks
 * broken.
 */
func finishPromoting(b *brain.Brain, logger *slog.Logger) func(context.Context) {
	return func(ctx context.Context) {
		if b.Learner == nil {
			return
		}

		go func() {
			promoted, duplicates, err := b.Learner.PromoteValidated(ctx, 200)
			if err != nil {
				logger.Warn("could not finish promoting what the last run validated", "error", err)

				return
			}

			if promoted > 0 || duplicates > 0 {
				logger.Info("finished what the last run left validated",
					"promoted", promoted, "already known", duplicates)
			}
		}()
	}
}

/*
 * makeSureOfTheModels makes sure there is something to run on, at every start
 * rather than only the first. On a machine that has never had this before
 * there is nothing installed at all; on one that has, a model may have been
 * deleted since, and a brain whose embedding model has gone remembers nothing
 * while carrying on as though it does.
 *
 * In the background, so the window opens straight away and the download
 * reports itself on the progress line rather than behind a blank screen.
 */
func makeSureOfTheModels(b *brain.Brain, cfg config.Config, logger *slog.Logger) func(context.Context) {
	return func(ctx context.Context) {
		go func() {
			client := models.New(cfg.OllamaURL)

			// Fetched only within its owner's policy for installing models: see
			// orchestrator.Policy and ADR 0005.
			// The memory's model as the brain settled it: the one that made the
			// memory, which is not always the one the settings file names.
			chosen, err := models.EnsureAllowed(ctx, client, cfg.OllamaModel, b.Settings().EmbedModel,
				b.MayInstallModel(ctx), func(note string) { progress.Set("model", note) })

			progress.Done()

			if err != nil {
				logger.Warn("could not make sure of the models", "error", err)

				return
			}

			if chosen != cfg.OllamaModel {
				logger.Info("using the model that is installed", "model", chosen)
				b.UseModel(chosen)
			}
		}()
	}
}

// errNotAgreed is what a command that learns answers before the terms are
// accepted: the window's refusal, for a terminal.
var errNotAgreed = errors.New("the terms of use have not been accepted yet.\n" +
	"  Open the assistant and accept them first; then run this again")

// agreedFirst refuses a command that reads somebody's files or makes a model
// work for them until the terms are accepted for the brain in root.
func agreedFirst(root string) error {
	if !terms.Accepted(root) {
		return errNotAgreed
	}

	return nil
}

// agreedAnywhere is agreedFirst for a command that opens no brain: the terms
// are those accepted for the one this account uses. Where there is none yet,
// nobody has accepted anything, and none is made to find out.
func agreedAnywhere() error {
	root, err := paths.Find()

	var (
		away  *paths.AwayError
		asked *paths.AskError
	)

	if errors.As(err, &away) || errors.As(err, &asked) {
		return err
	}

	if err != nil {
		return errNotAgreed
	}

	return agreedFirst(root.Path)
}
