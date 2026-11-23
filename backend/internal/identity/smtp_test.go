package identity

import (
	"bufio"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"io"
	"math/big"
	"net"
	"strings"
	"testing"
	"time"
)

func TestSMTPRequiresTLSAndDeliversRecipientLink(t *testing.T) {
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	template := &x509.Certificate{SerialNumber: big.NewInt(1), DNSNames: []string{"example.com"}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	der, _ := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	parsed, _ := x509.ParseCertificate(der)
	cert := tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}
	roots := x509.NewCertPool()
	roots.AddCert(parsed)
	for _, secure := range []bool{false, true} {
		t.Run(fmt.Sprint(secure), func(t *testing.T) {
			client, server := net.Pipe()
			done := make(chan string, 1)
			go func() {
				defer server.Close()
				reader := bufio.NewReader(server)
				fmt.Fprint(server, "220 localhost SMTP\r\n")
				if _, err := reader.ReadString('\n'); err != nil {
					done <- ""
					return
				}
				if !secure {
					fmt.Fprint(server, "250 localhost\r\n")
					io.Copy(io.Discard, reader)
					done <- ""
					return
				}
				fmt.Fprint(server, "250-localhost\r\n250 STARTTLS\r\n")
				line, _ := reader.ReadString('\n')
				if line != "STARTTLS\r\n" {
					done <- ""
					return
				}
				fmt.Fprint(server, "220 ready\r\n")
				conn := tls.Server(server, &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12})
				defer conn.Close()
				reader = bufio.NewReader(conn)
				reader.ReadString('\n')
				fmt.Fprint(conn, "250 localhost\r\n")
				var received strings.Builder
				for {
					line, err := reader.ReadString('\n')
					if err != nil {
						break
					}
					switch {
					case strings.HasPrefix(line, "MAIL FROM:"), strings.HasPrefix(line, "RCPT TO:"):
						fmt.Fprint(conn, "250 ok\r\n")
					case line == "DATA\r\n":
						fmt.Fprint(conn, "354 go\r\n")
						for {
							s, e := reader.ReadString('\n')
							if e != nil || s == ".\r\n" {
								break
							}
							received.WriteString(s)
						}
						fmt.Fprint(conn, "250 queued\r\n")
					case line == "QUIT\r\n":
						fmt.Fprint(conn, "221 bye\r\n")
						done <- received.String()
						return
					}
				}
				done <- received.String()
			}()
			sender := &SMTPSender{Addr: "example.com:587", From: "robot@example.test", TLSConfig: &tls.Config{RootCAs: roots, ServerName: "example.com", MinVersion: tls.VersionTLS12}, DialContext: func(context.Context, string, string) (net.Conn, error) { return client, nil }}
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			err := sender.Send(ctx, Message{To: "owner@example.test", Subject: "验证邮箱", Text: "https://merchant.test/verify-email?token=only-recipient"})
			if secure && err != nil {
				t.Fatal(err)
			}
			if !secure && err == nil {
				t.Fatal("sent credential through plaintext relay")
			}
			received := <-done
			if secure && (!strings.Contains(received, "only-recipient") || !strings.Contains(received, "To: owner@example.test")) {
				t.Fatal("recipient did not receive link")
			}
		})
	}
}
func TestSMTPRejectsHeaderInjectionBeforeDial(t *testing.T) {
	sender := &SMTPSender{Addr: "example.com:587", From: "robot@example.test", DialContext: func(context.Context, string, string) (net.Conn, error) {
		t.Fatal("invalid mail dialed relay")
		return nil, nil
	}}
	if err := sender.Send(context.Background(), Message{To: "owner@example.test\r\nBcc: victim@example.test", Subject: "test", Text: "x"}); err == nil {
		t.Fatal("header injection accepted")
	}
}
