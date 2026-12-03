package preflight

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

/*
 * The pinned Ollama carries the fixes for graphics built into the processor.
 *
 * Ollama 0.40.17 (release notes, read 2026-12-03) made Vulkan map models into
 * memory on integrated GPUs, which ended "Failed to allocate pinned memory"
 * when a model loaded on a shared-memory GPU, and stopped partially offloaded
 * models failing to allocate their KV cache on Windows integrated GPUs. Those
 * are ordinary laptops, the machines this program is most often run on, so
 * the pin may not fall back behind that release.
 */
func TestTheOllamaPinCarriesTheIntegratedGPUFixes(t *testing.T) {
	const fixedIn = "0.40.17"

	if IsNewer(fixedIn, pinnedNumber()) {
		t.Errorf("setup installs Ollama %s, older than %s, which fixed loading models on integrated GPUs",
			pinnedNumber(), fixedIn)
	}
}

/*
 * Every page that tells a person which Ollama setup installs names the one it
 * really installs, in English and in Bulgarian.
 *
 * The known limits said 0.40.11 by hand, with nothing tying the sentence to
 * the constant: a raised pin would have left the guide telling people about
 * a release they no longer get.
 */
func TestThePagesNameTheOllamaSetupInstalls(t *testing.T) {
	root := filepath.Join("..", "..", "..")

	for _, page := range []struct{ path, says string }{
		{filepath.Join("docs", "guide", "known-limits.md"), "Setup installs Ollama " + pinnedNumber() + ","},
		{filepath.Join("docs", "guide", "known-limits.bg.md"), "Настройката инсталира Ollama " + pinnedNumber() + ","},
		{"THIRD-PARTY-NOTICES.md", "setup installs release " + OllamaVersion + ","},
	} {
		raw, err := os.ReadFile(filepath.Join(root, page.path))
		if err != nil {
			t.Fatal(err)
		}

		// Lines are wrapped in the guide; one space stands for any run of them.
		text := strings.Join(strings.Fields(string(raw)), " ")

		if !strings.Contains(text, page.says) {
			t.Errorf("%s does not say %q", page.path, page.says)
		}
	}
}
