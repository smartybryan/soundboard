// Command soundboard serves a web soundboard for practicing character voices.
// Each button holds a reference recording of one voice; record or upload it in the browser.
package main

import (
	"embed"
	"flag"
	"io/fs"
	"log"
	"net/http"
	"time"
)

//go:embed web
var webFiles embed.FS

func main() {
	addr := flag.String("addr", "localhost:8080", "address to listen on")
	dataDir := flag.String("data", "data", "folder that holds board.json and the sounds")
	flag.Parse()

	store, err := OpenStore(*dataDir)
	if err != nil {
		log.Fatalf("opening board in %s: %v", *dataDir, err)
	}
	web, err := fs.Sub(webFiles, "web")
	if err != nil {
		log.Fatal(err)
	}

	srv := &http.Server{
		Addr:              *addr,
		Handler:           NewServer(store, web),
		ReadHeaderTimeout: 10 * time.Second,
	}
	log.Printf("soundboard: http://%s (data in %s)", *addr, *dataDir)
	log.Fatal(srv.ListenAndServe())
}
