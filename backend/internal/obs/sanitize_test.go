package obs

import "testing"

// Attacker-controlled values reach plain-text log lines. Control characters
// must never survive, or a newline forges a second log record.
func TestSanitizeField(t *testing.T) {
	cases := []struct {
		in   string
		max  int
		want string
	}{
		{"a\nb", 64, "a b"},
		{"a\r\nb", 64, "a b"},
		{"a\x00\x01b", 64, "a b"},
		{"a\tb", 64, "a b"},
		{"  padded  ", 64, "padded"},
		{"abcdef", 3, "abc"},
		{"abcdef", 0, ""},
		{"", 10, ""},
	}
	for _, c := range cases {
		if got := SanitizeField(c.in, c.max); got != c.want {
			t.Errorf("SanitizeField(%q, %d) = %q, want %q", c.in, c.max, got, c.want)
		}
	}
}
