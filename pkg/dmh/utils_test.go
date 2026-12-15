package dmh

import (
	"strings"
	"testing"
	"time"
)

func TestIsBlankString(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want bool
	}{
		{"empty", "", true},
		{"space", " ", true},
		{"mixed whitespace", "\t\r\n", true},
		{"padded value", " a ", false},
		{"value", "a", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := isBlankString(tt.in); got != tt.want {
				t.Fatalf("isBlankString(%q) = %v, want %v", tt.in, got, tt.want)
			}
		})
	}
}

func TestExtractHostAndPort(t *testing.T) {
	tests := []struct {
		name        string
		in          string
		wantHost    string
		wantPort    string
		wantHasPort bool
	}{
		{"empty", "", "", "", false},
		{"hostname", "localhost", "localhost", "", false},
		{"hostname with port", "localhost:5236", "localhost", "5236", true},
		{"ipv4", "127.0.0.1", "127.0.0.1", "", false},
		{"ipv4 with port", "127.0.0.1:5236", "127.0.0.1", "5236", true},
		{"whole ipv6", "2001:db8::1", "2001:db8::1", "", false},
		{"bracketed ipv6 with port", "[2001:db8::1]:5236", "2001:db8::1", "5236", true},
		{"bracketed ipv6", "[2001:db8::1]", "[2001:db8::1]", "", false},
		{"bracketed ipv6 empty port", "[::1]:", "::1", "", true},
		{"non-numeric port single colon", "host:abc", "host", "abc", true},
		{"multiple colons non-numeric", "a:b:c", "a:b:c", "", false},
		{"multiple colons numeric tail", "a:1:c", "a:1:c", "", false},
		{"trailing colon", "a:b:", "a:b:", "", false},
		{"port with leading space", "host: 5236", "host", " 5236", true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			host, port, hasPort := extractHostAndPort(tt.in)
			if host != tt.wantHost || port != tt.wantPort || hasPort != tt.wantHasPort {
				t.Fatalf("extractHostAndPort(%q) = (%q, %q, %v), want (%q, %q, %v)",
					tt.in, host, port, hasPort, tt.wantHost, tt.wantPort, tt.wantHasPort)
			}
		})
	}
}

func TestParseSingleHostPort(t *testing.T) {
	tests := []struct {
		name        string
		in          string
		defaultPort int
		wantValid   bool
		want        DMAddress
	}{
		{"empty", "", 5236, false, invalidAddress},
		{"whitespace", "   ", 5236, false, invalidAddress},
		{"hostname default port", "localhost", 5236, true, mustNewDMAddress("localhost", 5236)},
		{"hostname explicit port", "localhost:1234", 5236, true, mustNewDMAddress("localhost", 1234)},
		{"hostname trimmed", "  localhost:5236  ", 5236, true, mustNewDMAddress("localhost", 5236)},
		{"zero default port", "localhost", 0, false, invalidAddress},
		{"negative default port", "localhost", -1, false, invalidAddress},
		{"default port too large", "localhost", 70000, false, invalidAddress},
		{"ipv4", "127.0.0.1", 5236, true, mustNewDMAddress("127.0.0.1", 5236)},
		{"ipv4 with port", "127.0.0.1:5236", 5236, true, mustNewDMAddress("127.0.0.1", 5236)},
		{"bare ipv6", "::1", 5236, true, mustNewDMAddress("::1", 5236)},
		// "::1:5236" is itself a valid IPv6 address; the numeric tail is not a port
		{"bare ipv6 numeric tail", "::1:5236", 5236, true, mustNewDMAddress("::1:5236", 5236)},
		{"bracketed ipv6", "[::1]:5236", 5236, true, mustNewDMAddress("::1", 5236)},
		{"bracketed ipv6 no port", "[::1]", 5236, false, invalidAddress},
		{"bracketed ipv6 bad port", "[::1]:abc", 5236, false, invalidAddress},
		{"bracketed ipv6 zero port", "[::1]:0", 5236, false, invalidAddress},
		{"bracketed ipv6 empty port", "[::1]:", 5236, false, invalidAddress},
		{"port max", "host:65535", 5236, true, mustNewDMAddress("host", 65535)},
		{"port too large", "host:65536", 5236, false, invalidAddress},
		{"port zero", "host:0", 5236, false, invalidAddress},
		{"port negative", "host:-1", 5236, false, invalidAddress},
		{"unix socket not accepted", "unix:/tmp/x.sock", 5236, false, invalidAddress},
		{"uppercase hostname", "LOCALHOST", 5236, true, mustNewDMAddress("LOCALHOST", 5236)},
		{"trailing dot hostname", "example.com.", 5236, true, mustNewDMAddress("example.com.", 5236)},
		{"leading hyphen label", "-a", 5236, false, invalidAddress},
		{"empty label", "a..b", 5236, false, invalidAddress},
		{"label too long", strings.Repeat("a", 64), 5236, false, invalidAddress},
		{"embedded spaces", "bad host", 5236, false, invalidAddress},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			valid, addr := parseSingleHostPort(tt.in, tt.defaultPort)
			if valid != tt.wantValid {
				t.Fatalf("parseSingleHostPort(%q, %d) valid = %v, want %v", tt.in, tt.defaultPort, valid, tt.wantValid)
			}
			if addr != tt.want {
				t.Fatalf("parseSingleHostPort(%q, %d) = %+v, want %+v", tt.in, tt.defaultPort, addr, tt.want)
			}
		})
	}
}

