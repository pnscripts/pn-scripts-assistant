package modeldefaults

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

/*
 * Every model the table names has its size in bytes, and the words beside it
 * say the same number: what the first screen says a download costs is what it
 * costs.
 */
func TestTheTablesWordsAreTheBytesOfTheModels(t *testing.T) {
	said := func(bytes int64) string {
		return strings.TrimSuffix(fmt.Sprintf("%.1f", float64(bytes)/1e9), ".0") + "GB"
	}

	for _, row := range table {
		for _, m := range []struct{ name, size string }{{row.Chat, row.ChatSize}, {row.Embedder, row.EmbedderSize}} {
			bytes := DownloadBytes(m.name)

			if bytes == 0 {
				t.Errorf("%s, chosen for the class %s, has no size", m.name, row.Class)

				continue
			}

			if got := strings.TrimPrefix(m.size, "~"); got != said(bytes) {
				t.Errorf("%s: the table says %s and it is %d bytes (%s)", m.name, m.size, bytes, said(bytes))
			}
		}
	}

	if DownloadBytes("bge-m3:latest") != DownloadBytes("bge-m3") || DownloadBytes("nobody/knows:1b") != 0 {
		t.Error("a model is not found by its name, or an unknown one has a size")
	}
}

/*
 * The registry's own numbers, asked for real (ollama-pin.yml): a model
 * published again under the same name changes what a download costs, and this
 * is what notices.
 */
func TestTheRegistryStillSaysTheseSizes(t *testing.T) {
	if os.Getenv("PN_SCRIPTS_ASSISTANT_LIVE_INSTALL") == "" {
		t.Skip("asks the registry; set PN_SCRIPTS_ASSISTANT_LIVE_INSTALL=1")
	}

	for _, name := range Priced() {
		model, tag, tagged := strings.Cut(name, ":")
		if !tagged {
			tag = "latest"
		}

		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet,
			"https://registry.ollama.ai/v2/library/"+model+"/manifests/"+tag, nil)

		res, err := http.DefaultClient.Do(req)
		if err != nil {
			cancel()
			t.Fatal(err)
		}

		var manifest struct {
			Config struct{ Size int64 }
			Layers []struct {
				Digest string
				Size   int64
			}
		}

		err = json.NewDecoder(res.Body).Decode(&manifest)
		res.Body.Close()
		cancel()

		if err != nil || res.StatusCode != http.StatusOK {
			t.Fatalf("%s: %d, %v", name, res.StatusCode, err)
		}

		total, largest, digest := manifest.Config.Size, int64(0), ""

		for _, l := range manifest.Layers {
			total += l.Size

			if l.Size > largest {
				largest, digest = l.Size, l.Digest
			}
		}

		if digest != "sha256:"+WeightsOf(name) {
			t.Errorf("%s: its large file is %s in the registry and %s here", name, digest, WeightsOf(name))
		}

		if total != DownloadBytes(name) {
			t.Errorf("%s is %d bytes in the registry and %d here", name, total, DownloadBytes(name))
		}
	}
}
