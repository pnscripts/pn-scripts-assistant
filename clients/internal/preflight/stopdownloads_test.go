package preflight

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

// Setup that is closed cuts its own download short and leaves nothing of it;
// the next one, after that, goes through.
func TestAClosedSetupCutsItsDownloadShort(t *testing.T) {
	begun := make(chan struct{})
	var fast atomic.Bool

	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if fast.Load() {
			io.WriteString(w, "whole")

			return
		}

		for i := 0; ; i++ {
			if _, err := w.Write(make([]byte, 64<<10)); err != nil {
				return
			}

			w.(http.Flusher).Flush()

			if i == 3 {
				close(begun)
			}

			select {
			case <-r.Context().Done():
				return
			case <-time.After(10 * time.Millisecond):
			}
		}
	}))
	defer ts.Close()

	dir := t.TempDir()
	to := filepath.Join(dir, "archive")
	ended := make(chan error, 1)

	go func() { ended <- downloadVia(ts.Client(), ts.URL, to, expect{most: 1 << 30}, io.Discard) }()

	<-begun

	again := StopDownloads()

	select {
	case err := <-ended:
		if !errors.Is(err, ErrPaused) {
			t.Errorf("it ended with %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the download goes on")
	}

	if left, _ := os.ReadDir(dir); len(left) > 0 {
		t.Errorf("it left %v", left)
	}

	again()

	fast.Store(true)

	if err := downloadVia(ts.Client(), ts.URL, to, expect{most: 1 << 30}, io.Discard); err != nil {
		t.Errorf("the next one: %v", err)
	}
}
