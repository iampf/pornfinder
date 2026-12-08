// Command web: Go SSR for the video-aggregator front + admin + internal API.
package main

import (
	"fmt"
	"log"
	"net/http"
	"os"
	"strconv"
	"time"

	"va/web/internal/app"
	"va/web/internal/cache"
	"va/web/internal/db"
	"va/web/internal/store"
)

func envOr(k, d string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return d
}

func envInt(k string, def int) int {
	if v := os.Getenv(k); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			return n
		}
	}
	return def
}

func main() {
	if len(os.Args) > 1 && os.Args[1] == "--health" {
		fmt.Println("web ok")
		return
	}

	d, err := db.Open(envOr("DB_PATH", "/data/app.db"))
	if err != nil {
		log.Fatalf("db open: %v", err)
	}
	st := store.New(d)
	if err := st.Migrate(); err != nil {
		log.Fatalf("migrate: %v", err)
	}

	ttl := cache.New(time.Duration(envInt("CACHE_TTL_SEC", 600))*time.Second, envInt("CACHE_MAX", 5000))
	cfg := app.Config{
		Domain:    envOr("DOMAIN", "pornfinder.ddns.net"),
		AdminUser: envOr("ADMIN_USER", "admin"),
		AdminPass: os.Getenv("ADMIN_PASS"),
		APIKey:    os.Getenv("API_KEY"),
		GAID:      os.Getenv("GA_MEASUREMENT_ID"),
	}
	r := app.New(st, ttl, cfg).Router()
	addr := envOr("ADDR", ":8080")
	log.Println("web listening on", addr)
	if err := http.ListenAndServe(addr, r); err != nil {
		log.Fatal(err)
	}
}
