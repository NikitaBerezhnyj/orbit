package mail

import (
	"bufio"
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"io"
	"log"
	"math/big"
	"mime"
	"mime/quotedprintable"
	"net"
	netmail "net/mail"
	"strings"
	"testing"
	"time"
)

type received struct {
	auth, from, to, data string
}

type fakeServer struct {
	addr     net.Listener
	tlsCfg   *tls.Config
	rejectTo bool
	got      chan received
}

func newServer(t *testing.T, tlsCfg *tls.Config, rejectTo bool) *fakeServer {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s := &fakeServer{addr: l, tlsCfg: tlsCfg, rejectTo: rejectTo, got: make(chan received, 1)}
	t.Cleanup(func() { l.Close() })
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go s.serve(c)
		}
	}()
	return s
}

func (s *fakeServer) config() Config {
	host, port, _ := net.SplitHostPort(s.addr.Addr().String())
	return Config{Host: host, Port: port, User: "user", Pass: "secret", From: "Orbit <noreply@example.com>"}
}

func (s *fakeServer) serve(c net.Conn) {
	defer c.Close()
	var r received
	rd := bufio.NewReader(c)
	reply := func(line string) { io.WriteString(c, line+"\r\n") }
	reply("220 test ESMTP")
	for {
		line, err := rd.ReadString('\n')
		if err != nil {
			return
		}
		line = strings.TrimSpace(line)
		switch cmd := strings.ToUpper(line); {
		case strings.HasPrefix(cmd, "EHLO"):
			if s.tlsCfg != nil {
				if _, ok := c.(*tls.Conn); !ok {
					reply("250-test\r\n250 STARTTLS")
					continue
				}
			}
			reply("250-test\r\n250 AUTH PLAIN")
		case cmd == "STARTTLS":
			reply("220 go ahead")
			tc := tls.Server(c, s.tlsCfg)
			if tc.Handshake() != nil {
				return
			}
			c = tc
			rd = bufio.NewReader(tc)
		case strings.HasPrefix(cmd, "AUTH PLAIN"):
			raw, _ := base64.StdEncoding.DecodeString(strings.Fields(line)[2])
			r.auth = strings.ReplaceAll(string(raw), "\x00", "|")
			if r.auth != "|user|secret" {
				reply("535 bad credentials")
				continue
			}
			reply("235 ok")
		case strings.HasPrefix(cmd, "MAIL FROM:"):
			r.from = line[len("MAIL FROM:"):]
			reply("250 ok")
		case strings.HasPrefix(cmd, "RCPT TO:"):
			if s.rejectTo {
				reply("550 no such user")
				continue
			}
			r.to = line[len("RCPT TO:"):]
			reply("250 ok")
		case cmd == "DATA":
			reply("354 go")
			var b bytes.Buffer
			for {
				l, err := rd.ReadString('\n')
				if err != nil || l == ".\r\n" {
					break
				}
				b.WriteString(l)
			}
			r.data = b.String()
			reply("250 queued")
			s.got <- r
		case cmd == "QUIT":
			reply("221 bye")
			return
		default:
			reply("500 unknown")
		}
	}
}

func selfSigned(t *testing.T) (*tls.Config, *x509.CertPool) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "127.0.0.1"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1")},
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	cert, _ := x509.ParseCertificate(der)
	pool := x509.NewCertPool()
	pool.AddCert(cert)
	return &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}}}, pool
}

func send(t *testing.T, s *fakeServer, m Message, pool *x509.CertPool) (received, error) {
	t.Helper()
	mailer := NewSMTP(s.config())
	if pool != nil {
		mailer.tls.RootCAs = pool
	}
	err := mailer.Send(context.Background(), m)
	select {
	case r := <-s.got:
		return r, err
	default:
		return received{}, err
	}
}

