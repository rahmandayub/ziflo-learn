// Package mail sends transactional email. One implementation (SMTP) for now,
// behind an interface so handlers can be tested without a mail server.
//
// The only message the product sends today is the email-verification link, so
// the shape is deliberately small: plain text, one recipient, no attachments.
package mail

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/hex"
	"errors"
	"fmt"
	"mime"
	"mime/quotedprintable"
	"net"
	"net/mail"
	"net/smtp"
	"strings"
	"time"
)

// Message is one outbound email. Text is the plain-text body; every provider we
// target renders it as-is.
type Message struct {
	To      string
	Subject string
	Text    string
}

// Sender delivers one message. A non-nil error means the message was not
// accepted by the server, so the caller must not tell the user "sent".
type Sender interface {
	Send(ctx context.Context, m Message) error
}

// SMTPConfig is a submission endpoint: port 465 (implicit TLS) or 587/25 with
// STARTTLS.
type SMTPConfig struct {
	Addr        string
	Username    string
	Password    string
	From        string
	Timeout     time.Duration
	ImplicitTLS bool
}

// SMTPSender submits over SMTP with TLS. Credentials are optional so a local
// relay that trusts the network still works.
type SMTPSender struct {
	cfg  SMTPConfig
	host string
}

// NewSMTP validates the parts that cannot be fixed later: a missing address or
// sender would otherwise only surface when a user tries to sign up.
func NewSMTP(cfg SMTPConfig) (*SMTPSender, error) {
	cfg.Addr = strings.TrimSpace(cfg.Addr)
	cfg.From = strings.TrimSpace(cfg.From)
	cfg.Username = strings.TrimSpace(cfg.Username)
	if cfg.Addr == "" {
		return nil, errors.New("mail: SMTP address is required")
	}
	if cfg.From == "" {
		return nil, errors.New("mail: From address is required")
	}
	host, _, err := net.SplitHostPort(cfg.Addr)
	if err != nil {
		return nil, fmt.Errorf("mail: SMTP address %q: %w", cfg.Addr, err)
	}
	if _, err := mail.ParseAddress(cfg.From); err != nil {
		return nil, fmt.Errorf("mail: From %q: %w", cfg.From, err)
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = 15 * time.Second
	}
	return &SMTPSender{cfg: cfg, host: host}, nil
}

