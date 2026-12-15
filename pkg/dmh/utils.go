package dmh

import (
	"net/netip"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	defaultPort int = 5236 // Default port (Dameng default)
	invalidPort int = -1   // Invalid port
)

var (
	// Invalid address
	invalidAddress = DMAddress{Port: invalidPort}
	// hostnameLabelRegex validates a single DNS label (RFC 1123): 1-63
	// characters, alphanumeric at both ends, with '-' or '_' allowed in between.
	hostnameLabelRegex = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9_-]{0,61}[a-z0-9])?$`)
	// groupNameRegex restricts Dameng service (group) names. The group name is
	// concatenated verbatim as a DSN query property key, so '?', '&', '=',
	// brackets, or whitespace would inject or corrupt properties.
	groupNameRegex = regexp.MustCompile(`^[A-Za-z0-9_.-]+$`)
)

// isBlankString reports whether s is empty or contains only whitespace.
func isBlankString(s string) bool {
	return "" == strings.Trim(s, " \t\r\n")
}

// parseSingleHostPort parses a single host:port string. When host has no port,
// fallbackPort is used. The port is range-checked, and multi-address input is
// rejected.
func parseSingleHostPort(str string, fallbackPort int) (bool, DMAddress) {
	s := strings.Trim(str, " \t\r\n")
	if s == "" {
		return false, invalidAddress
	}

	host, portStr, hasExplicitPort := extractHostAndPort(s)

	port := fallbackPort
	if hasExplicitPort {
		var err error
		port, err = parsePortNumber(portStr)
		if err != nil {
			return false, invalidAddress
		}
	}

	if !isValidPort(port) {
		return false, invalidAddress
	}

	kind, valid := determineAddressType(host)
	if !valid {
		return false, invalidAddress
	}

	return true, DMAddress{Address: host, Port: port, AddrType: kind}
}

// extractHostAndPort splits an address into host and port.
func extractHostAndPort(s string) (host string, portStr string, hasPort bool) {
	// First try a full IPv6 address without a port, e.g. 2001:db8:85a3::1
	if ip, err := netip.ParseAddr(s); err == nil && ip.Is6() {
		host = s
		hasPort = false
		return
	}

	// v6 [address]:port form
	if strings.HasPrefix(s, "[") {
		closeBracket := strings.Index(s, "]")
		if closeBracket != -1 {
			if len(s) > closeBracket+1 && s[closeBracket+1] == ':' {
				host = s[1:closeBracket]
				portStr = s[closeBracket+2:]
				hasPort = true
				return
			}
		}
	}

	// Last colon. Treat the input as host:port when there is exactly one colon,
	// or when the text after the last colon is numeric.
	lastColon := strings.LastIndexByte(s, ':')
	if lastColon != -1 {
		possiblePort := s[lastColon+1:]
		if strings.Count(s, ":") == 1 || isNumeric(possiblePort) {
			host = s[:lastColon]
			portStr = possiblePort
			hasPort = true
			return
		}
	}

	host = s
	hasPort = false
	return
}

// parsePortNumber converts a port string to an integer; on parse error it
// returns -1 and the error.
func parsePortNumber(portStr string) (int, error) {
	port, err := strconv.Atoi(portStr)
	if err != nil {
		return invalidPort, err
	}
	return port, nil
}

// isValidPort reports whether port is within the valid range.
func isValidPort(port int) bool {
	return port > dbNoPort && port <= 65535
}

// determineAddressType identifies and validates the address type.
func determineAddressType(addr string) (AddrType, bool) {
	if ip, err := netip.ParseAddr(addr); err == nil {
		if ip.Is4() {
			return AddrTypeIPv4, true
		}
		if ip.Is6() {
			// An IPv6 zone containing brackets cannot be rendered safely as
			// [host]:port; reject it
			if strings.ContainsAny(ip.Zone(), "[]") {
				return AddrTypeInvalid, false
			}
			return AddrTypeIPv6, true
		}
	}

	if isValidHostname(addr) {
		return AddrTypeHostname, true
	}

	return AddrTypeInvalid, false
}

// isValidHostname reports whether s is a valid hostname. Hostnames are
// case-insensitive (RFC 4343) and are lowercased for validation. Labels follow
// RFC 1123 (1-63 characters), the total length must not exceed 253 characters,
// and a single trailing dot is allowed.
func isValidHostname(s string) bool {
	name := strings.TrimSuffix(strings.ToLower(s), ".")
	if name == "" || len(name) > 253 {
		return false
	}

	for _, label := range strings.Split(name, ".") {
		if !hostnameLabelRegex.MatchString(label) {
			return false
		}
	}
	return true
}

// isValidGroupName reports whether s is a valid Dameng service (group) name.
// The group name is used as a DSN query property key, so it must not contain
// characters that inject or corrupt properties ('?', '&', '=', brackets,
// whitespace).
func isValidGroupName(s string) bool {
	return groupNameRegex.MatchString(s)
}

// isNumeric reports whether s is non-empty and contains only digits.
func isNumeric(s string) bool {
	if s == "" {
		return false
	}

	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// credentialKeys are the credential keys (case-insensitive) that must not
// appear as connection string properties. buildDamengDSNFrom/buildConnString
// skip them, mirroring ParseConnString's promotion of user/password to fields.
var credentialKeys = map[string]struct{}{
	"user":     {},
	"username": {},
	"password": {},
	"pwd":      {},
}

// isCredentialKey reports whether key is a credential key (case-insensitive).
func isCredentialKey(key string) bool {
	_, ok := credentialKeys[strings.ToLower(key)]
	return ok
}

// getValidIntVal reads a non-negative integer from props.
func getValidIntVal(key string, props map[string]string) (int, bool) {
	if val, ok := props[key]; ok {
		if i, err := strconv.Atoi(val); err == nil {
			if i >= 0 {
				return i, true
			}
		}
	}
	return -1, false
}

// getValidDuration reads a non-negative duration from props.
func getValidDuration(key string, props map[string]string) (time.Duration, bool) {
	if val, ok := props[key]; ok {
		if d, err := time.ParseDuration(val); err == nil {
			if d >= 0 {
				return d, true
			}
		}
	}
	return 0, false
}

// maskDSNPassword masks the password in a DSN for connection logging.
// schemePrefix skips the ':' inside the scheme (pass "" for a schemeless MySQL
// DSN). When the password segment cannot be located, it returns the input
// unchanged and never panics.
func maskDSNPassword(dsn, schemePrefix string) string {
	atIdx := strings.LastIndexByte(dsn, '@')
	if atIdx < 0 {
		return dsn
	}
	userinfo := dsn[:atIdx]
	rest := dsn[atIdx:]

	// Skip the scheme prefix so its ':' is not mistaken for the username/password
	// separator. Use HasPrefix rather than Index("://") so a password containing
	// "://" cannot leak.
	credStart := 0
	if schemePrefix != "" && strings.HasPrefix(userinfo, schemePrefix) {
		credStart = len(schemePrefix)
	}
	colonIdx := strings.IndexByte(userinfo[credStart:], ':')
	if colonIdx < 0 {
		return dsn
	}
	colonIdx += credStart

	return userinfo[:colonIdx] + ":" + maskPassword(userinfo[colonIdx+1:]) + rest
}

// maskPassword masks a password: keep the first and last characters and replace
// the middle with asterisks (at least 6). An empty string returns "", and a
// length <= 2 returns "******".
func maskPassword(pwd string) string {
	n := utf8.RuneCountInString(pwd)
	if n == 0 {
		return ""
	}
	if n <= 2 {
		return "******"
	}

	stars := n - 2
	if stars < 6 {
		stars = 6
	}

	first, _ := utf8.DecodeRuneInString(pwd)
	last, _ := utf8.DecodeLastRuneInString(pwd)

	var sb strings.Builder
	sb.Grow(len(pwd) + stars)
	sb.WriteRune(first)
	sb.WriteString(strings.Repeat("*", stars))
	sb.WriteRune(last)
	return sb.String()
}
