package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/Arhaan-Siddiquee/PQCPay/internal/api"
	"github.com/Arhaan-Siddiquee/PQCPay/internal/bench"
	"github.com/Arhaan-Siddiquee/PQCPay/internal/cbom"
	c "github.com/Arhaan-Siddiquee/PQCPay/internal/crypto"
	"github.com/Arhaan-Siddiquee/PQCPay/internal/storage"
)

func main() {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stderr, nil)))
	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer cancel()
	if err := execute(ctx, os.Args[1:]); err != nil {
		slog.Error("pqcpay stopped", "reason", err.Error())
		os.Exit(1)
	}
}
func execute(ctx context.Context, args []string) error {
	cmd := "serve"
	if len(args) > 0 {
		cmd = args[0]
		args = args[1:]
	}
	f := flag.NewFlagSet(cmd, flag.ContinueOnError)
	switch cmd {
	case "keys":
		path := f.String("out", "", "new protected file")
		revoke := f.Bool("revoke", false, "revoke all prior versions")
		if err := f.Parse(args); err != nil {
			return err
		}
		b, err := c.NewBundle(strings.TrimSpace(os.Getenv("KEY_BUNDLE")), *revoke)
		if err != nil {
			return errors.New("key generation failed")
		}
		file, err := os.OpenFile(*path, os.O_EXCL|os.O_CREATE|os.O_WRONLY, 0600)
		if err != nil {
			return errors.New("new output file required")
		}
		defer file.Close()
		_, err = file.WriteString(b)
		return err
	case "bench", "cbom":
		csvPath := f.String("csv", "", "CSV output path")
		if cmd == "bench" {
			p := bench.Default()
			xmlPath := f.String("xml", "", "path to an ISO 20022 XML message")
			f.IntVar(&p.MaxBytes, "max-bytes", 0, "optional output byte limit")
			f.IntVar(&p.Concurrency, "concurrency", p.Concurrency, "maximum in-flight jobs")
			f.IntVar(&p.Workers, "workers", p.Workers, "worker count")
			f.IntVar(&p.Requests, "requests", p.Requests, "attempts per algorithm")
			f.IntVar(&p.DurationMS, "duration-ms", p.DurationMS, "submission window limit")
			f.IntVar(&p.Payload, "payload", p.Payload, "XML bytes")
			f.IntVar(&p.TargetTPS, "tps", p.TargetTPS, "offered TPS, 0 unpaced")
			f.IntVar(&p.SLA, "sla", p.SLA, "p99 budget in milliseconds")
			f.IntVar(&p.Queue, "queue", p.Queue, "queue capacity")
			if err := f.Parse(args); err != nil {
				return err
			}
			var r bench.Report
			var err error
			sized := false
			f.Visit(func(opt *flag.Flag) {
				if opt.Name == "payload" {
					sized = true
				}
			})
			if (*xmlPath != "") == sized {
				return errors.New("choose -xml for a message or -payload for a generated fixture")
			}
			if *xmlPath != "" {
				raw, e := os.ReadFile(*xmlPath)
				if e != nil {
					return e
				}
				work, e := bench.Prepare(p, string(raw), "file", false)
				if e != nil {
					return e
				}
				r, err = work.Run(ctx, c.ID())
			} else {
				r, err = bench.Run(ctx, c.ID(), p)
			}
			if err != nil {
				return err
			}
			return export(r, *csvPath)
		}
		path := f.String("rails", "", "optional YAML or JSON inventory")
		report := f.String("report", "", "JSON benchmark report")
		if err := f.Parse(args); err != nil {
			return err
		}
		var rails []cbom.Rail
		if *path != "" {
			b, err := os.ReadFile(*path)
			if err != nil {
				return err
			}
			rails, err = cbom.Parse(b)
			if err != nil {
				return err
			}
		}
		if *report == "" {
			return errors.New("provide -report from a completed benchmark")
		}
		var r bench.Report
		b, err := os.ReadFile(*report)
		if err != nil {
			return err
		}
		if err = json.Unmarshal(b, &r); err != nil || r.ID == "" || len(r.Metrics) == 0 {
			return errors.New("invalid benchmark report")
		}
		return export(cbom.Compare(rails, &r), *csvPath)
	case "serve", "migrate":
		prod := os.Getenv("APP_ENV") == "production" || os.Getenv("RENDER") == "true"
		db, err := storage.Open(ctx, os.Getenv("DATABASE_URL"), prod)
		if err != nil {
			return errors.New("database unavailable")
		}
		defer db.Close()
		if cmd == "migrate" {
			if db.Migrate(ctx) != nil {
				return errors.New("migration failed")
			}
			return nil
		}
		if db.Ping(ctx) != nil {
			return errors.New("schema unavailable")
		}
		var keys *c.Engine
		if bundle := strings.TrimSpace(os.Getenv("KEY_BUNDLE")); bundle != "" {
			keys, err = c.Load(bundle)
		} else if !prod {
			keys, err = c.Local()
		}
		if err != nil || keys == nil {
			return errors.New("valid key bundle required")
		}
		origin := os.Getenv("WEB_ORIGIN")
		if prod {
			u, err := url.Parse(origin)
			if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" {
				return errors.New("HTTPS frontend origin required")
			}
		} else if origin == "" {
			origin = "http://localhost:5173"
		}
		port := os.Getenv("PORT")
		if port == "" {
			port = "8080"
		}
		go func() {
			ticker := time.NewTicker(time.Hour)
			defer ticker.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-ticker.C:
					if db.Maintain(ctx) != nil {
						slog.Error("maintenance failed")
					}
				}
			}
		}()
		return serve(ctx, api.New(keys, db, origin), ":"+port, os.Getenv("GRPC_ADDR"))
	default:
		return errors.New("use serve, migrate, keys, bench or cbom")
	}
}
func export(v interface{ CSV() ([]byte, error) }, path string) error {
	if path != "" {
		b, e := v.CSV()
		if e != nil {
			return e
		}
		if e = os.WriteFile(path, b, 0644); e != nil {
			return e
		}
	}
	return json.NewEncoder(os.Stdout).Encode(v)
}
func serve(ctx context.Context, s *api.Server, addr, grpcAddr string) error {
	srv := &http.Server{Addr: addr, Handler: s.Handler(), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 12 * time.Second, WriteTimeout: 55 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 16384}
	errs := make(chan error, 2)
	rpc := s.GRPC()
	if grpcAddr != "" {
		l, err := net.Listen("tcp", grpcAddr)
		if err != nil {
			return fmt.Errorf("native grpc bind failed")
		}
		go func() { errs <- rpc.Serve(l) }()
	}
	go func() {
		slog.Info("gateway listening", "http", addr, "grpc_web", true, "native_grpc", grpcAddr != "")
		errs <- srv.ListenAndServe()
	}()
	var result error
	select {
	case <-ctx.Done():
	case result = <-errs:
	}
	shutdown, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	done := make(chan struct{})
	go func() { rpc.GracefulStop(); close(done) }()
	if err := srv.Shutdown(shutdown); err != nil {
		srv.Close()
		result = err
	}
	select {
	case <-done:
	case <-shutdown.Done():
		rpc.Stop()
	}
	return result
}
