// Command soundboard serves a web soundboard for practicing character voices.
// Each button holds a reference recording of one voice; record or upload it in the browser.
package main

import (
	"embed"
	"flag"
	"io/fs"
	"log"
	"net/http"
	"os"
	"time"
)

//go:embed web
var webFiles embed.FS

func main() {
	defaultAddr := envOr("SOUNDBOARD_ADDR", "localhost:8080")
	if port := os.Getenv("PORT"); port != "" && os.Getenv("SOUNDBOARD_ADDR") == "" {
		defaultAddr = ":" + port
	}
	addr := flag.String("addr", defaultAddr, "address to listen on (env SOUNDBOARD_ADDR)")
	dataDir := flag.String("data", envOr("SOUNDBOARD_DATA", "data"), "folder that holds board.json and the sounds (env SOUNDBOARD_DATA)")
	flag.Parse()

	store, err := OpenStore(*dataDir)
	if err != nil {
		log.Fatalf("opening board in %s: %v", *dataDir, err)
	}
	web, err := fs.Sub(webFiles, "web")
	if err != nil {
		log.Fatal(err)
	}

	var handler http.Handler = NewServer(store, web)
	if password := os.Getenv("SOUNDBOARD_PASSWORD"); password != "" {
		handler = RequirePassword(password, handler)
	} else {
		log.Print("SOUNDBOARD_PASSWORD is not set: anyone who can reach this address can use the board")
	}

	srv := &http.Server{
		Addr:              *addr,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
	}
	log.Printf("soundboard: listening on %s (data in %s)", *addr, *dataDir)
	log.Fatal(srv.ListenAndServe())
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
