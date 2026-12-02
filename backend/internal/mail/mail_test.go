package mail

import (
	"bufio"
	"context"
	"encoding/base64"
	"io"
	"mime/quotedprintable"
	"net"
	"strings"
	"testing"
	"time"
)

// fakeSMTP is a one-connection SMTP server good enough to prove what the
// sender actually put on the wire: greeting, EHLO, AUTH, MAIL/RCPT, DATA.
type fakeSMTP struct {
	addr     string
	authUser string
	authPass string
	reject   string // if non-empty, RCPT TO answers 550 and the address is unused
}

func startFakeSMTP(t *testing.T, authUser, authPass, rejectRcpt string) (*fakeSMTP, <-chan string) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	f := &fakeSMTP{addr: ln.Addr().String(), authUser: authUser, authPass: authPass, reject: rejectRcpt}
	data := make(chan string, 1)

	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		rw := bufio.NewReadWriter(bufio.NewReader(conn), bufio.NewWriter(conn))
		write := func(line string) {
			_, _ = rw.WriteString(line + "\r\n")
			_ = rw.Flush()
		}
		write("220 fake ESMTP ready")
		var authed bool
		for {
			line, err := rw.ReadString('\n')
			if err != nil {
				return
			}
			line = strings.TrimRight(line, "\r\n")
			verb := strings.ToUpper(line)
			switch {
			case strings.HasPrefix(verb, "EHLO"), strings.HasPrefix(verb, "HELO"):
				_, _ = rw.WriteString("250-fake\r\n250-AUTH PLAIN\r\n250 8BITMIME\r\n")
				_ = rw.Flush()
			case strings.HasPrefix(verb, "AUTH PLAIN "):
				payload := strings.TrimSpace(line[len("AUTH PLAIN "):])
				raw, decErr := base64.StdEncoding.DecodeString(payload)
				if decErr != nil {
					write("501 bad base64")
					continue
				}
				// PLAIN is \x00user\x00pass
				parts := strings.Split(string(raw), "\x00")
				if len(parts) == 3 && parts[1] == f.authUser && parts[2] == f.authPass {
					authed = true
					write("235 2.7.0 accepted")
					continue
				}
				write("535 5.7.8 bad credentials")
			case strings.HasPrefix(verb, "AUTH LOGIN"):
				write("504 5.5.4 only PLAIN here")
			case strings.HasPrefix(verb, "MAIL FROM"):
				if !authed {
					write("530 5.7.0 auth required")
					continue
				}
				write("250 2.1.0 ok")
			case strings.HasPrefix(verb, "RCPT TO"):
				if f.reject != "" && strings.Contains(line, f.reject) {
					write("550 5.1.1 no such user")
					continue
				}
				write("250 2.1.5 ok")
			case verb == "DATA":
				write("354 end with . on a line")
				var body strings.Builder
				for {
					dl, dErr := rw.ReadString('\n')
					if dErr != nil {
						return
					}
					if dl == ".\r\n" || dl == ".\n" {
						break
					}
					body.WriteString(dl)
				}
				data <- body.String()
				write("250 2.0.0 queued")
			case strings.HasPrefix(verb, "QUIT"):
				write("221 bye")
				return
			default:
				write("502 5.5.2 unimplemented")
			}
		}
	}()
	return f, data
}

// The sender has to put three things on the wire for an activation link to be
// deliverable: authenticated SMTP, the recipient the caller asked for, and the
// link itself inside the body.
func TestSMTPSenderDeliversVerificationLink(t *testing.T) {
	fake, data := startFakeSMTP(t, "ziflo-mailer", "s3cret", "")
	sender, err := NewSMTP(SMTPConfig{
		Addr:     fake.addr,
		Username: "ziflo-mailer",
		Password: "s3cret",
		From:     "Ziflo <no-reply@ziflo.id>",
		Timeout:  5 * time.Second,
	})
	if err != nil {
		t.Fatalf("NewSMTP: %v", err)
	}
	link := "https://ziflo.id/auth/verify-email?token=abc123"
	err = sender.Send(context.Background(), Message{
		To:      "learner@example.com",
		Subject: "Verify your Ziflo email",
		Text:    "Confirm your address: " + link,
	})
	if err != nil {
		t.Fatalf("Send: %v", err)
	}
	select {
	case body := <-data:
		for _, want := range []string{"To: learner@example.com", "Subject: Verify your Ziflo email"} {
			if !strings.Contains(body, want) {
				t.Fatalf("message headers missing %q; got:\n%s", want, body)
			}
		}
		// The body is quoted-printable on the wire, so decode it the way a mail
		// client does before asserting the link survived intact.
		parts := strings.SplitN(body, "\r\n\r\n", 2)
		if len(parts) != 2 {
			t.Fatalf("message has no body separator; got:\n%s", body)
		}
		decoded, err := io.ReadAll(quotedprintable.NewReader(strings.NewReader(parts[1])))
		if err != nil {
			t.Fatalf("decode quoted-printable: %v", err)
		}
		if !strings.Contains(string(decoded), link) {
			t.Fatalf("decoded body missing %q; got:\n%s", link, decoded)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("server never received DATA")
	}
}

// A rejected recipient must surface as an error: silently reporting success
// would leave a user waiting for a link that was never queued.
func TestSMTPSenderReportsRejectedRecipient(t *testing.T) {
	fake, _ := startFakeSMTP(t, "ziflo-mailer", "s3cret", "nobody@example.com")
	sender, err := NewSMTP(SMTPConfig{
		Addr:     fake.addr,
		Username: "ziflo-mailer",
		Password: "s3cret",
		From:     "no-reply@ziflo.id",
		Timeout:  5 * time.Second,
	})
	if err != nil {
		t.Fatalf("NewSMTP: %v", err)
	}
	if err := sender.Send(context.Background(), Message{
		To: "nobody@example.com", Subject: "x", Text: "y",
	}); err == nil {
		t.Fatal("Send returned nil for a 550 recipient")
	}
}

// Half a configuration must fail at construction, not at signup time.
func TestNewSMTPRequiresAddrAndFrom(t *testing.T) {
	if _, err := NewSMTP(SMTPConfig{From: "no-reply@ziflo.id"}); err == nil {
		t.Fatal("NewSMTP accepted an empty Addr")
	}
	if _, err := NewSMTP(SMTPConfig{Addr: "127.0.0.1:2525"}); err == nil {
		t.Fatal("NewSMTP accepted an empty From")
	}
}
