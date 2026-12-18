package main

import (
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"zendraw/internal/storage"
)

func resolveWasmExec() string {
	candidates := []string{
		filepath.Join(runtime.GOROOT(), "lib", "wasm", "wasm_exec.js"),
		filepath.Join(runtime.GOROOT(), "misc", "wasm", "wasm_exec.js"),
	}
	for _, p := range candidates {
		if info, err := os.Stat(p); err == nil && !info.IsDir() {
			return p
		}
	}
	return ""
}

func resolveBaseDir() string {
	if dir, err := os.UserConfigDir(); err == nil && dir != "" {
		return filepath.Join(dir, "ZenDraw")
	}
	return filepath.Join(os.TempDir(), "ZenDraw")
}

func displayURL(addr string) string {
	if strings.HasPrefix(addr, ":") {
		return "http://localhost" + addr
	}
	return "http://" + addr
}

func main() {
	addr := flag.String("addr", ":8080", "HTTP listen address")
	dir := flag.String("dir", "web", "directory of static web assets")
	dataDir := flag.String("data", "", "optional data directory for project files")
	flag.Parse()

	baseDir := resolveBaseDir()
	if *dataDir != "" {
		baseDir = *dataDir
	}

	wasmExecPath := resolveWasmExec()
	fileServer := http.FileServer(http.Dir(*dir))
	store, err := storage.NewStore(baseDir)
	if err != nil {
		log.Printf("storage init warning: %v", err)
	}

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if store != nil && store.ServeAPI(w, r) {
			return
		}

		if r.URL.Path == "/wasm_exec.js" {
			localPath := filepath.Join(*dir, "wasm_exec.js")
			if _, err := os.Stat(localPath); os.IsNotExist(err) && wasmExecPath != "" {
				w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
				w.Header().Set("Cache-Control", "no-cache")
				http.ServeFile(w, r, wasmExecPath)
				return
			}
		}

		switch strings.ToLower(filepath.Ext(r.URL.Path)) {
		case ".wasm":
			w.Header().Set("Content-Type", "application/wasm")
			w.Header().Set("Cache-Control", "no-cache")
		case ".svg":
			w.Header().Set("Content-Type", "image/svg+xml")
		}

		fileServer.ServeHTTP(w, r)
	})

	fmt.Printf("ZenDraw running at %s\n", displayURL(*addr))
	log.Fatal(http.ListenAndServe(*addr, handler))
}