func TestParsePortNumber(t *testing.T) {
	tests := []struct {
		name    string
		in      string
		want    int
		wantErr bool
	}{
		{"valid", "5236", 5236, false},
		{"zero", "0", 0, false},
		{"negative", "-1", -1, false},
		{"non-numeric", "abc", invalidPort, true},
		{"empty", "", invalidPort, true},
		{"leading space", " 5236", invalidPort, true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := parsePortNumber(tt.in)
			if (err != nil) != tt.wantErr {
				t.Fatalf("parsePortNumber(%q) error = %v, wantErr %v", tt.in, err, tt.wantErr)
			}
			if got != tt.want {
				t.Fatalf("parsePortNumber(%q) = %d, want %d", tt.in, got, tt.want)
			}
		})
	}
}

func TestIsValidPort(t *testing.T) {
	tests := []struct {
		port int
		want bool
	}{
		{-1, false},
		{0, false},
		{1, true},
		{65535, true},
		{65536, false},
	}

	for _, tt := range tests {
		if got := isValidPort(tt.port); got != tt.want {
			t.Fatalf("isValidPort(%d) = %v, want %v", tt.port, got, tt.want)
		}
	}
}

func TestDetermineAddressType(t *testing.T) {
	tests := []struct {
		name      string
		in        string
		wantType  AddrType
		wantValid bool
	}{
		{"ipv4", "127.0.0.1", AddrTypeIPv4, true},
		{"ipv6", "::1", AddrTypeIPv6, true},
		{"ipv4-mapped ipv6", "::ffff:127.0.0.1", AddrTypeIPv6, true},
		{"hostname", "localhost", AddrTypeHostname, true},
		{"domain", "my-host.example.com", AddrTypeHostname, true},
		{"empty", "", AddrTypeInvalid, false},
		{"embedded space", "a b", AddrTypeInvalid, false},
		{"uppercase", "A.B", AddrTypeHostname, true},
		{"empty label", "a..b", AddrTypeInvalid, false},
		{"leading hyphen", "-a", AddrTypeInvalid, false},
		{"unix prefix", "unix:/x", AddrTypeInvalid, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gotType, gotValid := determineAddressType(tt.in)
			if gotType != tt.wantType || gotValid != tt.wantValid {
				t.Fatalf("determineAddressType(%q) = (%d, %v), want (%d, %v)",
					tt.in, gotType, gotValid, tt.wantType, tt.wantValid)
			}
		})
	}
}

func TestIsValidHostname(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want bool
	}{
		{"localhost", "localhost", true},
		{"hyphen", "a-b.c", true},
		{"underscore", "a_b.c", true},
		{"ipv4", "127.0.0.1", true},
		{"uppercase", "A.B", true},
		{"uppercase domain", "Example.COM", true},
		{"trailing dot", "example.com.", true},
		{"embedded space", "a b", false},
		{"empty", "", false},
		{"slash", "a/b", false},
		{"colon", "a:b", false},
		{"non-ascii", "café", false},
		{"empty label", "a..b", false},
		{"leading hyphen", "-a", false},
		{"trailing hyphen", "a-", false},
		{"leading underscore", "_a", false},
		{"trailing underscore", "a_", false},
		{"only dots", "...", false},
		{"label 63", strings.Repeat("a", 63), true},
		{"label 64", strings.Repeat("a", 64), false},
		{
			"name 253",
			strings.Join([]string{
				strings.Repeat("a", 63),
				strings.Repeat("b", 63),
				strings.Repeat("c", 63),
				strings.Repeat("d", 61),
			}, "."),
			true,
		},
		{
			"name 254",
			strings.Join([]string{
				strings.Repeat("a", 63),
				strings.Repeat("b", 63),
				strings.Repeat("c", 63),
				strings.Repeat("d", 62),
			}, "."),
			false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := isValidHostname(tt.in); got != tt.want {
				t.Fatalf("isValidHostname(%q) = %v, want %v", tt.in, got, tt.want)
			}
		})
	}
}

