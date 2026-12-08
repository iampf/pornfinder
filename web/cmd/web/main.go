// Command web: Go SSR video-aggregator front+admin. Full router/DB/SEO in stage 2.
package main

import (
	"fmt"
	"net/http"
	"os"
)

func main() {
	addr := os.Getenv("ADDR")
	if addr == "" {
		addr = ":8080"
	}

	// health endpoint (compose healthcheck: `web --health`)
	if len(os.Args) > 1 && os.Args[1] == "--health" {
		fmt.Println("web health OK")
		return
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		fmt.Fprint(w, "video-aggregator web (stage-2 stub) OK\n")
	})
	mux.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		fmt.Fprint(w, "ok")
	})

	fmt.Println("listening on", addr)
	_ = http.ListenAndServe(addr, mux)
}
