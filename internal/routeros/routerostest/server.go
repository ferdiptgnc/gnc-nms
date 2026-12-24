// Package routerostest runs a small fake RouterOS API server for tests and
// the dev stack. It answers /login and four print commands from fixed rows,
// honouring .proplist.
package routerostest

import (
	"bufio"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"math/big"
	"net"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/go-routeros/routeros/v3/proto"
)

// Options configures a fake router.
type Options struct {
	Listen              string // default "127.0.0.1:0"
	User, Password      string
	Plain               bool
	Leases, Pools, Used []map[string]string
	Neighbors           []map[string]string
	CertFile, KeyFile   string // when set: load, or create there if missing
}

// Server is a running fake router.
type Server struct {
	ln   net.Listener
	rows map[string][]map[string]string
	opts Options

	mu        sync.Mutex
	cert      *tls.Certificate
	commands  []string
	sentences [][]string
	conns     map[net.Conn]struct{}
	closed    bool
	wg        sync.WaitGroup
}

// Start listens and serves until Close.
func Start(opts Options) (*Server, error) {
	if opts.Listen == "" {
		opts.Listen = "127.0.0.1:0"
	}
	s := &Server{
		opts: opts,
		rows: map[string][]map[string]string{
			"/ip/dhcp-server/lease/print": opts.Leases,
			"/ip/pool/print":              opts.Pools,
			"/ip/pool/used/print":         opts.Used,
			"/ip/neighbor/print":          opts.Neighbors,
		},
		conns: map[net.Conn]struct{}{},
	}
	if !opts.Plain {
		cert, err := loadOrCreateCert(opts.CertFile, opts.KeyFile)
		if err != nil {
			return nil, err
		}
		s.cert = cert
	}
	ln, err := net.Listen("tcp", opts.Listen)
	if err != nil {
		return nil, err
	}
	if !opts.Plain {
		ln = tls.NewListener(ln, &tls.Config{GetCertificate: s.currentCert})
	}
	s.ln = ln
	s.wg.Add(1)
	go s.serve()
	return s, nil
}

// Addr is the host:port the server listens on.
func (s *Server) Addr() string { return s.ln.Addr().String() }

// Fingerprint is the lowercase hex SHA-256 of the current certificate, ""
// when Plain.
func (s *Server) Fingerprint() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cert == nil {
		return ""
	}
	sum := sha256.Sum256(s.cert.Certificate[0])
	return hex.EncodeToString(sum[:])
}

// Commands returns the first word of every sentence received, in order.
func (s *Server) Commands() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.commands)
}

// Sentences returns the words of every sentence received, in order, with
// the value of a password word hidden.
func (s *Server) Sentences() [][]string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([][]string, len(s.sentences))
	for i, words := range s.sentences {
		out[i] = slices.Clone(words)
	}
	return out
}

// RotateCert swaps in a new certificate for later handshakes. It is kept in
// memory only, even when the server was started with CertFile.
func (s *Server) RotateCert() error {
	if s.opts.Plain {
		return errors.New("routerostest: a plain server has no certificate")
	}
	cert, err := newCert()
	if err != nil {
		return err
	}
	s.mu.Lock()
	s.cert = cert
	s.mu.Unlock()
	return nil
}

// Close stops listening, drops open connections and waits for them to end.
func (s *Server) Close() error {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil
	}
	s.closed = true
	err := s.ln.Close()
	for c := range s.conns {
		c.Close()
	}
	s.mu.Unlock()
	s.wg.Wait()
	return err
}

func (s *Server) currentCert(*tls.ClientHelloInfo) (*tls.Certificate, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cert, nil
}

func (s *Server) serve() {
	defer s.wg.Done()
	for {
		c, err := s.ln.Accept()
		if err != nil {
			return
		}
		s.mu.Lock()
		if s.closed {
			s.mu.Unlock()
			c.Close()
			return
		}
		s.conns[c] = struct{}{}
		s.wg.Add(1)
		s.mu.Unlock()
		go func() {
			defer s.wg.Done()
			s.handle(c)
			c.Close()
			s.mu.Lock()
			delete(s.conns, c)
			s.mu.Unlock()
		}()
	}
}