// Send submits one message and closes the connection. Every network step is
// bounded by Timeout, and the context aborts a send in flight.
func (s *SMTPSender) Send(ctx context.Context, m Message) error {
	if strings.TrimSpace(m.To) == "" {
		return errors.New("mail: recipient is required")
	}
	deadline := time.Now().Add(s.cfg.Timeout)
	conn, err := (&net.Dialer{Timeout: s.cfg.Timeout, Deadline: deadline}).DialContext(ctx, "tcp", s.cfg.Addr)
	if err != nil {
		return fmt.Errorf("mail: dial %s: %w", s.cfg.Addr, err)
	}
	defer conn.Close()
	if err := conn.SetDeadline(deadline); err != nil {
		return fmt.Errorf("mail: deadline: %w", err)
	}

	implicit := s.cfg.ImplicitTLS || strings.HasSuffix(s.cfg.Addr, ":465")
	if implicit {
		tlsConn := tls.Client(conn, &tls.Config{ServerName: s.host, MinVersion: tls.VersionTLS12})
		if err := tlsConn.HandshakeContext(ctx); err != nil {
			return fmt.Errorf("mail: tls handshake: %w", err)
		}
		conn = tlsConn
	} else if err := ctx.Err(); err != nil {
		return err
	}

	c, err := smtp.NewClient(conn, s.host)
	if err != nil {
		return fmt.Errorf("mail: greeting: %w", err)
	}
	defer func() { _ = c.Close() }()

	if !implicit {
		if ok, _ := c.Extension("STARTTLS"); ok {
			if err := c.StartTLS(&tls.Config{ServerName: s.host, MinVersion: tls.VersionTLS12}); err != nil {
				return fmt.Errorf("mail: starttls: %w", err)
			}
		} else if s.cfg.Username != "" && !isLoopbackHost(s.host) {
			// Credentials must never cross a plaintext connection to a remote
			// host. Loopback is exempt for the same reason net/smtp's PlainAuth
			// exempts it: there is no network to eavesdrop on.
			return errors.New("mail: server does not offer STARTTLS; refusing to send credentials")
		}
	}

	if s.cfg.Username != "" {
		if err := c.Auth(smtp.PlainAuth("", s.cfg.Username, s.cfg.Password, s.host)); err != nil {
			return fmt.Errorf("mail: auth: %w", err)
		}
	}

	from, err := mail.ParseAddress(s.cfg.From)
	if err != nil {
		return fmt.Errorf("mail: From %q: %w", s.cfg.From, err)
	}
	if err := c.Mail(from.Address); err != nil {
		return fmt.Errorf("mail: mail from: %w", err)
	}
	if err := c.Rcpt(m.To); err != nil {
		return fmt.Errorf("mail: rcpt %s: %w", m.To, err)
	}
	wc, err := c.Data()
	if err != nil {
		return fmt.Errorf("mail: data: %w", err)
	}
	if _, err := wc.Write(buildMessage(s.cfg.From, m)); err != nil {
		_ = wc.Close()
		return fmt.Errorf("mail: write body: %w", err)
	}
	if err := wc.Close(); err != nil {
		return fmt.Errorf("mail: finish body: %w", err)
	}
	if err := c.Quit(); err != nil {
		return fmt.Errorf("mail: quit: %w", err)
	}
	return nil
}

// buildMessage renders an RFC 5322 message. The body is quoted-printable so
// UTF-8 copy survives 7-bit transports; net/smtp's dot writer handles line
// endings and dot stuffing.
func buildMessage(from string, m Message) []byte {
	var b bytes.Buffer
	writeHeader(&b, "From", from)
	writeHeader(&b, "To", m.To)
	writeHeader(&b, "Subject", encodeHeader(m.Subject))
	writeHeader(&b, "Date", time.Now().UTC().Format(time.RFC1123Z))
	writeHeader(&b, "Message-ID", fmt.Sprintf("<%s@ziflo>", randomID()))
	writeHeader(&b, "MIME-Version", "1.0")
	writeHeader(&b, "Content-Type", "text/plain; charset=utf-8")
	writeHeader(&b, "Content-Transfer-Encoding", "quoted-printable")
	writeHeader(&b, "Auto-Submitted", "auto-generated")
	b.WriteString("\r\n")
	qp := quotedprintable.NewWriter(&b)
	_, _ = qp.Write([]byte(m.Text))
	_ = qp.Close()
	return b.Bytes()
}

func writeHeader(b *bytes.Buffer, name, value string) {
	// Fold nothing: Go's message readers and every provider accept long
	// headers, and folding is where encoding bugs hide.
	b.WriteString(name)
	b.WriteString(": ")
	b.WriteString(value)
	b.WriteString("\r\n")
}

// encodeHeader leaves ASCII alone and Q-encodes anything else, which is the
// only form a subject with non-ASCII text may appear in.
func encodeHeader(value string) string {
	for _, r := range value {
		if r > 127 {
			return mime.QEncoding.Encode("utf-8", value)
		}
	}
	return value
}

// isLoopbackHost reports whether host names this machine, where plaintext SMTP
// is used by test doubles and local relays.
func isLoopbackHost(host string) bool {
	h := strings.TrimSuffix(strings.TrimPrefix(host, "["), "]")
	if strings.EqualFold(h, "localhost") {
		return true
	}
	ip := net.ParseIP(h)
	return ip != nil && ip.IsLoopback()
}

func randomID() string {
	buf := make([]byte, 12)
	if _, err := rand.Read(buf); err != nil {
		return fmt.Sprintf("%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(buf)
}
