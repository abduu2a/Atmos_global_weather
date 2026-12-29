// Global Weather Forecasting Database: a runnable Go multi-database teaching project.
package main

import (
	"context"
	"crypto/rand"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"globalweather/internal/federation"
	"globalweather/internal/server"
	"globalweather/internal/source"
)

//go:embed web/*
var frontend embed.FS

func main() {
	log.SetFlags(log.Ltime)
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	command := "demo"
	args := os.Args[1:]
	if len(args) > 0 {
		command = args[0]
		args = args[1:]
	}
	var err error
	switch command {
	case "demo":
		err = runDemo(ctx, args)
	case "source":
		err = runSource(ctx, args)
	case "server":
		err = runServer(ctx, args)
	case "import":
		err = runImport(args)
	case "help", "-h", "--help":
		printHelp()
		return
	default:
		printHelp()
		err = fmt.Errorf("unknown command %q", command)
	}
	if err != nil && !errors.Is(err, context.Canceled) && !errors.Is(err, flag.ErrHelp) {
		log.Printf("ERROR: %v", err)
		os.Exit(1)
	}
}

func printHelp() {
	fmt.Println(`Global Weather Forecasting Database — Worldwide Edition

  weather demo                         Start three local source processes + dashboard.
  weather demo -addr 127.0.0.1:8085      Use another dashboard port.
  weather source -h                    Options for one autonomous source service.
  weather server -config FILE -addr :8080
  weather import -h                    Import a country dataset in its legacy CSV format.

No arguments starts the local demo. See START_HERE.html or README.md.
World weather searches places internationally and accepts geographic coordinates.
Internet is required for discovery and live weather. Save selected city history
to a regional database for centralized queries. Fresh databases also contain
labeled teaching fixtures; external provider and sample origins remain visible.`)
}