func (s *Server) handle(c net.Conn) {
	br := bufio.NewReader(c)
	if s.opts.Plain {
		// A TLS record (handshake type 0x16, version 3.x) on the plain port
		// ends the connection at once, so a client that wrongly tries TLS
		// fails fast instead of having its ClientHello read as sentences.
		if b, err := br.Peek(2); err != nil || (b[0] == 0x16 && b[1] == 0x03) {
			return
		}
	}
	r, w := proto.NewReader(br), proto.NewWriter(c)
	for {
		sen, err := r.ReadSentence()
		if err != nil {
			return
		}
		if sen.Word == "" {
			continue // empty sentences are ignored, as the API docs say
		}
		words := []string{sen.Word}
		for _, p := range sen.List {
			if p.Key == "password" {
				p.Value = "…"
			}
			words = append(words, "="+p.Key+"="+p.Value)
		}
		s.mu.Lock()
		s.commands = append(s.commands, sen.Word)
		s.sentences = append(s.sentences, words)
		s.mu.Unlock()

		rows, known := s.rows[sen.Word]
		switch {
		case sen.Word == "/login" && sen.Map["name"] == s.opts.User && sen.Map["password"] == s.opts.Password:
			err = send(w, "!done")
		case sen.Word == "/login":
			// A failed login ends the session.
			if send(w, "!trap", "=message=invalid user name or password (6)") == nil {
				send(w, "!done")
			}
			return
		case known:
			err = sendRows(w, rows, sen.Map[".proplist"])
		default:
			if err = send(w, "!trap", "=message=no such command"); err == nil {
				err = send(w, "!done")
			}
		}
		if err != nil {
			return
		}
	}
}

// sendRows answers a print. With a proplist ("a,b") only those properties
// are sent, as a router does.
func sendRows(w proto.Writer, rows []map[string]string, proplist string) error {
	var keep []string
	if proplist != "" {
		keep = strings.Split(proplist, ",")
	}
	for _, row := range rows {
		words := []string{"!re"}
		for _, k := range slices.Sorted(maps.Keys(row)) {
			if keep == nil || slices.Contains(keep, k) {
				words = append(words, "="+k+"="+row[k])
			}
		}
		if err := send(w, words...); err != nil {
			return err
		}
	}
	return send(w, "!done")
}

func send(w proto.Writer, words ...string) error {
	w.BeginSentence()
	for _, word := range words {
		w.WriteWord(word)
	}
	return w.EndSentence()
}

// loadOrCreateCert loads the key pair at certFile/keyFile, creating it there
// when missing. With neither set it makes a fresh in-memory certificate.
func loadOrCreateCert(certFile, keyFile string) (*tls.Certificate, error) {
	if certFile == "" && keyFile == "" {
		return newCert()
	}
	if certFile == "" || keyFile == "" {
		return nil, errors.New("routerostest: CertFile and KeyFile must be set together")
	}
	cert, err := tls.LoadX509KeyPair(certFile, keyFile)
	if err == nil {
		return &cert, nil
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("routerostest: load certificate: %w", err)
	}
	fresh, err := newCert()
	if err != nil {
		return nil, err
	}
	der, err := x509.MarshalECPrivateKey(fresh.PrivateKey.(*ecdsa.PrivateKey))
	if err != nil {
		return nil, err
	}
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: fresh.Certificate[0]})
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: der})
	if err := os.WriteFile(keyFile, keyPEM, 0o600); err != nil {
		return nil, fmt.Errorf("routerostest: write key: %w", err)
	}
	if err := os.WriteFile(certFile, certPEM, 0o644); err != nil {
		return nil, fmt.Errorf("routerostest: write certificate: %w", err)
	}
	return fresh, nil
}

// newCert makes a self-signed ECDSA P-256 certificate with CN gnc-test.
func newCert() (*tls.Certificate, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		return nil, err
	}
	now := time.Now()
	tmpl := &x509.Certificate{
		SerialNumber: serial,
		Subject:      pkix.Name{CommonName: "gnc-test"},
		NotBefore:    now.Add(-time.Hour),
		NotAfter:     now.AddDate(10, 0, 0),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		return nil, err
	}
	return &tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}, nil
}
