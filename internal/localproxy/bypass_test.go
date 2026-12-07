package localproxy

import (
	"strings"
	"testing"
)

func TestNormalizeBypass(t *testing.T) {
	for _, tt := range []struct {
		scope       BypassScope
		input, want string
	}{
		{TerminalBypass, " Foo.test, \nfoo.test\r\n .corp,10.1.2.3/8,2001:0db8::1", "foo.test,.corp,10.0.0.0/8,2001:db8::1"},
		{SystemBypass, "*.local,localhost", "*.local,localhost"},
		{TerminalBypass, "*", "*"},
		{TerminalBypass, "*.local", ".local"},
	} {
		got, err := NormalizeBypass(tt.scope, tt.input)
		if err != nil || got != tt.want {
			t.Fatalf("got %q, %v; want %q", got, err, tt.want)
		}
	}
	for _, input := range []string{"https://user:secret@example.org", "10.0.0.1/82", "<local>", "*..local", "256.1.2.3", "a..b", "a$(id)", "a b", "host:80"} {
		if _, err := NormalizeBypass(TerminalBypass, input); err == nil || strings.Contains(err.Error(), "secret") {
			t.Fatalf("unexpected validation result for %q: %v", input, err)
		}
	}
	got, hidden := DisplayBypass("local,https://secret/path,user@host,user:secret,/config/secret,local")
	if got != "local" || !hidden {
		t.Fatalf("display %q, hidden %v", got, hidden)
	}
}
