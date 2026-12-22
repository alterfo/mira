package main

import (
	"context"
	"crypto/tls"
	"errors"
	"flag"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

type options struct {
	SMTPAddr        string
	WebAddr         string
	MailDir         string
	Domain          string
	LocalPart       string
	CertFile        string
	KeyFile         string
	IngestTokenFile string
	MaxBytesMB      int64
	QuotaMB         int64
}

func envDefault(name, fallback string) string {
	if value := os.Getenv(name); value != "" {
		return value
	}
	return fallback
}

func main() {
	var opt options
	flag.StringVar(&opt.SMTPAddr, "smtp-addr", envDefault("MIRA_MAIL_SMTP_ADDR", ":25"), "SMTP listen address")
	flag.StringVar(&opt.WebAddr, "web-addr", envDefault("MIRA_MAIL_WEB_ADDR", "127.0.0.1:8100"), "HTTP listen address")
	flag.StringVar(&opt.MailDir, "maildir", envDefault("MIRA_MAIL_DIR", "/var/db/mira-mail"), "mail storage directory")
	flag.StringVar(&opt.Domain, "domain", "alterfo.ru", "mail domain")
	flag.StringVar(&opt.LocalPart, "local", "mira", "accepted local part")
	flag.StringVar(&opt.CertFile, "cert", envDefault("MIRA_MAIL_CERT", ""), "TLS certificate file")
	flag.StringVar(&opt.KeyFile, "key", envDefault("MIRA_MAIL_KEY", ""), "TLS key file")
	flag.StringVar(&opt.IngestTokenFile, "ingest-token-file", envDefault("MIRA_MAIL_INGEST_TOKEN_FILE", ""), "Bearer token file for Cloudflare ingest")
	flag.Int64Var(&opt.MaxBytesMB, "max-mb", 10, "maximum message size in MiB")
	flag.Int64Var(&opt.QuotaMB, "quota-mb", 250, "mailbox storage quota in MiB")
	flag.Parse()
	if err := run(opt); err != nil {
		log.Fatal(err)
	}
}

func run(opt options) error {
	if (opt.CertFile == "") != (opt.KeyFile == "") {
		return errors.New("both -cert and -key are required for TLS")
	}
	if opt.MaxBytesMB < 1 {
		return errors.New("max-mb must be positive")
	}
	store := NewStore(opt.MailDir, opt.MaxBytesMB*1024*1024)
	store.QuotaBytes = opt.QuotaMB * 1024 * 1024
	if err := store.Init(); err != nil {
		return err
	}
	widgets := newWidgetStore(filepath.Join(opt.MailDir, "widgets.json"))
	if err := widgets.Init(); err != nil {
		return err
	}
	defer func() {
		if err := widgets.Close(); err != nil {
			log.Printf("widgets close: %v", err)
		}
	}()
	ingestToken := ""
	if opt.IngestTokenFile != "" {
		data, err := os.ReadFile(opt.IngestTokenFile)
		if err != nil {
			return err
		}
		ingestToken = strings.TrimSpace(string(data))
		if len(ingestToken) < 32 {
			return errors.New("ingest token must be at least 32 characters")
		}
	}

	var tlsConfig *tls.Config
	if opt.CertFile != "" {
		if _, err := tls.LoadX509KeyPair(opt.CertFile, opt.KeyFile); err != nil {
			return err
		}
		tlsConfig = &tls.Config{
			MinVersion: tls.VersionTLS12,
			GetCertificate: func(*tls.ClientHelloInfo) (*tls.Certificate, error) {
				cert, err := tls.LoadX509KeyPair(opt.CertFile, opt.KeyFile)
				if err != nil {
					return nil, err
				}
				return &cert, nil
			},
		}
	}

	smtpListener, err := net.Listen("tcp", opt.SMTPAddr)
	if err != nil {
		return err
	}
	webListener, err := net.Listen("tcp", opt.WebAddr)
	if err != nil {
		_ = smtpListener.Close()
		return err
	}

	smtpServer := &SMTPServer{
		Domain: opt.Domain, LocalPart: opt.LocalPart, Store: store,
		TLSConfig: tlsConfig, MaxBytes: store.MaxBytes, Timeout: time.Minute, MaxConns: 50,
		Logf: log.Printf,
	}
	web := newMailWeb(store)
	web.ingestToken = ingestToken
	web.accepts = smtpServer.accepts
	web.widgets = widgets
	webServer := &http.Server{
		Handler:           web.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	errs := make(chan error, 2)
	go func() { errs <- smtpServer.Serve(smtpListener) }()
	go func() {
		err := webServer.Serve(webListener)
		if errors.Is(err, http.ErrServerClosed) {
			err = nil
		}
		errs <- err
	}()
	log.Printf("SMTP listening on %s; web listening on %s", opt.SMTPAddr, opt.WebAddr)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	select {
	case err := <-errs:
		_ = smtpListener.Close()
		_ = webServer.Close()
		if err != nil {
			return err
		}
		return nil
	case <-ctx.Done():
	}
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = webServer.Shutdown(shutdownCtx)
	_ = smtpListener.Close()
	log.Printf("stopped")
	return nil
}
