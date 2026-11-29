package main

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

func main() {
	// The gospot command-line interface (CLI-01): "panel cli ..." (the
	// packaged /usr/bin/gospot wrapper) or an executable named gospot.
	if len(os.Args) > 1 && os.Args[1] == "cli" {
		os.Exit(cliMain(os.Args[2:]))
	}
	if filepath.Base(os.Args[0]) == "gospot" {
		os.Exit(cliMain(os.Args[1:]))
	}
	config := flag.String("config", settingsPath, "dashboard settings file (gospot.conf)")
	listen := flag.String("listen", "", "HTTP status listen address (default PANEL_LISTEN_ADDRESS:PANEL_PORT)")
	admin := flag.String("admin-listen", "", "serve only the HTTPS settings wizard at this address")
	operator := flag.String("operator-listen", "", "serve the native operator UI at this address")
	cert := flag.String("tls-cert", "", "wizard TLS certificate")
	key := flag.String("tls-key", "", "wizard TLS private key")
	flag.Parse()
	if err := loadSettings(*config); err != nil {
		log.Fatalf("Settings %s: %v", *config, err)
	}
	if *listen == "" {
		*listen = panelListenAddress()
	}
	if *operator != "" {
		server := &http.Server{Addr: *operator, Handler: operatorHandler(operatorAssets, panelURL(), cfgManagementPort),
			ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second,
			WriteTimeout: 10 * time.Second, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 16 << 10}
		log.Fatal(server.ListenAndServe())
	}
	if *admin != "" {
		startMonitor(context.Background())
		restoreProfileState()
		mux := http.NewServeMux()
		registerWizardRoutes(mux, runWizardHelper, adminAssets)
		mux.HandleFunc("GET /runtime.json", func(writer http.ResponseWriter, request *http.Request) {
			writer.Header().Set("Cache-Control", "no-store")
			operatorReply(writer, request, 200, "application/json", []byte(fmt.Sprintf(`{"operatorPort":%d}`, cfgOperatorPort)))
		})
		srv := &http.Server{
			Addr: *admin, Handler: mux,
			ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second,
			WriteTimeout: 2 * time.Minute, IdleTimeout: 30 * time.Second,
			MaxHeaderBytes: 16 << 10,
			TLSConfig:      &tls.Config{MinVersion: tls.VersionTLS12},
		}
		log.Fatal(srv.ListenAndServeTLS(*cert, *key))
	}
	if updateCfg.enable {
		updateCheck = newUpdateChecker(updateCfg)
	}
	dash, status := newDashSnapshot(), newStatusSource()
	// Before the log follower starts, so it counts every call it sees end.
	metrics := startMetrics(metricsCfg, dash.get)
	// One log follower (journal or files, RADIO_LOG_SOURCE) feeds last-heard,
	// modem firmware and state and the DMR login state; pages never fork a
	// log scan.
	go followRadioLogs(context.Background())
	panelMetrics := metrics
	if metrics != nil && metricsCfg.listen != "panel" {
		panelMetrics = nil
		ms := &http.Server{Addr: metricsCfg.listen, Handler: metricsHandler(metrics), ReadHeaderTimeout: 5 * time.Second,
			WriteTimeout: 10 * time.Second, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 16 << 10}
		go func() { log.Fatal(ms.ListenAndServe()) }()
	}
	srv := &http.Server{Addr: *listen, Handler: statusMux(dash, status, panelMetrics), ReadHeaderTimeout: 5 * time.Second, WriteTimeout: 10 * time.Second, IdleTimeout: 30 * time.Second}
	log.Fatal(srv.ListenAndServe())
}

// statusMux is the status panel listener; /metrics only with a collector.
func statusMux(dash *dashSnapshot, status *statusSource, metrics *metricsCollector) *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/dashboard", dash.serve)
	if metrics != nil {
		mux.HandleFunc("GET /metrics", metrics.serve)
	}
	mux.HandleFunc("GET /api/last_heard.php", func(w http.ResponseWriter, r *http.Request) {
		serveLegacyHeard(w, r, status.get())
	})
	mux.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" && r.URL.Path != "/api/status" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		s := status.get()
		if r.URL.Path == "/api/status" {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(s)
			return
		}
		var b bytes.Buffer
		if err := render(&b, *s); err != nil {
			http.Error(w, "Ошибка отображения", 500)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = b.WriteTo(w)
	})
	return mux
}