func TestSMTPDeliversMessageWithAuth(t *testing.T) {
	s := newServer(t, nil, false)
	r, err := send(t, s, Message{To: "bob@example.com", Subject: "Привіт", Text: "Reset: https://x/?t=1\nline two ü"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if r.auth != "|user|secret" {
		t.Errorf("auth = %q", r.auth)
	}
	if r.from != "<noreply@example.com>" || r.to != "<bob@example.com>" {
		t.Errorf("envelope from=%q to=%q", r.from, r.to)
	}
	msg, err := netmail.ReadMessage(strings.NewReader(r.data))
	if err != nil {
		t.Fatal(err)
	}
	subj, _ := new(mime.WordDecoder).DecodeHeader(msg.Header.Get("Subject"))
	if subj != "Привіт" {
		t.Errorf("subject = %q", subj)
	}
	if msg.Header.Get("To") != "<bob@example.com>" && !strings.Contains(msg.Header.Get("To"), "bob@example.com") {
		t.Errorf("To = %q", msg.Header.Get("To"))
	}
	body, _ := io.ReadAll(quotedprintable.NewReader(msg.Body))
	if got := strings.TrimSpace(strings.ReplaceAll(string(body), "\r\n", "\n")); got != "Reset: https://x/?t=1\nline two ü" {
		t.Errorf("body = %q", got)
	}
}

func TestSMTPUsesStartTLS(t *testing.T) {
	cfg, pool := selfSigned(t)
	s := newServer(t, cfg, false)
	if _, err := send(t, s, Message{To: "bob@example.com", Subject: "s", Text: "t"}, pool); err != nil {
		t.Fatal(err)
	}
}

func TestSMTPRejectsUntrustedCertificate(t *testing.T) {
	cfg, _ := selfSigned(t)
	s := newServer(t, cfg, false)
	if _, err := send(t, s, Message{To: "bob@example.com", Subject: "s", Text: "t"}, nil); err == nil {
		t.Fatal("expected certificate error")
	}
}

func TestSMTPFailures(t *testing.T) {
	t.Run("bad credentials", func(t *testing.T) {
		s := newServer(t, nil, false)
		cfg := s.config()
		cfg.Pass = "wrong"
		err := NewSMTP(cfg).Send(context.Background(), Message{To: "bob@example.com", Subject: "s", Text: "t"})
		if err == nil || !strings.Contains(err.Error(), "535") {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("recipient rejected", func(t *testing.T) {
		s := newServer(t, nil, true)
		_, err := send(t, s, Message{To: "bob@example.com", Subject: "s", Text: "t"}, nil)
		if err == nil || !strings.Contains(err.Error(), "550") {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("unreachable", func(t *testing.T) {
		l, _ := net.Listen("tcp", "127.0.0.1:0")
		host, port, _ := net.SplitHostPort(l.Addr().String())
		l.Close()
		err := NewSMTP(Config{Host: host, Port: port, From: "a@example.com"}).Send(context.Background(), Message{To: "bob@example.com"})
		if err == nil {
			t.Fatal("expected error")
		}
	})
	t.Run("header injection", func(t *testing.T) {
		s := newServer(t, nil, false)
		_, err := send(t, s, Message{To: "bob@example.com", Subject: "x\r\nBcc: evil@example.com", Text: "t"}, nil)
		if err == nil {
			t.Fatal("expected error")
		}
	})
}

func TestNewSelectsDelivery(t *testing.T) {
	if _, ok := New(Config{Host: "smtp.example.com"}, false).(*SMTP); !ok {
		t.Error("host set must select SMTP")
	}
	if _, ok := New(Config{Host: "smtp.example.com"}, true).(*SMTP); !ok {
		t.Error("host set must select SMTP in development")
	}
	if _, ok := New(Config{}, true).(Log); !ok {
		t.Error("development without SMTP must log")
	}
	if New(Config{}, false) != nil {
		t.Error("production without SMTP must disable mail")
	}
}

func TestLogWritesMessage(t *testing.T) {
	var buf bytes.Buffer
	log.SetOutput(&buf)
	defer log.SetOutput(io.Discard)
	if err := (Log{}).Send(context.Background(), Message{To: "bob@example.com", Subject: "Hi", Text: "token-123"}); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"bob@example.com", "Hi", "token-123"} {
		if !strings.Contains(buf.String(), want) {
			t.Errorf("log missing %q: %s", want, buf.String())
		}
	}
}
