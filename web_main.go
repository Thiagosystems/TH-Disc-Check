//go:build !windows

// Versão com interface web, usada só para desenvolvimento fora do Windows.
// TH DiskCheck — verifica se pen drives, HDs externos e cartões de memória
// têm de verdade a capacidade que informam (detecta unidades falsificadas).
package main

import (
	"crypto/rand"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"net"
	"net/http"
	"os"
	"strings"
	"sync/atomic"
	"time"
)

//go:embed ui/index.html
var indexHTML []byte

var lastPing atomic.Int64

func main() {
	tokBytes := make([]byte, 16)
	rand.Read(tokBytes)
	token := hex.EncodeToString(tokBytes)

	addr := os.Getenv("THDC_ADDR")
	if addr == "" {
		addr = "127.0.0.1:0"
	}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		os.Exit(1)
	}
	host := ln.Addr().String()

	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.Write(indexHTML)
	})
	mux.HandleFunc("/api/drives", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{"drives": listDrives(), "version": appVersion})
	})
	mux.HandleFunc("/api/status", func(w http.ResponseWriter, r *http.Request) {
		lastPing.Store(time.Now().Unix())
		writeJSON(w, engine.Snapshot())
	})
	mux.HandleFunc("/api/start", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "método inválido", 405)
			return
		}
		var req StartReq
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil {
			writeJSON(w, map[string]string{"error": "pedido inválido"})
			return
		}
		if err := engine.Start(req); err != nil {
			writeJSON(w, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, map[string]bool{"ok": true})
	})
	mux.HandleFunc("/api/cancel", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "método inválido", 405)
			return
		}
		engine.Cancel()
		writeJSON(w, map[string]bool{"ok": true})
	})

	// Protege a API local: só aceita o host exato e o token secreto desta sessão
	// (impede que sites abertos no navegador mexam no programa).
	guard := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != host {
			http.Error(w, "proibido", 403)
			return
		}
		if strings.HasPrefix(r.URL.Path, "/api/") && r.Header.Get("X-Token") != token {
			http.Error(w, "proibido", 403)
			return
		}
		mux.ServeHTTP(w, r)
	})

	srv := &http.Server{Handler: guard, ReadHeaderTimeout: 10 * time.Second}
	go srv.Serve(ln)

	url := "http://" + host + "/?t=" + token
	lastPing.Store(time.Now().Unix())
	wait, reliable := launchUI(url)
	if reliable && wait != nil {
		go func() {
			wait() // janela fechada
			shutdown()
		}()
	}
	// reserva: se a página parar de responder por muito tempo e não houver teste, encerra
	for {
		time.Sleep(15 * time.Second)
		if os.Getenv("THDC_NOEXIT") != "" {
			continue
		}
		idle := time.Now().Unix() - lastPing.Load()
		if !engine.Snapshot().Running && idle > 180 {
			shutdown()
		}
	}
}

func shutdown() {
	engine.Cancel()
	deadline := time.Now().Add(60 * time.Second)
	for engine.Snapshot().Running && time.Now().Before(deadline) {
		time.Sleep(200 * time.Millisecond)
	}
	os.Exit(0)
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	json.NewEncoder(w).Encode(v)
}
