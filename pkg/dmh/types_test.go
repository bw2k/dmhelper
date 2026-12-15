package dmh

import (
	"errors"
	"reflect"
	"testing"
)

// addrPtr returns a pointer to a copy of a, letting table-driven tests call
// pointer-receiver methods (including on a nil receiver).
func addrPtr(a DMAddress) *DMAddress {
	return &a
}

// mustNewDMAddress asserts that the address is valid and returns a DMAddress for
// building expected values.
func mustNewDMAddress(addr string, port int) DMAddress {
	a, err := NewDMAddress(addr, port)
	if err != nil {
		panic(err)
	}
	return a
}

func TestNewDMAddress(t *testing.T) {
	t.Run("success", func(t *testing.T) {
		tests := []struct {
			name     string
			addr     string
			port     int
			wantAddr string
			wantPort int
			wantType AddrType
		}{
			{"ipv4", "127.0.0.1", 5236, "127.0.0.1", 5236, AddrTypeIPv4},
			{"hostname", "localhost", 3306, "localhost", 3306, AddrTypeHostname},
			{"ipv6", "::1", 5236, "::1", 5236, AddrTypeIPv6},
			{"trimmed", "  127.0.0.1  ", 5236, "127.0.0.1", 5236, AddrTypeIPv4},
			{"zero port uses default", "localhost", 0, "localhost", defaultPort, AddrTypeHostname},
		}

		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				got, err := NewDMAddress(tt.addr, tt.port)
				if err != nil {
					t.Fatalf("NewDMAddress() error = %v, want nil", err)
				}
				want := DMAddress{Address: tt.wantAddr, Port: tt.wantPort, AddrType: tt.wantType}
				if got != want {
					t.Fatalf("NewDMAddress() = %+v, want %+v", got, want)
				}
			})
		}
	})

	t.Run("errors", func(t *testing.T) {
		tests := []struct {
			name string
			addr string
			port int
		}{
			{"empty address", "", 5236},
			{"blank address", "   ", 5236},
			{"embedded space", "bad host", 5236},
			{"host port rejected", "127.0.0.1:1234", 5236},
			{"bracketed host port rejected", "[::1]:5236", 5236},
			{"negative port", "localhost", -1},
			{"port too large", "localhost", 70000},
		}

		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				got, err := NewDMAddress(tt.addr, tt.port)
				if !errors.Is(err, ErrInvalidAddress) {
					t.Fatalf("NewDMAddress() error = %v, want errors.Is(_, ErrInvalidAddress)", err)
				}
				if got != invalidAddress {
					t.Fatalf("NewDMAddress() = %+v, want invalidAddress", got)
				}
			})
		}
	})
}

