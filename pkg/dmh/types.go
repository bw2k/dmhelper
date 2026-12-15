package dmh

import (
	"fmt"
	"strconv"
	"strings"
)

const dbNoPort = 0

// AddrType represents the type of a database address.
type AddrType byte

const (
	// AddrTypeInvalid is an invalid address that cannot be parsed as an IPv4
	// address, IPv6 address, or hostname. It is the zero value of AddrType.
	AddrTypeInvalid AddrType = iota
	// AddrTypeIPv4 is an IPv4 address.
	AddrTypeIPv4
	// AddrTypeIPv6 is an IPv6 address.
	AddrTypeIPv6
	// AddrTypeHostname is a hostname or domain name.
	AddrTypeHostname
)

// DMAddress represents a database address (host/IP plus port).
type DMAddress struct {
	// Address is the hostname or IP address. IPv6 addresses are stored without
	// brackets; String adds them.
	Address string
	// Port is the port number. A zero value means the port is unspecified:
	// String omits it and NewDMAddress substitutes the default port 5236.
	Port int
	// AddrType is the address type. A zero value (AddrTypeInvalid) is inferred
	// from Address by String.
	AddrType AddrType
}

// NewDMAddress creates a DMAddress and derives AddrType from addr. Leading and
// trailing whitespace in addr is trimmed. addr must be a bare hostname or IP
// (IPv4 or IPv6, not host:port); port is given explicitly (0 means the default
// port 5236). If the address is invalid or the port is out of range, it returns
// the zero DMAddress and an error wrapping [ErrInvalidAddress].
func NewDMAddress(addr string, port int) (DMAddress, error) {
	host := strings.TrimSpace(addr)
	kind, ok := determineAddressType(host)
	if !ok {
		return invalidAddress, fmt.Errorf("%w: invalid address format: %s", ErrInvalidAddress, addr)
	}
	if port == dbNoPort {
		port = defaultPort
	}
	if !isValidPort(port) {
		return invalidAddress, fmt.Errorf("%w: invalid port %d", ErrInvalidAddress, port)
	}
	return DMAddress{
		Address:  host,
		Port:     port,
		AddrType: kind,
	}, nil
}

// String returns the string form of da, in host:port form suitable for a host
// list: IPv6 addresses are bracketed. The port is omitted when da.Port is not
// positive. A nil receiver returns "<nil>". If da.AddrType is AddrTypeInvalid
// it is re-derived from Address, so a DMAddress struct literal can omit
// AddrType; if Address still cannot be classified, String returns "<invalid>".
func (da *DMAddress) String() string {
	if da == nil {
		return "<nil>"
	}

	kind := da.AddrType
	if kind == AddrTypeInvalid {
		kind, _ = determineAddressType(da.Address)
	}
	if kind == AddrTypeInvalid {
		return "<invalid>"
	}

	host := da.Address
	if kind == AddrTypeIPv6 {
		host = strings.TrimPrefix(strings.TrimSuffix(host, "]"), "[")
	}

	if da.Port > 0 {
		portStr := strconv.Itoa(da.Port)
		if kind == AddrTypeIPv6 {
			return "[" + host + "]:" + portStr
		}
		return host + ":" + portStr
	}

	if kind == AddrTypeIPv6 && host != "" {
		return "[" + host + "]"
	}
	return host
}

// DMConnInfo represents database connection information.
//
// Construct a DMConnInfo with NewConnInfo or ParseConnString, or as a struct
// literal with a Username and at least one address or a GroupName. The zero
// value is not valid.
type DMConnInfo struct {
	// Username for database authentication
	Username string
	// Password for database authentication
	Password string
	// Database server addresses (IP or domain name), each with its own port.
	// May be empty only when GroupName is set: the service name then determines
	// the actual hosts.
	Addresses []DMAddress
	// Fallback port used when an address has no port; optional
	Port int
	// Dameng service (group) name.
	//   - Set alongside Addresses: inline EP group, dm://<group>?<group>=(hosts);
	//   - Addresses empty: service-name form, dm://<group>, where the service
	//     name resolves to the actual hosts.
	// Optional.
	GroupName string
	// Database schema to select after connecting; optional
	Schema string
	// Props holds additional connection properties; optional. It may contain
	// driver DSN properties (see the ConnProp* constants), database/sql pool
	// settings with the "sqldb:" prefix (see the SQLDB* constants), or dm.Config
	// field keys (see the Config* constants). Driver properties are forwarded to
	// the DSN and matched case-insensitively by the driver; "sqldb:" and Config*
	// keys must use the exact spelling listed. Invalid pool values are ignored,
	// while invalid Config* values make [ConnOpen] return an error wrapping
	// [ErrInvalidParameter].
	Props map[string]string
}