func runImport(args []string) error {
	f := flag.NewFlagSet("import", flag.ContinueOnError)
	c := source.Config{}
	o := source.ImportOptions{}
	file := f.String("file", "", "CSV file in the selected source's native legacy format (required)")
	f.StringVar(&c.ID, "id", "africa", "source ID: africa, eurasia, americas")
	f.StringVar(&c.Engine, "engine", "sqlite", "database engine: sqlite, postgres, mysql")
	f.StringVar(&c.DSN, "dsn", "", "database file or connection string (default data/<id>.db for SQLite)")
	f.StringVar(&o.Mode, "mode", "append", "append rejects duplicate keys; replace-source explicitly replaces all observations in this source")
	f.StringVar(&o.DataKind, "data-kind", "", "required declaration: synthetic or external")
	f.StringVar(&o.Provenance, "provenance", "", "required owner/provider and dataset description, retained with each record")
	if err := f.Parse(args); err != nil {
		return err
	}
	if f.NArg() != 0 || *file == "" {
		return errors.New("import needs -file FILE and no positional arguments; use import -h")
	}
	if c.DSN == "" {
		if c.Engine != "sqlite" {
			return errors.New("-dsn is required for a remote database")
		}
		c.DSN = filepath.Join("data", c.ID+".db")
	}
	input, err := os.Open(*file)
	if err != nil {
		return fmt.Errorf("open import file: %w", err)
	}
	defer input.Close()
	result, err := source.ImportCSV(c, input, o)
	if err != nil {
		return fmt.Errorf("CSV import: %w", err)
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	return enc.Encode(result)
}

func assets() fs.FS {
	f, err := fs.Sub(frontend, "web")
	if err != nil {
		panic(err)
	}
	return f
}

func runSource(ctx context.Context, args []string) error {
	f := flag.NewFlagSet("source", flag.ContinueOnError)
	c := source.Config{}
	var reference string
	f.StringVar(&c.ID, "id", "africa", "source ID: africa, eurasia, americas")
	f.StringVar(&c.Name, "name", "", "human-readable source name")
	f.StringVar(&c.Engine, "engine", "sqlite", "database engine: sqlite, postgres, mysql")
	f.StringVar(&c.DSN, "dsn", "", "database file or connection string")
	f.StringVar(&c.Address, "addr", "127.0.0.1:8091", "listen address")
	f.IntVar(&c.LatencyMS, "latency-ms", 0, "injected teaching latency in milliseconds (0 disables)")
	f.BoolVar(&c.AllowFailure, "allow-failure", false, "enable authenticated failure controls")
	f.BoolVar(&c.NoSeed, "no-seed", false, "create an empty source without adding synthetic fixtures")
	f.StringVar(&c.AdminToken, "admin-token", os.Getenv("WEATHER_ADMIN_TOKEN"), "failure-control token (or WEATHER_ADMIN_TOKEN)")
	f.StringVar(&reference, "reference", "", "synthetic seed final hour as RFC3339; defaults to now")
	if e := f.Parse(args); e != nil {
		return e
	}
	if c.DSN == "" {
		if c.Engine != "sqlite" {
			return errors.New("-dsn is required for a remote database")
		}
		c.DSN = filepath.Join("data", c.ID+".db")
	}
	if reference != "" {
		t, e := time.Parse(time.RFC3339, reference)
		if e != nil {
			return fmt.Errorf("reference: %w", e)
		}
		c.ReferenceTime = t
	}
	s, e := source.New(c)
	if e != nil {
		return e
	}
	defer s.Close()
	log.Printf("Source %s (%s) listening on %s; injected latency %d ms", c.ID, c.Engine, c.Address, c.LatencyMS)
	return serve(ctx, c.Address, s.Handler(), nil)
}

func runServer(ctx context.Context, args []string) error {
	f := flag.NewFlagSet("server", flag.ContinueOnError)
	config := f.String("config", "configs/distributed.json", "federation configuration file")
	addr := f.String("addr", "127.0.0.1:8080", "dashboard listen address")
	if e := f.Parse(args); e != nil {
		return e
	}
	file, e := os.Open(*config)
	if e != nil {
		return e
	}
	defer file.Close()
	cfg := server.Config{}
	dec := json.NewDecoder(file)
	dec.DisallowUnknownFields()
	if e = dec.Decode(&cfg); e != nil {
		return e
	}
	if token := os.Getenv("WEATHER_ADMIN_TOKEN"); token != "" {
		cfg.AdminToken = token
	}
	s, e := server.New(cfg, assets())
	if e != nil {
		return e
	}
	log.Printf("Federation dashboard listening on %s (%s)", *addr, cfg.Mode)
	return serve(ctx, *addr, s.Handler(), nil)
}

func runDemo(parent context.Context, args []string) error {
	f := flag.NewFlagSet("demo", flag.ContinueOnError)
	addr := f.String("addr", "127.0.0.1:8080", "dashboard listen address")
	data := f.String("data-dir", "data", "directory for independent local databases")
	base := f.Int("base-port", 8091, "first of three loopback source ports")
	if e := f.Parse(args); e != nil {
		return e
	}
	if *base < 1024 || *base > 65533 {
		return errors.New("base-port must be between 1024 and 65533")
	}
	listener, e := net.Listen("tcp", *addr)
	if e != nil {
		return fmt.Errorf("dashboard port unavailable: %w; close an existing instance or use demo -addr 127.0.0.1:8085", e)
	}
	defer listener.Close()
	if e = os.MkdirAll(*data, 0755); e != nil {
		return e
	}
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	executable, e := os.Executable()
	if e != nil {
		return e
	}
	secret := make([]byte, 24)
	if _, e = rand.Read(secret); e != nil {
		return e
	}
	token := hex.EncodeToString(secret)
	specs := []struct {
		id, name   string
		delay      int
		continents []string
	}{
		{"africa", "Africa regional archive", 40, []string{"Africa", "Europe"}},
		{"eurasia", "Euro-Asia legacy network", 70, []string{"Africa", "Europe", "Asia", "Oceania"}},
		{"americas", "Americas & Pacific archive", 90, []string{"Europe", "North America", "South America", "Oceania"}},
	}
	config := server.Config{Mode: "demo", AdminEnabled: true, AdminToken: token, Sources: []federation.Source{}}
	type exitResult struct {
		id  string
		err error
	}
	exits := make(chan exitResult, 3)
	started := 0
	defer func() {
		cancel()
		for i := 0; i < started; i++ {
			select {
			case <-exits:
			case <-time.After(2 * time.Second):
				return
			}
		}
	}()
	reference := time.Now().UTC().Truncate(time.Hour).Format(time.RFC3339)
	for i, s := range specs {
		address := fmt.Sprintf("127.0.0.1:%d", *base+i)
		probe, err := net.Listen("tcp", address)
		if err != nil {
			return fmt.Errorf("source port %s is busy; close an existing instance or change -base-port", address)
		}
		probe.Close()
		cmd := exec.CommandContext(ctx, executable, "source", "-id", s.id, "-name", s.name, "-engine", "sqlite", "-dsn", filepath.Join(*data, s.id+".db"), "-addr", address, "-latency-ms", fmt.Sprint(s.delay), "-allow-failure", "-reference", reference)
		cmd.Env = append(os.Environ(), "WEATHER_ADMIN_TOKEN="+token)
		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr
		if err = cmd.Start(); err != nil {
			return fmt.Errorf("start %s: %w", s.id, err)
		}
		started++
		go func(id string, c *exec.Cmd) { exits <- exitResult{id, c.Wait()} }(s.id, cmd)
		config.Sources = append(config.Sources, federation.Source{ID: s.id, Name: s.name, Engine: "sqlite", URL: "http://" + address, Continents: s.continents})
	}
	client := &http.Client{Timeout: 500 * time.Millisecond}
	for _, s := range config.Sources {
		deadline := time.Now().Add(30 * time.Second)
		for {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case ex := <-exits:
				started--
				return fmt.Errorf("source %s stopped during startup: %v", ex.id, ex.err)
			default:
			}
			resp, err := client.Get(s.URL + "/health")
			if err == nil {
				var h federation.Health
				_ = json.NewDecoder(resp.Body).Decode(&h)
				resp.Body.Close()
				if resp.StatusCode == 200 && h.ID == s.ID {
					break
				}
			}
			if time.Now().After(deadline) {
				return fmt.Errorf("source %s did not become ready; read its database error above", s.ID)
			}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(100 * time.Millisecond):
			}
		}
	}
	s, e := server.New(config, assets())
	if e != nil {
		return e
	}
	fmt.Printf("\nGLOBAL WEATHER FORECASTING DATABASE — WORLDWIDE\nDashboard: http://%s\nWorldwide city search | 3 independent source processes | country / coordinate lookup\nLive discovery needs internet; save history to query it in the database.\nStored dataset ends: %s UTC\nKeep this window open. Press Ctrl+C to stop all services.\n\n", listener.Addr().String(), s.DatasetEnd(ctx).Format("2006-01-02 15:04"))
	return serve(ctx, *addr, s.Handler(), listener)
}

func serve(ctx context.Context, address string, handler http.Handler, listener net.Listener) error {
	if listener == nil {
		var e error
		listener, e = net.Listen("tcp", address)
		if e != nil {
			return e
		}
	}
	s := &http.Server{Handler: handler, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 20 * time.Second, WriteTimeout: 60 * time.Second, IdleTimeout: 60 * time.Second}
	done := make(chan error, 1)
	go func() { done <- s.Serve(listener) }()
	select {
	case err := <-done:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	case <-ctx.Done():
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if e := s.Shutdown(shutdown); e != nil {
			_ = s.Close()
		}
		return nil
	}
}
