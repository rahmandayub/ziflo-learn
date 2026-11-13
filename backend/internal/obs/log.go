// Package obs owns every observability sink in the backend: log formatting,
// redaction, truncation and correlation. Business packages inject a Logger and
// emit semantic events; they never format log lines themselves
// (docs/DEBUGGING-STANDARDS.md LOG-17, DEC-3).
package obs

import (
	"io"
	"log/slog"
	"os"
	"regexp"
	"strings"
	"unicode"
)

// ServiceName identifies this process in a shared log store (LOG-2).
const ServiceName = "ziflo-backend"

// maxStringLen bounds free-form values so one bad field cannot flood a store
// (LOG-16).
const maxStringLen = 200

// deniedKeys are dropped at the sink regardless of call site (LOG-9, LOG-11).
// Call-site discipline alone has already failed once, so this is the backstop.
var deniedKeys = map[string]struct{}{
	"text": {}, "transcript": {}, "original": {}, "corrected": {},
	"corrected_full": {}, "rule": {}, "why_wrong": {},
	"audio": {}, "data": {}, "payload": {}, "base64": {},
	"api_key": {}, "key": {}, "authorization": {}, "token": {},
	"handle": {}, "prompt": {}, "system_instruction": {},
	"inline_data": {}, "message_text": {}, "topic": {},
	// `message` carries provider prose or a transcript depending on the frame;
	// it is never safe to log. The human sentence is `msg`, which is allowed.
	"message": {},
}

// deniedStems catch camelCase compounds such as audioBytes or base64Str.
var deniedStems = []string{"base64", "transcript", "payload", "apikey", "audiobytes", "pcm"}

// redacted replaces a denied value. The key is kept so the record still shows
// that a field was suppressed, which is useful when debugging the redaction.
const redacted = "[REDACTED]"

// secretPattern matches credentials embedded in URLs and headers. Free-form
// strings (error text, panic values) are not covered by the deny-list because
// they have no key to match, so they pass through this scrubber instead.
var secretPattern = regexp.MustCompile(`(?i)(key|token|api_key|authorization)=[^&\s"']+`)

// bareKeyPattern matches a bare Gemini API key with no `key=` prefix
// (AIz... 35 chars). Real keys are long; the floor avoids matching words
// like "authorized". Test fixtures use short placeholders (AIzaSECRET),
// which this deliberately does not match -- the repo grep script covers
// those separately.
var bareKeyPattern = regexp.MustCompile(`AIza[0-9A-Za-z_-]{20,}`)

// RedactSecrets strips credentials from a free-form string.
func RedactSecrets(s string) string {
	s = secretPattern.ReplaceAllString(s, "$1=[REDACTED]")
	return bareKeyPattern.ReplaceAllString(s, "[REDACTED_API_KEY]")
}

// SanitizeField makes one attacker-controlled value safe to embed in a
// plain-text log line: control characters (including CR/LF, which would forge
// a second record) become spaces, runs of spaces collapse, and the result is
// bounded to max runes.
func SanitizeField(s string, max int) string {
	if max <= 0 {
		return ""
	}
	var b strings.Builder
	b.Grow(len(s))
	written, pendingSpace := 0, false
	for _, r := range s {
		if unicode.IsControl(r) || r == ' ' || r == '\t' {
			pendingSpace = b.Len() > 0
			continue
		}
		if written >= max {
			break
		}
		if pendingSpace {
			b.WriteRune(' ')
			pendingSpace = false
		}
		b.WriteRune(r)
		written++
	}
	return b.String()
}

// Logger is the backend's logging surface. It wraps slog so callers get a small
// API and tests can swap the sink without touching call sites.
type Logger struct {
	l *slog.Logger
}

// NewLogger builds the process-wide logger. debug drives the minimum level:
// verbose output is opt-in (LOG-13).
func NewLogger(debug bool) *Logger {
	return NewLoggerWithWriter(os.Stdout, debug)
}

// NewLoggerWithWriter is the test seam: same handler, caller-owned writer.
func NewLoggerWithWriter(w io.Writer, debug bool) *Logger {
	level := slog.LevelInfo
	if debug {
		level = slog.LevelDebug
	}
	h := slog.NewJSONHandler(w, &slog.HandlerOptions{
		Level:       level,
		ReplaceAttr: sanitize,
	})
	return &Logger{l: slog.New(h).With(slog.String("service", ServiceName))}
}

// sanitize enforces redaction and truncation on every attribute before it is
// written, including attributes nested in groups. Denied keys are dropped;
// every other free-form string value is scrubbed for embedded credentials,
// because error text and provider prose have no key to match but can still
// carry `key=...` material.
func sanitize(_ []string, a slog.Attr) slog.Attr {
	if isDenied(a.Key) {
		return slog.String(a.Key, redacted)
	}
	if a.Value.Kind() == slog.KindString {
		if scrubbed := RedactSecrets(a.Value.String()); scrubbed != a.Value.String() {
			return slog.String(a.Key, scrubbed)
		}
	}
	return a
}

// isDenied reports whether a key carries a payload. The terminal segment is
// what matters: msg.data is the audio payload, data.Status is a safe enum.
func isDenied(key string) bool {
	k := strings.ToLower(key)
	if i := strings.LastIndexByte(k, '.'); i >= 0 {
		k = k[i+1:]
	}
	if _, bad := deniedKeys[k]; bad {
		return true
	}
	for _, stem := range deniedStems {
		if strings.HasPrefix(k, stem) {
			return true
		}
	}
	return false
}

// WithSession returns a logger that stamps the correlation id on every record.
func (l *Logger) WithSession(id string) *Logger {
	return &Logger{l: l.l.With(slog.String("session_id", id))}
}

// With returns a logger with additional bound attributes.
func (l *Logger) With(args ...any) *Logger {
	return &Logger{l: l.l.With(args...)}
}

// Debug is per-frame or per-chunk detail; dropped unless debug is enabled.
func (l *Logger) Debug(event string, args ...any) { l.emit(slog.LevelDebug, event, args) }

// Info is a bounded lifecycle transition.
func (l *Logger) Info(event string, args ...any) { l.emit(slog.LevelInfo, event, args) }

// Warn is a self-corrected or degraded condition.
func (l *Logger) Warn(event string, args ...any) { l.emit(slog.LevelWarn, event, args) }

// Error is a failed user-visible outcome or a violated invariant.
func (l *Logger) Error(event string, args ...any) { l.emit(slog.LevelError, event, args) }

// emit writes one record. The event name is a queryable field (LOG-2); msg is
// a human sentence. Keeping them separate is what makes the catalog stable.
func (l *Logger) emit(level slog.Level, event string, args []any) {
	l.l.Log(nil, level, event, append([]any{"event", event}, truncate(args)...)...)
}

// truncate bounds free-form string arguments (key, value pairs) and appends a
// single `truncated=true` flag when anything was cut. It runs before the sink,
// so the record stays flat; the sink still redacts denied keys afterwards.
func truncate(args []any) []any {
	cut := false
	out := make([]any, len(args))
	copy(out, args)
	for i := 0; i+1 < len(out); i += 2 {
		s, ok := out[i+1].(string)
		if !ok || len(s) <= maxStringLen {
			continue
		}
		out[i+1] = s[:maxStringLen]
		cut = true
	}
	if cut {
		out = append(out, "truncated", true)
	}
	return out
}

// Noop returns a logger that discards everything. Tests use it so behavior
// assertions are not coupled to log formatting (DEC-5).
func Noop() *Logger {
	return NewLoggerWithWriter(io.Discard, false)
}
