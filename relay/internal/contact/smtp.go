// Package contact sends access requests to one operator-configured inbox.
package contact

import (
	"context"
	"crypto/tls"
	"encoding/base64"
	"fmt"
	"net"
	"net/mail"
	"net/smtp"
	"os"
	"strings"
	"time"
)

type Sender interface {
	Send(context.Context, string, string) error
}
type SMTP struct{ Addr, From, To, Username, Password string }

func FromEnv() (*SMTP, error) {
	s := &SMTP{Addr: os.Getenv("WAKEBOX_SMTP_ADDR"), From: os.Getenv("WAKEBOX_SMTP_FROM"), To: os.Getenv("WAKEBOX_CONTACT_TO"), Username: os.Getenv("WAKEBOX_SMTP_USER"), Password: os.Getenv("WAKEBOX_SMTP_PASSWORD")}
	if s.Addr == "" && s.From == "" && s.To == "" {
		return nil, nil
	}
	if err := s.Validate(); err != nil {
		return nil, err
	}
	return s, nil
}

func ValidAddress(value string) bool {
	if len(value) > 254 || strings.ContainsAny(value, "\r\n") {
		return false
	}
	a, err := mail.ParseAddress(value)
	return err == nil && a.Address == value && strings.Contains(value, "@")
}

func (s *SMTP) Validate() error {
	host, port, err := net.SplitHostPort(s.Addr)
	if err != nil || host == "" || (port != "465" && port != "587") {
		return fmt.Errorf("SMTP requires host:465 or host:587")
	}
	if !ValidAddress(s.From) || !ValidAddress(s.To) {
		return fmt.Errorf("SMTP sender and contact recipient must be mailbox addresses")
	}
	if (s.Username == "") != (s.Password == "") {
		return fmt.Errorf("SMTP username and password must be configured together")
	}
	return nil
}

func (s *SMTP) Send(ctx context.Context, replyTo, message string) error {
	if err := s.Validate(); err != nil {
		return err
	}
	if !ValidAddress(replyTo) {
		return fmt.Errorf("invalid reply address")
	}
	host, port, _ := net.SplitHostPort(s.Addr)
	dialer := net.Dialer{Timeout: 10 * time.Second}
	conn, err := dialer.DialContext(ctx, "tcp", s.Addr)
	if err != nil {
		return err
	}
	defer conn.Close()
	deadline := time.Now().Add(30 * time.Second)
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}
	conn.SetDeadline(deadline)
	rawConn := conn
	stop := context.AfterFunc(ctx, func() { rawConn.Close() })
	defer stop()
	tlsConfig := &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12}
	if port == "465" {
		conn = tls.Client(conn, tlsConfig)
	}
	c, err := smtp.NewClient(conn, host)
	if err != nil {
		return err
	}
	defer c.Close()
	if port == "587" {
		if err = c.StartTLS(tlsConfig); err != nil {
			return err
		}
	}
	if s.Username != "" {
		if err = c.Auth(smtp.PlainAuth("", s.Username, s.Password, host)); err != nil {
			return err
		}
	}
	if err = c.Mail(s.From); err != nil {
		return err
	}
	if err = c.Rcpt(s.To); err != nil {
		return err
	}
	w, err := c.Data()
	if err != nil {
		return err
	}
	encoded := base64.StdEncoding.EncodeToString([]byte("WakeBox access request\n\nReply to: " + replyTo + "\n\n" + message + "\n"))
	var body strings.Builder
	for len(encoded) > 76 {
		body.WriteString(encoded[:76] + "\r\n")
		encoded = encoded[76:]
	}
	body.WriteString(encoded + "\r\n")
	_, err = fmt.Fprintf(w, "From: %s\r\nTo: %s\r\nReply-To: %s\r\nSubject: WakeBox access request\r\nMIME-Version: 1.0\r\nContent-Type: text/plain; charset=UTF-8\r\nContent-Transfer-Encoding: base64\r\n\r\n%s", s.From, s.To, replyTo, body.String())
	if err != nil {
		return err
	}
	return w.Close()
}