// newConnInfo creates a DMConnInfo from an already-parsed address list.
func newConnInfo(username, password string, addresses []DMAddress, groupName, schema string) *DMConnInfo {
	return &DMConnInfo{
		Username:  username,
		Password:  password,
		Addresses: addresses,
		GroupName: groupName,
		Schema:    schema,
	}
}

// NewConnInfo creates a DMConnInfo from a string address, so a host:port list
// can be passed directly.
//
// address follows the same syntax as the ParseConnString authority: comma
// separated, containing IPv4, IPv6, or hostnames; items without a port fall
// back to port. When address is empty, groupName must be set (service-name
// form).
//
// An invalid address format or port returns an error wrapping ErrInvalidAddress;
// an invalid group name or credentials returns an error wrapping
// ErrInvalidParameter; an empty address and groupName return
// ErrIncorrectDBConnInfo.
func NewConnInfo(username, password, address, groupName, schema string, port int) (*DMConnInfo, error) {
	info := &DMConnInfo{
		Username:  username,
		Password:  password,
		GroupName: groupName,
		Schema:    schema,
		Port:      port,
	}

	if !isBlankString(address) {
		valid, addresses := parseDBAddressWithDefault(address, port)
		if !valid {
			return nil, fmt.Errorf("%w: invalid address format: %s", ErrInvalidAddress, address)
		}
		info.Addresses = addresses
	} else if groupName == "" {
		return nil, ErrIncorrectDBConnInfo
	}

	if port != dbNoPort && !isValidPort(port) {
		return nil, fmt.Errorf("%w: invalid port %d", ErrInvalidAddress, port)
	}
	// The group name is concatenated verbatim into the DSN, so it must be a safe identifier
	if groupName != "" && !isValidGroupName(groupName) {
		return nil, fmt.Errorf("%w: invalid group name %q: allowed characters are letters, digits, '_', '.' and '-'", ErrInvalidParameter, groupName)
	}
	if err := validateCredentials(username, password); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidParameter, err)
	}

	return info, nil
}

// setProps sets the connection properties. The input map is copied; a nil
// receiver is a no-op.
func (info *DMConnInfo) setProps(params map[string]string) {
	if info == nil {
		return
	}
	if params == nil {
		info.Props = nil
		return
	}

	pm := make(map[string]string, len(params))
	for k, v := range params {
		pm[k] = v
	}
	info.Props = pm
}

// addProp adds a single connection property; a nil receiver is a no-op.
func (info *DMConnInfo) addProp(key, value string) {
	if info == nil {
		return
	}
	if info.Props == nil {
		info.Props = make(map[string]string)
	}
	info.Props[key] = value
}

// getPropOrDefault reads a connection property by key, returning defValue when
// unset; a nil receiver returns defValue.
func (info *DMConnInfo) getPropOrDefault(key, defValue string) string {
	if info == nil || info.Props == nil {
		return defValue
	}
	value, exists := info.Props[key]
	if exists {
		return value
	}
	return defValue
}

// isValid reports whether info is valid: it checks the address list, fallback
// port, and group name. Credential character restrictions are validated
// separately when building the DSN. Addresses may be empty only when GroupName
// is set.
func (info *DMConnInfo) isValid() bool {
	if info == nil || info.Username == "" {
		return false
	}

	// The service-name form has no address list; other forms require addresses,
	// and any present address must be valid.
	if len(info.Addresses) == 0 {
		if info.GroupName == "" {
			return false
		}
	} else if _, err := normalizeAddresses(info); err != nil {
		return false
	}

	// Validate the fallback port
	if info.Port != dbNoPort && !isValidPort(info.Port) {
		return false
	}

	// The group name is concatenated verbatim into the DSN, so it must be a safe identifier
	if info.GroupName != "" && !isValidGroupName(info.GroupName) {
		return false
	}

	return true
}
