package config

import "testing"

// Half a mailer is a mistake, not a default: with only the endpoint set,
// registration would look configured and silently send nothing.
func TestValidateRejectsHalfConfiguredSMTP(t *testing.T) {
	base := func() *Config {
		return &Config{Env: "dev", AllowedOrigins: []string{"https://ziflo.id"}}
	}
	onlyAddr := base()
	onlyAddr.SMTPAddr = "mail.ziflo.id:587"
	if err := onlyAddr.Validate(); err == nil {
		t.Fatal("Validate accepted ZIFLO_SMTP_ADDR without ZIFLO_SMTP_FROM")
	}
	onlyFrom := base()
	onlyFrom.SMTPFrom = "no-reply@ziflo.id"
	if err := onlyFrom.Validate(); err == nil {
		t.Fatal("Validate accepted ZIFLO_SMTP_FROM without ZIFLO_SMTP_ADDR")
	}
	badAddr := base()
	badAddr.SMTPAddr = "mail.ziflo.id"
	badAddr.SMTPFrom = "no-reply@ziflo.id"
	if err := badAddr.Validate(); err == nil {
		t.Fatal("Validate accepted an SMTP address without a port")
	}
	complete := base()
	complete.SMTPAddr = "mail.ziflo.id:587"
	complete.SMTPFrom = "no-reply@ziflo.id"
	if err := complete.Validate(); err != nil {
		t.Fatalf("Validate rejected a complete mailer: %v", err)
	}
}

// Verification links must point at the public site, never at a dev default,
// because the link travels in email and is opened on another device.
func TestPrimaryOriginPrefersPublicHTTPS(t *testing.T) {
	cfg := &Config{AllowedOrigins: []string{"http://localhost:3000", "https://ziflo.id"}}
	if got := cfg.PrimaryOrigin(); got != "https://ziflo.id" {
		t.Fatalf("PrimaryOrigin = %q, want https://ziflo.id", got)
	}
	dev := &Config{AllowedOrigins: []string{"http://localhost:3000"}}
	if got := dev.PrimaryOrigin(); got != "http://localhost:3000" {
		t.Fatalf("dev PrimaryOrigin = %q, want the localhost origin", got)
	}
}

// ZIFLO_SMTP_TLS is optional by design: the port already says how to start TLS,
// and an empty value must fall back to it rather than guessing "no TLS".
func TestSMTPImplicitTLSFollowsPortUnlessOverridden(t *testing.T) {
	t.Setenv("ZIFLO_SMTP_TLS", "")
	if !smtpImplicitTLS("mail.ziflo.id:465") {
		t.Fatal("port 465 must imply implicit TLS")
	}
	if smtpImplicitTLS("mail.ziflo.id:587") {
		t.Fatal("port 587 must imply STARTTLS, not implicit TLS")
	}

	t.Setenv("ZIFLO_SMTP_TLS", "implicit")
	if !smtpImplicitTLS("mail.ziflo.id:587") {
		t.Fatal("explicit implicit TLS must win over the port")
	}

	t.Setenv("ZIFLO_SMTP_TLS", "starttls")
	if smtpImplicitTLS("mail.ziflo.id:465") {
		t.Fatal("explicit starttls must win over the port")
	}
}
