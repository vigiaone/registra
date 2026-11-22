// updates is the starting point of our Go web apps: one static binary, server-rendered
// pages in PT and EN, release notes from CHANGELOG.md and the headers and limits every
// app needs. Replace this comment with what the app does. See README.md.
package main

import (
	"context"
	"embed"
	"errors"
	"flag"
	"fmt"
	"html/template"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
)

//go:embed templates/*.html
var templateFS embed.FS

//go:embed assets
var assetFS embed.FS

// config holds every setting. All of them come from UPDATES_* environment variables
// (see .env.example); nothing is read from disk.
type config struct {
	listen string // address to listen on, host:port; ":8080" listens on every address
	lang   string // language when the browser asks for neither pt nor en
	family string // bolha (yellow) or gcn (red): the look, see VISUAL.md
}

func env(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func loadConfig() (config, error) {
	c := config{
		listen: env("UPDATES_LISTEN", ":8080"),
		lang:   env("UPDATES_LANG", "en"),
		family: env("UPDATES_FAMILY", "bolha"),
	}
	if c.family != "bolha" && c.family != "gcn" {
		return c, fmt.Errorf("UPDATES_FAMILY must be bolha or gcn, got %q", c.family)
	}
	if _, _, err := net.SplitHostPort(c.listen); err != nil {
		return c, fmt.Errorf("UPDATES_LISTEN must be host:port or :port, got %q", c.listen)
	}
	if _, ok := translations[c.lang]; !ok {
		return c, fmt.Errorf("UPDATES_LANG must be pt or en, got %q", c.lang)
	}
	return c, nil
}

// healthURL is where the container healthcheck finds the server. It follows
// UPDATES_LISTEN: a wildcard or empty host means "this machine".
func healthURL(listen string) (string, error) {
	host, port, err := net.SplitHostPort(listen)
	if err != nil {
		return "", err
	}
	switch host {
	case "", "0.0.0.0", "::":
		host = "127.0.0.1"
	}
	return "http://" + net.JoinHostPort(host, port) + "/healthz", nil
}

func healthcheck() int {
	u, err := healthURL(env("UPDATES_LISTEN", ":8080"))
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	client := &http.Client{Timeout: 3 * time.Second}
	resp, err := client.Get(u) // #nosec G107 -- local health probe, URL built from our own listen address
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return 1
	}
	return 0
}

func main() {
	health := flag.Bool("healthcheck", false, "probe the local server and exit (for the container healthcheck)")
	flag.Parse()
	if *health {
		os.Exit(healthcheck())
	}
	cfg, err := loadConfig()
	if err != nil {
		log.Fatal(err)
	}
	tmpl, err := template.ParseFS(templateFS, "templates/*.html")
	if err != nil {
		log.Fatal(err)
	}
	srv := &http.Server{
		Addr:              cfg.listen,
		Handler:           newServer(cfg, tmpl).routes(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      30 * time.Second, // keep every handler's own budget below this
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    16 << 10,
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := srv.Shutdown(shutdown); err != nil {
			log.Printf("shutdown: %v", err)
		}
	}()
	log.Printf("updates %s listening on %s", version, cfg.listen)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
}
