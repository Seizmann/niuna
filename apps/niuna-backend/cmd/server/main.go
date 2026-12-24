// Command server is the RexiO Niuna backend entry point.
//
// Roadmap step 1 skeleton: it serves only a health-check endpoint so CI,
// the Docker image, and deployment plumbing have something real to verify.
// The webhook receiver, review engine, and API arrive in later roadmap
// steps (see REQUIREMENT.md section 10).
package main

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"time"
)

func port() string {
	if p := os.Getenv("PORT"); p != "" {
		return p
	}
	return "8080"
}

func healthHandler(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(map[string]string{
		"service": "niuna-backend",
		"status":  "ok",
	})
}

func newMux() *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", healthHandler)
	return mux
}

// runHealthcheck probes the running server; used by the Docker HEALTHCHECK.
func runHealthcheck() int {
	client := &http.Client{Timeout: 5 * time.Second}
	resp, err := client.Get("http://127.0.0.1:" + port() + "/healthz")
	if err != nil {
		fmt.Fprintln(os.Stderr, "healthcheck failed:", err)
		return 1
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		fmt.Fprintln(os.Stderr, "healthcheck failed: status", resp.Status)
		return 1
	}
	return 0
}

func main() {
	if len(os.Args) > 1 && os.Args[1] == "healthcheck" {
		os.Exit(runHealthcheck())
	}

	server := &http.Server{
		Addr:              ":" + port(),
		Handler:           newMux(),
		ReadHeaderTimeout: 10 * time.Second,
	}
	log.Printf("niuna-backend listening on :%s", port())
	log.Fatal(server.ListenAndServe())
}
