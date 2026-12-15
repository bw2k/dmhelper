package dmh

import "testing"

// FuzzParseConnString asserts that the connection string parser never panics
// and that any accepted input can be re-serialized and parsed again.
func FuzzParseConnString(f *testing.F) {
	seeds := []string{
		"",
		"   ",
		";",
		"dm://127.0.0.1:5236",
		"dm://127.0.0.1:5236,127.0.0.2:5236?loginEncrypt=false",
		"dm://TESTM?TESTM=(127.0.0.1:5236,127.0.0.2:5236)?loginEncrypt=false;",
		"dm://[::1]:5236?appName=bench",
		"dm://bad host",
		"pg://127.0.0.1:5236",
		"dm://u:p@TESTM",
		"dm://u:p@TESTM/TEST?appName=x",
		"dm://u:p@TESTM?TESTM=(127.0.0.1:5236)",
	}
	for _, s := range seeds {
		f.Add(s)
	}

	f.Fuzz(func(t *testing.T, raw string) {
		info, err := ParseConnString(raw)
		if err != nil {
			return
		}
		if info == nil {
			t.Fatalf("ParseConnString(%q) returned nil info with nil error", raw)
		}
		if len(info.Addresses) == 0 && info.GroupName == "" {
			t.Fatalf("ParseConnString(%q) resolved neither an address list nor a group name", raw)
		}

		// Any accepted input must survive a serialization round trip
		built, err := buildConnString(info, info.GroupName)
		if err != nil {
			t.Fatalf("buildConnString(%+v) error = %v", info, err)
		}
		if _, err := ParseConnString(built); err != nil {
			t.Fatalf("re-parse of %q error = %v", built, err)
		}
	})
}

// FuzzParseDBAddress asserts that address parsing never panics and that a valid
// result yields non-empty, printable addresses.
func FuzzParseDBAddress(f *testing.F) {
	seeds := []string{
		"",
		"127.0.0.1",
		"127.0.0.1:5236,127.0.0.2:5236",
		"[::1]:5236",
		"::1",
		"localhost:0",
		"bad host",
	}
	for _, s := range seeds {
		f.Add(s)
	}

	f.Fuzz(func(t *testing.T, addr string) {
		valid, addresses := parseDBAddress(addr)
		if !valid {
			if addresses != nil {
				t.Fatalf("invalid result returned non-nil addresses: %v", addresses)
			}
			return
		}
		for i := range addresses {
			if addresses[i].Address == "" {
				t.Fatalf("empty address parsed from %q", addr)
			}
			_ = addresses[i].String()
		}
	})
}
