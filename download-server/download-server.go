package main

import (
	"crypto/subtle"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/yin-hen/clash-speedtest-desktop/speedtester"
)

const maxTransferBytes = 1 << 30 // 1 GiB upper ceiling per request

var (
	listenAddr = flag.String("addr", ":8080", "listen address")
	sharedKey  = flag.String("key", "", "optional shared key required via ?key= or X-Speedtest-Key")
)

func isAuthorized(r *http.Request, key string) bool {
	if key == "" {
		return true
	}
	supplied := strings.TrimSpace(r.Header.Get("X-Speedtest-Key"))
	if supplied == "" {
		supplied = strings.TrimSpace(r.URL.Query().Get("key"))
	}
	return len(supplied) == len(key) && subtle.ConstantTimeCompare([]byte(supplied), []byte(key)) == 1
}

func newDownloadServerHandler(accessKey string) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`<h1>SpeedTest Server</h1>`))
	})

	mux.HandleFunc("/__down", func(w http.ResponseWriter, r *http.Request) {
		if !isAuthorized(r, accessKey) {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}

		byteSize, err := strconv.Atoi(r.URL.Query().Get("bytes"))
		if err != nil || byteSize < 0 || byteSize > maxTransferBytes {
			http.Error(w, "invalid bytes parameter", http.StatusBadRequest)
			return
		}

		w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=speedtest-%d.bin", byteSize))
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Length", strconv.Itoa(byteSize))
		w.WriteHeader(http.StatusOK)
		if r.Method == http.MethodHead || byteSize == 0 {
			return
		}

		reader := speedtester.NewZeroReader(byteSize)
		if _, err := io.Copy(w, reader); err != nil {
			log.Printf("download write interrupted: %v", err)
		}
	})

	mux.HandleFunc("/__up", func(w http.ResponseWriter, r *http.Request) {
		if !isAuthorized(r, accessKey) {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}

		r.Body = http.MaxBytesReader(w, r.Body, maxTransferBytes)
		if _, err := io.Copy(io.Discard, r.Body); err != nil {
			http.Error(w, "upload body rejected", http.StatusRequestEntityTooLarge)
			return
		}

		w.WriteHeader(http.StatusOK)
	})

	return mux
}

func main() {
	flag.Parse()
	srv := &http.Server{
		Addr:              *listenAddr,
		Handler:           newDownloadServerHandler(strings.TrimSpace(*sharedKey)),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	log.Fatal(srv.ListenAndServe())
}
