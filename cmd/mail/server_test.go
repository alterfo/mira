package main

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"math/big"
	"net"
	"net/smtp"
	"net/textproto"
	"strings"
	"testing"
	"time"
)

func testServer(t *testing.T, tlsConfig *tls.Config) (*SMTPServer, *Store) {
	t.Helper()
	store := NewStore(t.TempDir(), 1<<20)
	if err := store.Init(); err != nil {
		t.Fatal(err)
	}
	return &SMTPServer{
		Domain: "alterfo.ru", LocalPart: "mira", Store: store,
		TLSConfig: tlsConfig, MaxBytes: 1 << 20, Timeout: 5 * time.Second,
		Logf: t.Logf,
	}, store
}

func connectClient(t *testing.T, server *SMTPServer) (*smtp.Client, func()) {
	t.Helper()
	serverConn, clientConn := net.Pipe()
	go server.ServeConn(serverConn)
	_ = clientConn.SetDeadline(time.Now().Add(15 * time.Second))
	client, err := smtp.NewClient(clientConn, "localhost")
	if err != nil {
		t.Fatal(err)
	}
	closer := func() {
		_ = client.Close()
		_ = clientConn.Close()
	}
	return client, closer
}

const testMessage = "From: sender@example.com\r\nTo: mira@alterfo.ru\r\nSubject: Test order\r\nContent-Type: text/plain; charset=utf-8\r\nContent-Transfer-Encoding: quoted-printable\r\n\r\nHello Mira=2C\r\nthis is a test.\r\n"

func TestSMTPAcceptsMailForMira(t *testing.T) {
	server, store := testServer(t, nil)
	client, closer := connectClient(t, server)
	defer closer()
	if err := client.Mail("sender@example.com"); err != nil {
		t.Fatal(err)
	}
	if err := client.Rcpt("mira+order@alterfo.ru"); err != nil {
		t.Fatal(err)
	}
	writer, err := client.Data()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := writer.Write([]byte(testMessage)); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	_ = client.Quit()
	list, err := store.List()
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 {
		t.Fatalf("got %d messages", len(list))
	}
	if list[0].Subject != "Test order" {
		t.Fatalf("subject %q", list[0].Subject)
	}
	detail, err := store.Get(list[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(strings.Fields(detail.Text), " "); got != "Hello Mira, this is a test." {
		t.Fatalf("text %q", got)
	}
	if !strings.Contains(detail.Raw, "X-Mira-Envelope-To: <mira+order@alterfo.ru>") {
		t.Fatal("envelope recipient missing")
	}
	if !strings.Contains(detail.Raw, "with ESMTP id") {
		t.Fatal("Received header missing")
	}
}

func TestSMTPRejectsUnknownRecipient(t *testing.T) {
	server, store := testServer(t, nil)
	client, closer := connectClient(t, server)
	defer closer()
	if err := client.Mail("sender@example.com"); err != nil {
		t.Fatal(err)
	}
	err := client.Rcpt("someone@example.com")
	if err == nil {
		t.Fatal("expected recipient rejection")
	}
	code, ok := err.(*textproto.Error)
	if !ok || code.Code != 550 {
		t.Fatalf("unexpected error %v", err)
	}
	_ = client.Quit()
	list, err := store.List()
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 0 {
		t.Fatalf("rejected recipient stored %d messages", len(list))
	}
}

func testTLSConfig(t *testing.T) (*tls.Config, *x509.CertPool) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "localhost"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		DNSNames:     []string{"localhost"},
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	pool.AddCert(cert)
	return &tls.Config{
		MinVersion:   tls.VersionTLS12,
		Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}},
	}, pool
}

func TestSMTPSTARTTLS(t *testing.T) {
	tlsConfig, roots := testTLSConfig(t)
	server, store := testServer(t, tlsConfig)
	client, closer := connectClient(t, server)
	defer closer()
	if err := client.StartTLS(&tls.Config{RootCAs: roots, ServerName: "localhost"}); err != nil {
		t.Fatal(err)
	}
	if err := client.Mail("sender@example.com"); err != nil {
		t.Fatal(err)
	}
	if err := client.Rcpt("mira@alterfo.ru"); err != nil {
		t.Fatal(err)
	}
	writer, err := client.Data()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := writer.Write([]byte(testMessage)); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	_ = client.Quit()
	list, err := store.List()
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 {
		t.Fatalf("got %d messages", len(list))
	}
	detail, err := store.Get(list[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(detail.Raw, "with ESMTPS id") {
		t.Fatal("TLS Received header missing")
	}
}
