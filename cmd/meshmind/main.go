package main

import (
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"meshmind/internal/ai"
	"meshmind/internal/crypto"
	"meshmind/internal/discovery"
	"meshmind/internal/indexer"
	"meshmind/internal/search"
	"meshmind/internal/server"
	filesync "meshmind/internal/sync"
)

func main() {
	hostname, _ := os.Hostname()
	if hostname == "" {
		hostname = "meshmind-node"
	}

	port := flag.Int("port", 8765, "HTTP/WebSocket server port")
	nodeName := flag.String("name", hostname, "Visible LAN node name")
	vaultDir := flag.String("vault", "./demo-vault", "Knowledge directory to index")
	fileShareDir := flag.String("files", "./data/vault", "Shared LAN file vault directory")
	ollamaURL := flag.String("ollama", "http://127.0.0.1:11434", "Local Ollama API URL")
	webDir := flag.String("web", "./web/dist", "Compiled frontend directory")
	flag.Parse()

	id, err := crypto.NewIdentity()
	if err != nil {
		log.Fatalf("init identity: %v", err)
	}

	ollamaClient := ai.NewOllamaClient(*ollamaURL)
	hasOllama, models := ollamaClient.DetectModels()

	absVault, _ := filepath.Abs(*vaultDir)
	absFiles, _ := filepath.Abs(*fileShareDir)
	absWeb, _ := filepath.Abs(*webDir)

	fileVault, err := filesync.NewFileVault(absFiles)
	if err != nil {
		log.Fatalf("init file vault: %v", err)
	}

	searchEng := search.NewEngine()
	var srv *server.Server

	idx := indexer.New(absVault, func(snap indexer.Snapshot) {
		searchEng.Rebuild(snap)
		if srv != nil {
			srv.BroadcastEvent("graph_updated", map[string]int{
				"docs":   len(snap.Docs),
				"chunks": len(snap.Chunks),
			})
		}
	})
	if _, err := idx.ScanOnce(); err != nil {
		log.Fatalf("initial scan: %v", err)
	}

	selfPeer := discovery.Peer{
		ID:          id.Fingerprint,
		Name:        *nodeName,
		Port:        *port,
		PublicKey:   id.PublicB64,
		Fingerprint: id.Fingerprint,
		HasOllama:   hasOllama,
		Models:      models,
		LastSeen:    time.Now(),
	}

	disc := discovery.NewManager(selfPeer, func(peers []discovery.Peer) {
		if srv != nil {
			srv.BroadcastEvent("peers_updated", peers)
		}
	})

	srv = server.New(*port, id, disc, idx, searchEng, ollamaClient, fileVault, absWeb)

	stopCh := make(chan struct{})
	idx.StartWatcher(3*time.Second, stopCh)
	disc.Start(stopCh)

	httpSrv := &http.Server{
		Addr:    fmt.Sprintf(":%d", *port),
		Handler: srv.Handler(),
	}

	go func() {
		log.Printf("MeshMind node %q (%s) listening on http://0.0.0.0:%d", *nodeName, id.Fingerprint, *port)
		if hasOllama {
			log.Printf("Local Ollama detected (%d models): %v", len(models), models)
		} else {
			log.Printf("Local Ollama offline — hybrid BM25+Vector fallback active")
		}
		if err := httpSrv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("http server: %v", err)
		}
	}()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
	<-sigCh
	close(stopCh)
	_ = httpSrv.Close()
}