func TestIsNumeric(t *testing.T) {
	tests := []struct {
		in   string
		want bool
	}{
		{"0", true},
		{"123", true},
		// Empty input is not numeric
		{"", false},
		{"12a", false},
		{"-1", false},
		{" 1", false},
		{"١٢٣", false},
	}

	for _, tt := range tests {
		if got := isNumeric(tt.in); got != tt.want {
			t.Fatalf("isNumeric(%q) = %v, want %v", tt.in, got, tt.want)
		}
	}
}

func TestIsCredentialKey(t *testing.T) {
	tests := []struct {
		in   string
		want bool
	}{
		{"user", true},
		{"USER", true},
		{"Username", true},
		{"password", true},
		{"PWD", true},
		{"pwd", true},
		{"user.name", false},
		{"", false},
		{"pass", false},
	}

	for _, tt := range tests {
		if got := isCredentialKey(tt.in); got != tt.want {
			t.Fatalf("isCredentialKey(%q) = %v, want %v", tt.in, got, tt.want)
		}
	}
}

func TestGetValidIntVal(t *testing.T) {
	tests := []struct {
		name  string
		props map[string]string
		want  int
		ok    bool
	}{
		{"nil map", nil, -1, false},
		{"missing key", map[string]string{"a": "1"}, -1, false},
		{"valid", map[string]string{"k": "5"}, 5, true},
		{"zero", map[string]string{"k": "0"}, 0, true},
		{"negative", map[string]string{"k": "-1"}, -1, false},
		{"non-numeric", map[string]string{"k": "abc"}, -1, false},
		{"leading space", map[string]string{"k": " 5"}, -1, false},
		{"empty value", map[string]string{"k": ""}, -1, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := getValidIntVal("k", tt.props)
			if got != tt.want || ok != tt.ok {
				t.Fatalf("getValidIntVal(k, %v) = (%d, %v), want (%d, %v)", tt.props, got, ok, tt.want, tt.ok)
			}
		})
	}
}

func TestGetValidDuration(t *testing.T) {
	tests := []struct {
		name  string
		props map[string]string
		want  time.Duration
		ok    bool
	}{
		{"nil map", nil, 0, false},
		{"missing key", map[string]string{"a": "1s"}, 0, false},
		{"seconds", map[string]string{"k": "5s"}, 5 * time.Second, true},
		{"zero", map[string]string{"k": "0s"}, 0, true},
		{"compound", map[string]string{"k": "1h2m3s"}, 3723 * time.Second, true},
		{"negative", map[string]string{"k": "-1s"}, 0, false},
		{"non-duration", map[string]string{"k": "abc"}, 0, false},
		{"empty value", map[string]string{"k": ""}, 0, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := getValidDuration("k", tt.props)
			if got != tt.want || ok != tt.ok {
				t.Fatalf("getValidDuration(k, %v) = (%v, %v), want (%v, %v)", tt.props, got, ok, tt.want, tt.ok)
			}
		})
	}
}

func TestMaskPassword(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{"empty", "", ""},
		{"single rune", "a", "******"},
		{"two runes", "ab", "******"},
		{"three runes", "abc", "a******c"},
		{"eight runes", "abcdefgh", "a******h"},
		{"nine runes", "abcdefghi", "a*******i"},
		{"single unicode", "密", "******"},
		{"two unicode", "密码", "******"},
		{"mixed unicode", "密码abc", "密******c"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := maskPassword(tt.in); got != tt.want {
				t.Fatalf("maskPassword(%q) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}
}

func TestMaskDSNPassword(t *testing.T) {
	tests := []struct {
		name   string
		dsn    string
		scheme string
		want   string
	}{
		{"empty", "", "dm://", ""},
		{"no credentials", "plainhost", "dm://", "plainhost"},
		{"no password separator", "user@host", "", "user@host"},
		{"dameng dsn", "dm://user:pass@host:5236", "dm://", "dm://user:p******s@host:5236"},
		{"mysql dsn", "user:pass@tcp(host:3306)", "", "user:p******s@tcp(host:3306)"},
		{"password contains scheme", "dm://u:se://cret@h", "dm://", "dm://u:s*******t@h"},
		{"password contains at", "dm://u:p@ss@h", "dm://", "dm://u:p******s@h"},
		{"empty password", "dm://u:@h", "dm://", "dm://u:@h"},
		{"empty user and short password", "dm://:pass@h", "dm://", "dm://:p******s@h"},
		{"unicode password", "dm://user:密码@host", "dm://", "dm://user:******@host"},
		{"query preserved", "dm://u:p@h?appName=x", "dm://", "dm://u:******@h?appName=x"},
		// A mismatched scheme prefix is not skipped: the first ':' (inside the
		// scheme) is treated as the username/password separator
		{"scheme prefix mismatch", "dm://user:pass@host", "mysql://", "dm:/*********s@host"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := maskDSNPassword(tt.dsn, tt.scheme); got != tt.want {
				t.Fatalf("maskDSNPassword(%q, %q) = %q, want %q", tt.dsn, tt.scheme, got, tt.want)
			}
		})
	}
}
