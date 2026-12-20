// deck2tts turns a pasted Moxfield export into a Tabletop Simulator saved
// object: your exact printings, the commander on its own and a token deck.
//
// Run it and a small page opens in your browser. Everything runs on your
// computer; the only site it talks to is Scryfall, for card data.
package main

import (
	_ "embed"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

//go:embed index.html
var page []byte

var version = "dev" // set at build time with -ldflags "-X main.version=v1.0.0"

func main() {
	port := flag.Int("port", 0, "port for the local page (0 picks a free one)")
	noBrowser := flag.Bool("no-browser", false, "don't open the browser")
	outDir := flag.String("out", "", "folder to save into (default: Tabletop Simulator's Saved Objects)")
	api := flag.String("scryfall", "https://api.scryfall.com", "Scryfall API base URL")
	flag.Parse()

	sf := NewScryfall(*api)
	var (
		mu     sync.Mutex
		status string
	)
	setStatus := func(s string) { mu.Lock(); status = s; mu.Unlock() }

	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write(page)
	})
	mux.HandleFunc("/api/info", func(w http.ResponseWriter, r *http.Request) {
		dir, found := savedObjectsDir(*outDir)
		writeJSON(w, map[string]any{"folder": dir, "folderFound": found, "version": version})
	})
	mux.HandleFunc("/api/status", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		writeJSON(w, map[string]string{"status": status})
	})
	mux.HandleFunc("/api/build", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || !sameOrigin(r) {
			http.Error(w, "not allowed", http.StatusForbidden)
			return
		}
		var req BuildRequest
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		res, err := Build(sf, req, setStatus)
		setStatus("")
		if err != nil {
			writeJSON(w, map[string]string{"error": err.Error()})
			return
		}
		if res.JSON != "" {
			if dir, found := savedObjectsDir(*outDir); found {
				p, err := saveUnique(dir, res.FileName, res.JSON)
				if err != nil {
					res.SaveError = err.Error()
				} else {
					res.SavedTo = p
				}
			} else {
				res.SaveError = "Tabletop Simulator's Saved Objects folder wasn't found at " + dir + ". Use Download instead, or start the app with -out <folder>."
			}
		}
		writeJSON(w, res)
	})
	mux.HandleFunc("/api/reveal", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || !sameOrigin(r) {
			http.Error(w, "not allowed", http.StatusForbidden)
			return
		}
		dir, _ := savedObjectsDir(*outDir)
		openPath(dir)
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("/api/quit", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || !sameOrigin(r) {
			http.Error(w, "not allowed", http.StatusForbidden)
			return
		}
		w.WriteHeader(http.StatusNoContent)
		go func() { time.Sleep(200 * time.Millisecond); os.Exit(0) }()
	})

	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", *port))
	if err != nil {
		log.Fatal(err)
	}
	url := "http://" + ln.Addr().String() + "/"
	fmt.Printf("Deck to Tabletop %s is running at %s\nLeave this window open while you use it; close it (or press Quit on the page) when you're done.\n", version, url)
	if !*noBrowser {
		openPath(url)
	}
	log.Fatal(http.Serve(ln, mux))
}

// sameOrigin blocks other websites from driving the local server.
func sameOrigin(r *http.Request) bool {
	o := r.Header.Get("Origin")
	return o == "" || o == "http://"+r.Host
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(v)
}

// savedObjectsDir finds Tabletop Simulator's Saved Objects folder.
func savedObjectsDir(override string) (string, bool) {
	if override != "" {
		return override, isDir(override)
	}
	home, _ := os.UserHomeDir()
	var cands []string
	switch runtime.GOOS {
	case "darwin":
		cands = []string{filepath.Join(home, "Library", "Tabletop Simulator", "Saves", "Saved Objects")}
	case "windows":
		docs := []string{filepath.Join(home, "Documents"), filepath.Join(home, "OneDrive", "Documents")}
		for _, d := range docs {
			cands = append(cands, filepath.Join(d, "My Games", "Tabletop Simulator", "Saves", "Saved Objects"))
		}
	default:
		cands = []string{
			filepath.Join(home, ".local", "share", "Tabletop Simulator", "Saves", "Saved Objects"),
			filepath.Join(home, ".steam", "steam", "steamapps", "compatdata", "286160", "pfx", "drive_c", "users", "steamuser", "Documents", "My Games", "Tabletop Simulator", "Saves", "Saved Objects"),
		}
	}
	for _, c := range cands {
		if isDir(c) {
			return c, true
		}
	}
	return cands[0], false
}

func isDir(p string) bool { st, err := os.Stat(p); return err == nil && st.IsDir() }

// saveUnique never overwrites: an existing name gets " (2)", " (3)"...
func saveUnique(dir, name, data string) (string, error) {
	base := strings.TrimSuffix(name, ".json")
	p := filepath.Join(dir, name)
	for i := 2; ; i++ {
		if _, err := os.Stat(p); os.IsNotExist(err) {
			break
		}
		p = filepath.Join(dir, fmt.Sprintf("%s (%d).json", base, i))
	}
	return p, os.WriteFile(p, []byte(data), 0o644)
}

func openPath(target string) {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", target)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", target)
	default:
		cmd = exec.Command("xdg-open", target)
	}
	_ = cmd.Start()
}
