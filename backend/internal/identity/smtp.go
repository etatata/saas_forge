package identity

import (
	"context"
	"crypto/tls"
	"fmt"
	"mime"
	"net"
	"net/smtp"
	"strings"
	"time"
)

// SMTPSender requires a certificate-verified STARTTLS relay before sending any
// recipient, credential or message content. Delivery errors are never logged here.
type SMTPSender struct {
	Addr, From, Username, Password string
	TLSConfig                      *tls.Config
	DialContext                    func(context.Context, string, string) (net.Conn, error)
}

func (s *SMTPSender) Send(ctx context.Context, message Message) error {
	from, e := normalizedEmail(s.From)
	if e != nil {
		return ErrInvalid
	}
	to, e := normalizedEmail(message.To)
	if e != nil || strings.ContainsAny(message.Subject, "\r\n") {
		return ErrInvalid
	}
	host, _, e := net.SplitHostPort(s.Addr)
	if e != nil || host == "" {
		return ErrInvalid
	}
	dial := s.DialContext
	if dial == nil {
		d := &net.Dialer{Timeout: 10 * time.Second}
		dial = d.DialContext
	}
	conn, e := dial(ctx, "tcp", s.Addr)
	if e != nil {
		return ErrDelivery
	}
	defer conn.Close()
	deadline := time.Now().Add(20 * time.Second)
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}
	if e = conn.SetDeadline(deadline); e != nil {
		return ErrDelivery
	}
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	client, e := smtp.NewClient(conn, host)
	if e != nil {
		return ErrDelivery
	}
	defer client.Close()
	if ok, _ := client.Extension("STARTTLS"); !ok {
		return ErrDelivery
	}
	config := &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12}
	if s.TLSConfig != nil {
		config = s.TLSConfig.Clone()
		config.ServerName = host
		config.InsecureSkipVerify = false
		if config.MinVersion < tls.VersionTLS12 {
			config.MinVersion = tls.VersionTLS12
		}
	}
	if e = client.StartTLS(config); e != nil {
		return ErrDelivery
	}
	if s.Username != "" {
		if e = client.Auth(smtp.PlainAuth("", s.Username, s.Password, host)); e != nil {
			return ErrDelivery
		}
	}
	if e = client.Mail(from); e != nil {
		return ErrDelivery
	}
	if e = client.Rcpt(to); e != nil {
		return ErrDelivery
	}
	writer, e := client.Data()
	if e != nil {
		return ErrDelivery
	}
	body := strings.ReplaceAll(strings.ReplaceAll(message.Text, "\r\n", "\n"), "\n", "\r\n")
	_, e = fmt.Fprintf(writer, "From: %s\r\nTo: %s\r\nSubject: %s\r\nMIME-Version: 1.0\r\nContent-Type: text/plain; charset=UTF-8\r\nContent-Transfer-Encoding: 8bit\r\n\r\n%s\r\n", from, to, mime.QEncoding.Encode("UTF-8", message.Subject), body)
	if e != nil {
		return ErrDelivery
	}
	if e = writer.Close(); e != nil {
		return ErrDelivery
	}
	// DATA acknowledgement is the delivery result; QUIT failure must not duplicate mail.
	_ = client.Quit()
	return nil
}
