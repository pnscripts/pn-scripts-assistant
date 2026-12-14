// A stand-in for the ollama program, for tests: no model, no download.
//
//	ollama serve      answers /api/version and /api/tags on OLLAMA_HOST
//	ollama --version  says the version in STANDIN_VERSION, as Ollama does
//	ollama pull NAME  writes NAME to the note and ends
//
// STANDIN_MODELS names the models "serve" says are installed, separated by
// spaces (none by default).
//
// What it was started with is appended to the file named by STANDIN_NOTE,
// one "key=value" line at a time, so a test can read who it was, where it
// listened and what it was given. With STANDIN_RUNNER=1 "serve" also starts
// a second process, as Ollama starts a runner for a model, and notes its
// pid; with STANDIN_RUNNER=inherit that process also holds the server's
// output open.
package main

import (
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"time"
)

func note(line string) {
	path := os.Getenv("STANDIN_NOTE")
	if path == "" {
		return
	}

	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	defer f.Close()

	fmt.Fprintln(f, line)
}

func version() string {
	if v := os.Getenv("STANDIN_VERSION"); v != "" {
		return v
	}

	return "0.40.17"
}

func main() {
	if len(os.Args) < 2 {
		os.Exit(2)
	}

	switch os.Args[1] {
	case "--version", "-v":
		fmt.Println("Warning: could not connect to a running Ollama instance")
		fmt.Println("Warning: client version is " + version())

	case "runner":
		time.Sleep(10 * time.Minute)

	case "pull":
		note("pull=" + strings.Join(os.Args[2:], " "))
		fmt.Println("success")

	case "serve":
		host := os.Getenv("OLLAMA_HOST")
		if host == "" {
			host = "127.0.0.1:11434"
		}

		listener, err := net.Listen("tcp", host)
		if err != nil {
			fmt.Fprintln(os.Stderr, "Error: listen tcp "+host+": bind: address already in use")
			note("refused=" + host)
			os.Exit(1)
		}

		note(fmt.Sprintf("pid=%d", os.Getpid()))
		note("host=" + host)

		for _, kv := range os.Environ() {
			note("env=" + kv)
		}

		if how := os.Getenv("STANDIN_RUNNER"); how == "1" || how == "inherit" {
			runner := exec.Command(os.Args[0], "runner")

			// As Ollama's own runners do: what the runner prints goes
			// where the server's output goes.
			if how == "inherit" {
				runner.Stdout, runner.Stderr = os.Stdout, os.Stderr
			}

			if err := runner.Start(); err == nil {
				note(fmt.Sprintf("runner=%d", runner.Process.Pid))
			}
		}

		mux := http.NewServeMux()
		mux.HandleFunc("/api/version", func(w http.ResponseWriter, r *http.Request) {
			fmt.Fprintf(w, `{"version":%q}`, version())
		})
		mux.HandleFunc("/api/tags", func(w http.ResponseWriter, r *http.Request) {
			var models []string

			for _, name := range strings.Fields(os.Getenv("STANDIN_MODELS")) {
				models = append(models, fmt.Sprintf(`{"name":%q,"model":%q}`, name, name))
			}

			fmt.Fprintf(w, `{"models":[%s]}`, strings.Join(models, ","))
		})

		note("serving=1")

		_ = http.Serve(listener, mux)

	default:
		os.Exit(2)
	}
}
