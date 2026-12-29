// The hub's file server (ADR-009): it answers GET /fleet.json with the file it read when it started, and /healthz. Nothing else.
package main

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"os"
	"time"
)

func handler(file []byte) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	mux.HandleFunc("GET /fleet.json", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(file) //nolint:gosec // JSON from the hub, never HTML; an error means that the caller has gone.
	})
	return mux
}

func load(path string) ([]byte, error) {
	b, err := os.ReadFile(path) //nolint:gosec // the path is this program's only argument, set in its Deployment.
	if err != nil {
		return nil, err
	}
	if !json.Valid(b) {
		return nil, errors.New(path + " is not JSON")
	}
	return b, nil
}

func main() {
	if len(os.Args) != 2 {
		log.Fatal("usage: fleet-server <file>")
	}
	file, err := load(os.Args[1])
	if err != nil {
		log.Fatal(err)
	}
	s := &http.Server{
		Addr: ":8080", Handler: handler(file), MaxHeaderBytes: 8 << 10,
		ReadTimeout: 5 * time.Second, WriteTimeout: 10 * time.Second, IdleTimeout: 60 * time.Second,
	}
	log.Fatal(s.ListenAndServe())
}