func TestDMAddress_String(t *testing.T) {
	tests := []struct {
		name string
		addr *DMAddress
		want string
	}{
		{"nil receiver", nil, "<nil>"},
		{"invalid", addrPtr(invalidAddress), "<invalid>"},
		{"ipv4 with port", addrPtr(mustNewDMAddress("127.0.0.1", 5236)), "127.0.0.1:5236"},
		{"ipv4 no port", addrPtr(DMAddress{Address: "127.0.0.1", AddrType: AddrTypeIPv4}), "127.0.0.1"},
		{"ipv6 with port", addrPtr(mustNewDMAddress("::1", 5236)), "[::1]:5236"},
		{"ipv6 no port", addrPtr(DMAddress{Address: "::1", AddrType: AddrTypeIPv6}), "[::1]"},
		{"hostname with port", addrPtr(mustNewDMAddress("localhost", 3306)), "localhost:3306"},
		{"negative port", addrPtr(DMAddress{Address: "localhost", Port: -1, AddrType: AddrTypeHostname}), "localhost"},
		// A zero AddrType is inferred from Address, so struct literals work
		{"zero addr type ipv6", addrPtr(DMAddress{Address: "::1", Port: 5236}), "[::1]:5236"},
		{"zero addr type invalid", addrPtr(DMAddress{Address: "bad host"}), "<invalid>"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.addr.String(); got != tt.want {
				t.Fatalf("String() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestNewConnInfo(t *testing.T) {
	addresses := []DMAddress{mustNewDMAddress("127.0.0.1", 5236)}
	info := newConnInfo("SYSDBA", "SYSDBA", addresses, "TESTM", "TEST")
	if info.Username != "SYSDBA" || info.Password != "SYSDBA" {
		t.Fatalf("credentials not set: %+v", info)
	}
	if !reflect.DeepEqual(info.Addresses, addresses) || info.GroupName != "TESTM" || info.Schema != "TEST" {
		t.Fatalf("connection fields not set: %+v", info)
	}
	if info.Port != dbNoPort {
		t.Fatalf("Port = %d, want %d", info.Port, dbNoPort)
	}
	if info.Props != nil {
		t.Fatalf("Props = %v, want nil", info.Props)
	}
}

func TestNewConnInfoFromString(t *testing.T) {
	tests := []struct {
		name       string
		username   string
		password   string
		address    string
		groupName  string
		schema     string
		port       int
		wantAddrs  []DMAddress
		wantGroup  string
		wantSchema string
		wantErr    error
	}{
		{
			name: "direct ipv4", username: "u", password: "p", address: "127.0.0.1:5236", schema: "TEST",
			wantAddrs: []DMAddress{mustNewDMAddress("127.0.0.1", 5236)}, wantSchema: "TEST",
		},
		{
			name: "hostname falls back to port", username: "u", password: "p", address: "localhost", port: 1234,
			wantAddrs: []DMAddress{mustNewDMAddress("localhost", 1234)},
		},
		{
			name: "multi address", username: "u", password: "p", address: "127.0.0.1:1, 127.0.0.2:2",
			wantAddrs: []DMAddress{
				mustNewDMAddress("127.0.0.1", 1),
				mustNewDMAddress("127.0.0.2", 2),
			},
		},
		{
			name: "ipv6", username: "u", password: "p", address: "::1",
			wantAddrs: []DMAddress{mustNewDMAddress("::1", defaultPort)},
		},
		{
			name: "group name only", username: "u", password: "p", groupName: "TESTM",
			wantGroup: "TESTM",
		},
		{name: "empty address and group", username: "u", wantErr: ErrIncorrectDBConnInfo},
		{name: "invalid address", username: "u", address: "bad host", wantErr: ErrInvalidAddress},
		{name: "invalid address port", username: "u", address: "host:99999", wantErr: ErrInvalidAddress},
		{name: "group name only invalid port", username: "u", groupName: "TESTM", port: 70000, wantErr: ErrInvalidAddress},
		{name: "invalid group name", username: "u", address: "127.0.0.1", groupName: "BAD?NAME", wantErr: ErrInvalidParameter},
		{name: "invalid username", username: "u:x", address: "127.0.0.1", wantErr: ErrInvalidParameter},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			info, err := NewConnInfo(tt.username, tt.password, tt.address, tt.groupName, tt.schema, tt.port)
			if tt.wantErr != nil {
				if !errors.Is(err, tt.wantErr) {
					t.Fatalf("NewConnInfo() error = %v, want errors.Is(_, %v)", err, tt.wantErr)
				}
				if info != nil {
					t.Fatalf("NewConnInfo() info = %+v, want nil", info)
				}
				return
			}
			if err != nil {
				t.Fatalf("NewConnInfo() error = %v, want nil", err)
			}
			if !reflect.DeepEqual(info.Addresses, tt.wantAddrs) {
				t.Fatalf("Addresses = %+v, want %+v", info.Addresses, tt.wantAddrs)
			}
			if info.GroupName != tt.wantGroup {
				t.Fatalf("GroupName = %q, want %q", info.GroupName, tt.wantGroup)
			}
			if info.Schema != tt.wantSchema {
				t.Fatalf("Schema = %q, want %q", info.Schema, tt.wantSchema)
			}
		})
	}
}

func TestDMConnInfo_SetParams(t *testing.T) {
	t.Run("nil clears props", func(t *testing.T) {
		info := &DMConnInfo{Props: map[string]string{"a": "1"}}
		info.setProps(nil)
		if info.Props != nil {
			t.Fatalf("Props = %v, want nil", info.Props)
		}
	})

	t.Run("copies map", func(t *testing.T) {
		src := map[string]string{"a": "1", "b": "2"}
		info := &DMConnInfo{}
		info.setProps(src)
		if len(info.Props) != 2 || info.Props["a"] != "1" || info.Props["b"] != "2" {
			t.Fatalf("Props = %v, want copy of %v", info.Props, src)
		}

		// Mutating the source map must not affect the stored copy...
		src["a"] = "changed"
		if info.Props["a"] != "1" {
			t.Fatalf("stored Props changed after source mutation: %v", info.Props)
		}
		// ...and mutating the stored copy must not affect the source
		info.Props["b"] = "changed"
		if src["b"] != "2" {
			t.Fatalf("source changed after stored Props mutation: %v", src)
		}
	})

	t.Run("empty map", func(t *testing.T) {
		info := &DMConnInfo{}
		info.setProps(map[string]string{})
		if info.Props == nil || len(info.Props) != 0 {
			t.Fatalf("Props = %v, want non-nil empty map", info.Props)
		}
	})
}

func TestDMConnInfo_AddParam(t *testing.T) {
	info := &DMConnInfo{}
	info.addProp("appName", "myapp")
	if info.Props == nil || info.Props["appName"] != "myapp" {
		t.Fatalf("Props = %v, want appName=myapp", info.Props)
	}

	info.addProp("loginEncrypt", "false")
	info.addProp("appName", "override")
	if info.Props["appName"] != "override" {
		t.Fatalf("appName = %q, want override", info.Props["appName"])
	}
	if info.Props["loginEncrypt"] != "false" {
		t.Fatalf("loginEncrypt = %q, want false", info.Props["loginEncrypt"])
	}
}

func TestDMConnInfo_GetParamOrDefault(t *testing.T) {
	tests := []struct {
		name string
		info *DMConnInfo
		key  string
		def  string
		want string
	}{
		{"nil props", &DMConnInfo{}, "k", "def", "def"},
		{"nil receiver", nil, "k", "def", "def"},
		{"missing key", &DMConnInfo{Props: map[string]string{"a": "1"}}, "k", "def", "def"},
		{"present empty value", &DMConnInfo{Props: map[string]string{"k": ""}}, "k", "def", ""},
		{"present value", &DMConnInfo{Props: map[string]string{"k": "v"}}, "k", "def", "v"},
		{"case sensitive", &DMConnInfo{Props: map[string]string{"K": "v"}}, "k", "def", "def"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.info.getPropOrDefault(tt.key, tt.def); got != tt.want {
				t.Fatalf("getPropOrDefault(%q, %q) = %q, want %q", tt.key, tt.def, got, tt.want)
			}
		})
	}
}

func TestDMConnInfo_IsValid(t *testing.T) {
	var nilInfo *DMConnInfo

	tests := []struct {
		name string
		info *DMConnInfo
		want bool
	}{
		{"nil receiver", nilInfo, false},
		{"empty struct", &DMConnInfo{}, false},
		{"missing address", &DMConnInfo{Username: "SYSDBA"}, false},
		{"missing username", &DMConnInfo{Addresses: parseTestAddresses("127.0.0.1")}, false},
		{"ipv4 with port", &DMConnInfo{Username: "SYSDBA", Addresses: parseTestAddresses("127.0.0.1"), Port: 5236}, true},
		{"ipv4 without port", &DMConnInfo{Username: "SYSDBA", Addresses: parseTestAddresses("127.0.0.1")}, true},
		{"empty password allowed", &DMConnInfo{Username: "SYSDBA", Addresses: parseTestAddresses("localhost"), Port: 5236}, true},
		{"hostname", &DMConnInfo{Username: "SYSDBA", Addresses: parseTestAddresses("localhost")}, true},
		{"bracketed ipv6", &DMConnInfo{Username: "SYSDBA", Addresses: parseTestAddresses("[::1]:5236")}, true},
		{"bare ipv6 without port", &DMConnInfo{Username: "SYSDBA", Addresses: parseTestAddresses("::1")}, true},
		{"invalid address", &DMConnInfo{Username: "SYSDBA", Addresses: []DMAddress{{Address: "bad host"}}}, false},
		{"uppercase hostname", &DMConnInfo{Username: "SYSDBA", Addresses: parseTestAddresses("LOCALHOST")}, true},
		{"valid group name", &DMConnInfo{Username: "SYSDBA", Addresses: parseTestAddresses("127.0.0.1"), GroupName: "TESTM"}, true},
		{"group reference without address", &DMConnInfo{Username: "SYSDBA", GroupName: "TESTM"}, true},
		{"group reference with dot", &DMConnInfo{Username: "SYSDBA", GroupName: "TESTM.1"}, true},
		{"group reference with bad name", &DMConnInfo{Username: "SYSDBA", GroupName: "BAD NAME"}, false},
		{"group name with dot", &DMConnInfo{Username: "SYSDBA", Addresses: parseTestAddresses("127.0.0.1"), GroupName: "TESTM.1"}, true},
		{"group name with question mark", &DMConnInfo{Username: "SYSDBA", Addresses: parseTestAddresses("127.0.0.1"), GroupName: "BAD?NAME"}, false},
		{"group name with ampersand", &DMConnInfo{Username: "SYSDBA", Addresses: parseTestAddresses("127.0.0.1"), GroupName: "BAD&NAME"}, false},
		{"group name with space", &DMConnInfo{Username: "SYSDBA", Addresses: parseTestAddresses("127.0.0.1"), GroupName: "BAD NAME"}, false},
		{"group name with equals", &DMConnInfo{Username: "SYSDBA", Addresses: parseTestAddresses("127.0.0.1"), GroupName: "A=B"}, false},
		{"port too large", &DMConnInfo{Username: "SYSDBA", Addresses: parseTestAddresses("localhost"), Port: 70000}, false},
		{"negative port", &DMConnInfo{Username: "SYSDBA", Addresses: parseTestAddresses("localhost"), Port: -1}, false},
		{"zero address port falls back", &DMConnInfo{Username: "SYSDBA", Addresses: []DMAddress{{Address: "localhost"}}}, true},
		{"negative address port", &DMConnInfo{Username: "SYSDBA", Addresses: []DMAddress{{Address: "localhost", Port: -1}}}, false},
		{"port out of range in address", &DMConnInfo{Username: "SYSDBA", Addresses: []DMAddress{{Address: "localhost", Port: 99999}}}, false},
		{"multiple addresses", &DMConnInfo{Username: "SYSDBA", Addresses: parseTestAddresses("127.0.0.1:5236, 127.0.0.2:5236")}, true},
		{"multiple addresses with invalid item", &DMConnInfo{Username: "SYSDBA", Addresses: []DMAddress{
			{Address: "127.0.0.1", Port: 5236},
			{Address: "bad host"},
		}}, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.info.isValid(); got != tt.want {
				t.Fatalf("isValid() = %v, want %v", got, tt.want)
			}
		})
	}
}
