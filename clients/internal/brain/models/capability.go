package models

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"

	"pn-scripts-assistant/internal/brain/machine"
	"pn-scripts-assistant/internal/modeldefaults"
)

/*
 * What this machine can actually run.
 *
 * The models worth choosing are completely different on a laptop with four
 * cores and on a workstation with a graphics card, and until now the choice was
 * written for the first of those because that is what it was developed on. A
 * seven-billion-parameter model is the sensible ceiling here and an obviously
 * poor one on a machine that could hold ten times that in video memory.
 *
 * So the machine is asked rather than assumed. Ollama already knows the answer
 * and reports it per loaded model as size_vram: how much of that model it put
 * on the graphics card. Zero across the board means everything is running on
 * the processor, whatever hardware is nominally present — which is the fact
 * that matters, and is more honest than looking for a card and hoping the
 * drivers work.
 */

// Power is what the machine can be asked to do.
type Power struct {
	// Accelerated is true when Ollama is actually putting models on a graphics
	// card, rather than merely having one.
	Accelerated bool

	// VRAMBytes is how much it put there, across everything loaded. A lower
	// bound on the card rather than its size, and the useful number: it is what
	// has been demonstrated to work.
	VRAMBytes int64

	// Cores and RAMBytes describe the processor side, which is what carries
	// everything when there is no acceleration.
	// RAMBytes is 0 when the system did not say how much there is: see
	// MemoryUnread.
	Cores    int
	RAMBytes uint64
}

// MemoryUnread is whether the memory could not be read. Its own state, and
// never a number: "0 GB" on a screen reads as a fault of the computer.
func (p Power) MemoryUnread() bool { return p.RAMBytes == 0 }

/*
 * Tier is the size of model this machine should be running.
 *
 * Named rather than numeric so that the reason survives: what matters is not
 * "level 2" but that the thing has a graphics card with room on it.
 */
type Tier string

const (
	// Modest is a processor and nothing else. Every answer costs real seconds,
	// so the smallest model that can do the job is the right one.
	Modest Tier = "modest"

	// Capable is a real graphics card, where a larger model costs memory rather
	// than minutes and is simply better.
	Capable Tier = "capable"

	// Generous is a card big enough that the largest models worth running fit
	// on it with room to spare.
	Generous Tier = "generous"
)

// WhatItCanRun asks the machine what it is capable of.
func WhatItCanRun(ctx context.Context, c *Client) Power {
	load := machine.Current()

	power := Power{Cores: load.Cores, RAMBytes: load.MemoryTotalBytes}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.BaseURL+"/api/ps", nil)
	if err != nil {
		return power
	}

	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return power
	}

	defer res.Body.Close()

	var out struct {
		Models []struct {
			SizeVRAM int64 `json:"size_vram"`
		} `json:"models"`
	}

	if err := json.NewDecoder(res.Body).Decode(&out); err != nil {
		return power
	}

	for _, m := range out.Models {
		power.VRAMBytes += m.SizeVRAM
	}

	power.Accelerated = power.VRAMBytes > 0

	return power
}

/*
 * Tier decides which models this machine should be offered.
 *
 * Deliberately conservative about claiming acceleration. Nothing loaded means
 * nothing measured, and guessing "capable" on a machine that turns out to be a
 * laptop produces an assistant that takes four minutes to say good morning —
 * which is a far worse first impression than a small model on a fast machine.
 */
func (p Power) Tier() Tier {
	const gb = 1 << 30

	switch {
	case p.Accelerated && p.VRAMBytes >= 16*gb:
		return Generous
	case p.Accelerated:
		return Capable
	default:
		return Modest
	}
}

/*
 * Class is this machine in the terms of the one table of default models
 * (package modeldefaults): by its memory, and by whether a graphics card
 * was seen running a model. Memory is counted the way setup counts it,
 * in whole gigabytes rounded down, so setup and the running program put
 * one computer in one class.
 */
func (p Power) Class() modeldefaults.Class {
	return modeldefaults.ClassOf(int(p.RAMBytes>>30), p.Accelerated)
}

/*
 * WorkOrder is the order this machine prefers the models that use tools in.
 *
 * tierOrder is the order of its tier (llm.ForMachine). Without a graphics
 * card the table's model for this much memory leads it, so the program
 * answers with the model setup installed and the Settings page recommends
 * that one too. With a card, or with memory that could not be read, the
 * tier's order stands and the table's model is the last of it, picked when nothing the tier prefers is here: no
 * computer with a card was measured for 1.6 (docs/decisions/0012).
 */
func (p Power) WorkOrder(tierOrder []string) []string {
	table := modeldefaults.For(p.Class()).Chat
	if p.MemoryUnread() {
		table = modeldefaults.Unknown().Chat
	}

	order := make([]string, 0, len(tierOrder)+1)
	seen := map[string]bool{}

	add := func(name string) {
		if name != "" && !seen[name] {
			seen[name] = true
			order = append(order, name)
		}
	}

	// Led only where the memory was read: a computer whose memory is not
	// known (machine.Current could not read it) keeps its tier's order.
	if !p.Accelerated && !p.MemoryUnread() {
		add(table)
	}

	for _, name := range tierOrder {
		add(name)
	}

	add(table)

	return order
}

// Describe says what was found, for a log or a settings page.
func (p Power) Describe() string {
	if p.MemoryUnread() {
		if !p.Accelerated {
			return fmt.Sprintf("%d cores, memory could not be read, no graphics acceleration", p.Cores)
		}

		return fmt.Sprintf("%d cores, memory could not be read, %.0fGB on the graphics card",
			p.Cores, float64(p.VRAMBytes)/(1<<30))
	}

	if !p.Accelerated {
		return fmt.Sprintf("%d cores, %.0fGB memory, no graphics acceleration",
			p.Cores, float64(p.RAMBytes)/(1<<30))
	}

	return fmt.Sprintf("%d cores, %.0fGB memory, %.0fGB on the graphics card",
		p.Cores, float64(p.RAMBytes)/(1<<30), float64(p.VRAMBytes)/(1<<30))
}
