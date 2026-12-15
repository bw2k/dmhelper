package dmh

import (
	"bytes"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	dm "dm/gorm"
	"gorm.io/gorm"
)

// offlineDSN is a DSN the driver can parse without dialing, provided
// gorm.Config.DisableAutomaticPing is set (the dm driver dials lazily).
const offlineDSN = "dm://SYSDBA:SYSDBA@127.0.0.1:5236"

func TestMain(m *testing.M) {
	// The dm driver loads the client service name config while parsing the DSN.
	// Point DM_SVC_PATH at a nonexistent file (load() returns safely) so results
	// do not depend on machine configuration.
	_ = os.Setenv("DM_SVC_PATH", filepath.Join(os.TempDir(), "dmh-no-svc.conf"))
	os.Exit(m.Run())
}

func TestSetLogger(t *testing.T) {
	var buf bytes.Buffer
	SetLogger(slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { SetLogger(nil) })

	info := &DMConnInfo{
		Username:  "SYSDBA",
		Password:  "SYSDBA",
		Addresses: parseTestAddresses("127.0.0.1:5236"),
	}

	db, err := ConnOpen(info, &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatalf("ConnOpen() error = %v, want nil", err)
	}
	closeGormDB(db)
	if !strings.Contains(buf.String(), "connecting to Dameng database") {
		t.Fatalf("log = %q, want connecting message", buf.String())
	}

	// After logging is disabled, nothing more is written
	SetLogger(nil)
	before := buf.Len()
	db, err = ConnOpen(info, &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatalf("ConnOpen() error = %v, want nil", err)
	}
	closeGormDB(db)
	if buf.Len() != before {
		t.Fatalf("disabled logger wrote %q", buf.String()[before:])
	}
}

// newOfflineGormDB opens a GORM handle backed by the dm driver that does not
// dial, and registers cleanup for the underlying *sql.DB.
func newOfflineGormDB(t *testing.T, dsn string) *gorm.DB {
	t.Helper()

	db, err := gorm.Open(dm.New(dm.Config{DSN: dsn}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatalf("gorm.Open(%q) error: %v", dsn, err)
	}

	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("db.DB() error: %v", err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })

	return db
}

// parseTestAddresses parses a test address string; it panics on invalid input
// and is meant only for known-valid values.
func parseTestAddresses(s string) []DMAddress {
	valid, addresses := parseDBAddress(s)
	if !valid {
		panic("invalid test address: " + s)
	}
	return addresses
}

func TestSplitConnKV(t *testing.T) {
	tests := []struct {
		name    string
		seg     string
		wantKey string
		wantVal string
		wantOK  bool
	}{
		{"pair", "a=b", "a", "b", true},
		{"value with equals", "a=b=c", "a", "b=c", true},
		{"empty value", "a=", "a", "", true},
		{"empty key", "=b", "", "b", true},
		{"bare attribute", "flag", "", "", false},
		{"empty", "", "", "", false},
		{"only equals", "=", "", "", true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			key, val, ok := splitConnKV(tt.seg)
			if key != tt.wantKey || val != tt.wantVal || ok != tt.wantOK {
				t.Fatalf("splitConnKV(%q) = (%q, %q, %v), want (%q, %q, %v)",
					tt.seg, key, val, ok, tt.wantKey, tt.wantVal, tt.wantOK)
			}
		})
	}
}

func TestParseConnString(t *testing.T) {
	type want struct {
		username  string
		password  string
		addresses []DMAddress
		groupName string
		schema    string
		props     map[string]string
	}
	tests := []struct {
		name    string
		raw     string
		want    want
		wantErr bool
	}{
		{name: "empty", raw: "", wantErr: true},
		{name: "blank", raw: "   ", wantErr: true},
		{name: "only semicolon", raw: ";", wantErr: true},
		{name: "missing scheme", raw: "127.0.0.1:5236", wantErr: true},
		{name: "incomplete scheme", raw: "dm:/127.0.0.1:5236", wantErr: true},
		{name: "empty scheme", raw: "://127.0.0.1:5236", wantErr: true},
		{name: "unsupported scheme xdm", raw: "xdm://127.0.0.1:5236", wantErr: true},
		{name: "unsupported scheme postgres", raw: "postgres://127.0.0.1:5236", wantErr: true},
		{name: "missing host", raw: "dm://", wantErr: true},
		{name: "missing host with separator", raw: "dm://?", wantErr: true},
		{name: "cannot resolve path", raw: "dm://?a=b", wantErr: true},
		{name: "unresolvable host", raw: "dm://bad host:5236", wantErr: true},
		{
			name: "uppercase hostname",
			raw:  "dm://LOCALHOST",
			want: want{addresses: parseTestAddresses("LOCALHOST")},
		},
		{name: "port zero rejected", raw: "dm://127.0.0.1:0", wantErr: true},
		{name: "port out of range", raw: "dm://127.0.0.1:99999", wantErr: true},
		{
			name: "direct ipv4",
			raw:  "dm://127.0.0.1:5236",
			want: want{addresses: parseTestAddresses("127.0.0.1:5236")},
		},
		{
			name: "uppercase dm scheme",
			raw:  "DM://127.0.0.1:5236",
			want: want{addresses: parseTestAddresses("127.0.0.1:5236")},
		},
		{name: "dameng scheme", raw: "dameng://127.0.0.1:5236", wantErr: true},
		{name: "uppercase dameng scheme", raw: "DAMENG://127.0.0.1", wantErr: true},
		{
			name: "space around raw",
			raw:  "  dm://127.0.0.1:5236  ",
			want: want{addresses: parseTestAddresses("127.0.0.1:5236")},
		},
		{
			name: "trailing semicolons",
			raw:  "dm://127.0.0.1:5236?appName=x;;;",
			want: want{addresses: parseTestAddresses("127.0.0.1:5236"), props: map[string]string{"appName": "x"}},
		},
		{
			name: "hostname",
			raw:  "dm://localhost",
			want: want{addresses: parseTestAddresses("localhost")},
		},
		{
			name: "hostname with property",
			raw:  "dm://localhost?appName=x",
			want: want{addresses: parseTestAddresses("localhost"), props: map[string]string{"appName": "x"}},
		},
		{
			name: "direct multi host",
			raw:  "dm://10.30.1.1:5236,10.30.1.2:5236?loginEncrypt=false",
			want: want{addresses: parseTestAddresses("10.30.1.1:5236,10.30.1.2:5236"), props: map[string]string{"loginEncrypt": "false"}},
		},
		{
			name: "ipv6 bracketed",
			raw:  "dm://[::1]:5236",
			want: want{addresses: parseTestAddresses("[::1]:5236")},
		},
		{
			name: "inline ep group",
			raw:  "dm://TESTM?TESTM=(10.30.1.1:5236,10.30.1.2:5236)?loginEncrypt=false;",
			want: want{groupName: "TESTM", addresses: parseTestAddresses("10.30.1.1:5236,10.30.1.2:5236"), props: map[string]string{"loginEncrypt": "false"}},
		},
		{
			name: "inline ep group case insensitive key",
			raw:  "dm://TESTM?testm=(127.0.0.1:5236)",
			want: want{groupName: "TESTM", addresses: parseTestAddresses("127.0.0.1:5236")},
		},
		{
			name: "inline ep group trims inner spaces",
			raw:  "dm://SVC?SVC=( 127.0.0.1:5236 , 127.0.0.2:5236 )",
			want: want{groupName: "SVC", addresses: parseTestAddresses("127.0.0.1:5236 , 127.0.0.2:5236")},
		},
		{
			name: "inline ep group with credentials",
			raw:  "dm://SVC?SVC=(127.0.0.1:5236)?user=SYSDBA&password=SYSDBA",
			want: want{username: "SYSDBA", password: "SYSDBA", groupName: "SVC", addresses: parseTestAddresses("127.0.0.1:5236")},
		},
		{name: "inline ep group invalid inner", raw: "dm://S$VC?S$VC=(bad host:1)", wantErr: true},
		{
			name: "ampersand separators",
			raw:  "dm://127.0.0.1:5236?user=SYSDBA&password=pwd&appName=myapp",
			want: want{username: "SYSDBA", password: "pwd", addresses: parseTestAddresses("127.0.0.1:5236"), props: map[string]string{"appName": "myapp"}},
		},
		{
			name: "credential aliases case insensitive",
			raw:  "dm://127.0.0.1:5236?USER=u&Pwd=p",
			want: want{username: "u", password: "p", addresses: parseTestAddresses("127.0.0.1:5236")},
		},
		{
			name: "property trimming",
			raw:  "dm://127.0.0.1:5236? loginEncrypt = false ",
			want: want{addresses: parseTestAddresses("127.0.0.1:5236"), props: map[string]string{"loginEncrypt": "false"}},
		},
		{
			name: "bare attribute",
			raw:  "dm://127.0.0.1:5236?flag",
			want: want{addresses: parseTestAddresses("127.0.0.1:5236"), props: map[string]string{"flag": ""}},
		},
		{
			name: "empty value",
			raw:  "dm://127.0.0.1:5236?a=",
			want: want{addresses: parseTestAddresses("127.0.0.1:5236"), props: map[string]string{"a": ""}},
		},
		{
			name: "value with equals",
			raw:  "dm://127.0.0.1:5236?opt=a=b",
			want: want{addresses: parseTestAddresses("127.0.0.1:5236"), props: map[string]string{"opt": "a=b"}},
		},
		{
			name: "multiple bare attributes",
			raw:  "dm://127.0.0.1:5236?flag&noeq",
			want: want{addresses: parseTestAddresses("127.0.0.1:5236"), props: map[string]string{"flag": "", "noeq": ""}},
		},
		{
			name: "empty segments",
			raw:  "dm://127.0.0.1:5236??&?appName=x",
			want: want{addresses: parseTestAddresses("127.0.0.1:5236"), props: map[string]string{"appName": "x"}},
		},
		{
			name: "group name reference",
			raw:  "dm://SYSDBA:SYSDBA@TESTM",
			want: want{username: "SYSDBA", password: "SYSDBA", groupName: "TESTM"},
		},
		{
			name: "group name reference with schema path",
			raw:  "dm://SYSDBA:SYSDBA@TESTM/TEST",
			want: want{username: "SYSDBA", password: "SYSDBA", groupName: "TESTM", schema: "TEST"},
		},
		{
			name: "group name reference with property",
			raw:  "dm://u:p@TESTM?appName=x",
			want: want{username: "u", password: "p", groupName: "TESTM", props: map[string]string{"appName": "x"}},
		},
		{
			name: "inline group with userinfo and schema",
			raw:  "dm://SYSDBA:SYSDBA@TESTM/TEST?TESTM=(127.0.0.1:5236)&appName=x",
			want: want{username: "SYSDBA", password: "SYSDBA", groupName: "TESTM", addresses: parseTestAddresses("127.0.0.1:5236"), schema: "TEST", props: map[string]string{"appName": "x"}},
		},
		{
			name: "direct with userinfo and schema",
			raw:  "dm://u:p@127.0.0.1:5236/TEST?appName=x",
			want: want{username: "u", password: "p", addresses: parseTestAddresses("127.0.0.1:5236"), schema: "TEST", props: map[string]string{"appName": "x"}},
		},
		{
			name: "schema property lifted",
			raw:  "dm://127.0.0.1:5236?schema=TEST",
			want: want{addresses: parseTestAddresses("127.0.0.1:5236"), schema: "TEST"},
		},
		{
			name: "schema property wins over path",
			raw:  "dm://u:p@TESTM/PATH?schema=PROP",
			want: want{username: "u", password: "p", groupName: "TESTM", schema: "PROP"},
		},
		{
			name: "at sign in password",
			raw:  "dm://u:p@ss@TESTM",
			want: want{username: "u", password: "p@ss", groupName: "TESTM"},
		},
		{
			name: "special characters in password",
			raw:  "dm://L337:S@meC001#Passw0rd!@192.168.20.10:5236",
			want: want{username: "L337", password: "S@meC001#Passw0rd!", addresses: parseTestAddresses("192.168.20.10:5236")},
		},
		{
			name: "userinfo without colon is ignored",
			raw:  "dm://user@TESTM",
			want: want{groupName: "TESTM"},
		},
		{
			name: "hostname with explicit port stays direct",
			raw:  "dm://u:p@localhost:5236",
			want: want{username: "u", password: "p", addresses: parseTestAddresses("localhost:5236")},
		},
		{
			name: "ipv4 without port stays direct",
			raw:  "dm://u:p@127.0.0.1",
			want: want{username: "u", password: "p", addresses: parseTestAddresses("127.0.0.1")},
		},
		{
			name: "bare hostname with userinfo is a group",
			raw:  "dm://u:p@localhost",
			want: want{username: "u", password: "p", groupName: "localhost"},
		},
		{
			name: "ipv6 zone with slash stays direct",
			raw:  "dm://[fe80::1%25eth0/1]:5236",
			want: want{addresses: parseTestAddresses("[fe80::1%25eth0/1]:5236")},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			info, err := ParseConnString(tt.raw)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("ParseConnString(%q) error = nil, want error", tt.raw)
				}
				if info != nil {
					t.Fatalf("ParseConnString(%q) info = %+v, want nil", tt.raw, info)
				}
				return
			}

			if err != nil {
				t.Fatalf("ParseConnString(%q) error = %v, want nil", tt.raw, err)
			}
			if info == nil {
				t.Fatalf("ParseConnString(%q) info = nil, want non-nil", tt.raw)
			}
			if info.Username != tt.want.username || info.Password != tt.want.password {
				t.Fatalf("credentials = (%q, %q), want (%q, %q)",
					info.Username, info.Password, tt.want.username, tt.want.password)
			}
			if !reflect.DeepEqual(info.Addresses, tt.want.addresses) {
				t.Fatalf("Addresses = %+v, want %+v", info.Addresses, tt.want.addresses)
			}
			if info.GroupName != tt.want.groupName {
				t.Fatalf("GroupName = %q, want %q", info.GroupName, tt.want.groupName)
			}
			if info.Schema != tt.want.schema {
				t.Fatalf("Schema = %q, want %q", info.Schema, tt.want.schema)
			}
			if info.Port != dbNoPort {
				t.Fatalf("Port = %d, want %d", info.Port, dbNoPort)
			}
			if !reflect.DeepEqual(info.Props, tt.want.props) {
				t.Fatalf("Props = %v, want %v", info.Props, tt.want.props)
			}
		})
	}
}

func TestBuildConnString(t *testing.T) {
	tests := []struct {
		name       string
		info       *DMConnInfo
		groupName  string
		urlOptions []map[string]string
		want       string
		wantErr    bool
	}{
		{name: "nil info", info: nil, wantErr: true},
		{name: "invalid address", info: &DMConnInfo{Addresses: []DMAddress{{Address: "bad host"}}}, wantErr: true},
		{
			name: "direct ipv4",
			info: &DMConnInfo{Addresses: parseTestAddresses("127.0.0.1:5236")},
			want: "dm://127.0.0.1:5236;",
		},
		{
			name: "hostname without port",
			info: &DMConnInfo{Addresses: parseTestAddresses("localhost")},
			want: "dm://localhost:5236;",
		},
		{
			name: "multi host",
			info: &DMConnInfo{Addresses: parseTestAddresses("127.0.0.1:5236, 127.0.0.2:5236")},
			want: "dm://127.0.0.1:5236,127.0.0.2:5236;",
		},
		{
			name: "ipv6",
			info: &DMConnInfo{Addresses: parseTestAddresses("[::1]:5236")},
			want: "dm://[::1]:5236;",
		},
		{
			name: "ipv6 without port",
			info: &DMConnInfo{Addresses: parseTestAddresses("::1")},
			want: "dm://[::1]:5236;",
		},
		{
			name:      "inline group",
			info:      &DMConnInfo{Addresses: parseTestAddresses("127.0.0.1:5236"), Props: map[string]string{"loginEncrypt": "false"}},
			groupName: "TESTM",
			want:      "dm://TESTM?TESTM=(127.0.0.1:5236)?loginEncrypt=false;",
		},
		{
			name: "sorted props",
			info: &DMConnInfo{Addresses: parseTestAddresses("127.0.0.1:5236"), Props: map[string]string{"z": "1", "a": "2"}},
			want: "dm://127.0.0.1:5236?a=2?z=1;",
		},
		{
			name: "skips credential props",
			info: &DMConnInfo{Addresses: parseTestAddresses("127.0.0.1:5236"), Props: map[string]string{
				"user": "u", "USERNAME": "n", "password": "p", "PWD": "q", "appName": "x",
			}},
			want: "dm://127.0.0.1:5236?appName=x;",
		},
		{
			name:       "url options override",
			info:       &DMConnInfo{Addresses: parseTestAddresses("127.0.0.1:5236"), Props: map[string]string{"appName": "base"}},
			urlOptions: []map[string]string{{"appName": "override"}},
			want:       "dm://127.0.0.1:5236?appName=override;",
		},
		{
			name:       "url options credentials skipped",
			info:       &DMConnInfo{Addresses: parseTestAddresses("127.0.0.1:5236")},
			urlOptions: []map[string]string{{"password": "p"}},
			want:       "dm://127.0.0.1:5236;",
		},
		{
			name:      "group name with question mark",
			info:      &DMConnInfo{Addresses: parseTestAddresses("127.0.0.1:5236")},
			groupName: "BAD?NAME",
			wantErr:   true,
		},
		{
			name:      "group name with equals",
			info:      &DMConnInfo{Addresses: parseTestAddresses("127.0.0.1:5236")},
			groupName: "A=B",
			wantErr:   true,
		},
		{
			name: "hostname falls back to info port",
			info: &DMConnInfo{Addresses: []DMAddress{{Address: "localhost", Port: 0, AddrType: AddrTypeHostname}}, Port: 1234},
			want: "dm://localhost:1234;",
		},
		{
			name:      "group name reference",
			info:      &DMConnInfo{},
			groupName: "TESTM",
			want:      "dm://TESTM;",
		},
		{
			name:      "group name reference with props",
			info:      &DMConnInfo{Props: map[string]string{"appName": "x"}},
			groupName: "TESTM",
			want:      "dm://TESTM?appName=x;",
		},
		{
			name: "group name falls back to info",
			info: &DMConnInfo{GroupName: "TESTM"},
			want: "dm://TESTM;",
		},
		{
			name: "schema property emitted",
			info: &DMConnInfo{Addresses: parseTestAddresses("127.0.0.1:5236"), Schema: "TEST"},
			want: "dm://127.0.0.1:5236?schema=TEST;",
		},
		{
			name: "schema overrides prop",
			info: &DMConnInfo{Addresses: parseTestAddresses("127.0.0.1:5236"), Schema: "TEST", Props: map[string]string{"schema": "OLD"}},
			want: "dm://127.0.0.1:5236?schema=TEST;",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := buildConnString(tt.info, tt.groupName, tt.urlOptions...)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("buildConnString() = %q, want error", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("buildConnString() error = %v, want nil", err)
			}
			if got != tt.want {
				t.Fatalf("buildConnString() = %q, want %q", got, tt.want)
			}
		})
	}

	t.Run("round trip direct", func(t *testing.T) {
		info := &DMConnInfo{
			Addresses: parseTestAddresses("127.0.0.1:5236,127.0.0.2:5236"),
			Props:     map[string]string{"appName": "myapp", "loginEncrypt": "false"},
		}
		built, err := buildConnString(info, "")
		if err != nil {
			t.Fatalf("buildConnString() error = %v", err)
		}
		parsed, err := ParseConnString(built)
		if err != nil {
			t.Fatalf("ParseConnString(%q) error = %v", built, err)
		}
		if !reflect.DeepEqual(parsed.Addresses, info.Addresses) || !reflect.DeepEqual(parsed.Props, info.Props) {
			t.Fatalf("round trip = %+v, want addresses %q props %v", parsed, info.Addresses, info.Props)
		}
	})

	t.Run("round trip group reference parses", func(t *testing.T) {
		built, err := buildConnString(&DMConnInfo{GroupName: "TESTM"}, "")
		if err != nil {
			t.Fatalf("buildConnString() error = %v", err)
		}
		parsed, err := ParseConnString(built)
		if err != nil {
			t.Fatalf("ParseConnString(%q) error = %v", built, err)
		}
		// Without userinfo, a bare name parses as a direct host (the documented
		// ambiguity)
		if !reflect.DeepEqual(parsed.Addresses, parseTestAddresses("TESTM")) {
			t.Fatalf("Addresses = %+v, want %+v", parsed.Addresses, parseTestAddresses("TESTM"))
		}
	})

	t.Run("round trip inline group", func(t *testing.T) {
		info := &DMConnInfo{
			Addresses: parseTestAddresses("127.0.0.1:5236,127.0.0.2:5236"),
			Props:     map[string]string{"appName": "myapp"},
		}
		built, err := buildConnString(info, "TESTM")
		if err != nil {
			t.Fatalf("buildConnString() error = %v", err)
		}
		parsed, err := ParseConnString(built)
		if err != nil {
			t.Fatalf("ParseConnString(%q) error = %v", built, err)
		}
		if !reflect.DeepEqual(parsed.Addresses, info.Addresses) || !reflect.DeepEqual(parsed.Props, info.Props) {
			t.Fatalf("round trip = %+v, want addresses %q props %v", parsed, info.Addresses, info.Props)
		}
	})
}

func TestBuildDamengDSN(t *testing.T) {
	tests := []struct {
		name       string
		info       *DMConnInfo
		urlOptions map[string]string
		want       string
		wantErr    bool
	}{
		{name: "nil info", info: nil, wantErr: true},
		{name: "invalid address", info: &DMConnInfo{Username: "u", Addresses: []DMAddress{{Address: "bad host"}}}, wantErr: true},
		{name: "empty username", info: &DMConnInfo{Addresses: parseTestAddresses("127.0.0.1")}, wantErr: true},
		{
			name: "single host",
			info: &DMConnInfo{Username: "SYSDBA", Password: "SYSDBA", Addresses: parseTestAddresses("127.0.0.1"), Port: 5236},
			want: "dm://SYSDBA:SYSDBA@127.0.0.1:5236",
		},
		{
			name: "default port",
			info: &DMConnInfo{Username: "u", Password: "p", Addresses: parseTestAddresses("127.0.0.1")},
			want: "dm://u:p@127.0.0.1:5236",
		},
		{
			name: "multi host",
			info: &DMConnInfo{Username: "u", Password: "p", Addresses: parseTestAddresses("127.0.0.1:1,127.0.0.2:2")},
			want: "dm://u:p@127.0.0.1:1,127.0.0.2:2",
		},
		{
			name: "ipv6",
			info: &DMConnInfo{Username: "u", Password: "p", Addresses: parseTestAddresses("::1"), Port: 5236},
			want: "dm://u:p@[::1]:5236",
		},
		{
			name:       "options sorted",
			info:       &DMConnInfo{Username: "u", Password: "p", Addresses: parseTestAddresses("127.0.0.1:5236")},
			urlOptions: map[string]string{"loginEncrypt": "false", "appName": "x"},
			want:       "dm://u:p@127.0.0.1:5236?appName=x&loginEncrypt=false",
		},
		{
			name: "empty address parts",
			info: &DMConnInfo{Username: "u", Password: "p", Addresses: parseTestAddresses(" , 127.0.0.1:5236 , ")},
			want: "dm://u:p@127.0.0.1:5236",
		},
		{
			name:    "username with colon",
			info:    &DMConnInfo{Username: "u:x", Addresses: parseTestAddresses("127.0.0.1:5236")},
			wantErr: true,
		},
		{
			name:    "username with question mark",
			info:    &DMConnInfo{Username: "u?x", Addresses: parseTestAddresses("127.0.0.1:5236")},
			wantErr: true,
		},
		{
			name:    "password with question mark",
			info:    &DMConnInfo{Username: "u", Password: "p?x", Addresses: parseTestAddresses("127.0.0.1:5236")},
			wantErr: true,
		},
		{
			name: "password special characters",
			info: &DMConnInfo{Username: "u", Password: "p@ss#1", Addresses: parseTestAddresses("h:1")},
			want: "dm://u:p@ss#1@h:1",
		},
		{
			name: "raw special credentials",
			info: &DMConnInfo{Username: "L337", Password: "S@meC001#Passw0rd!", Addresses: parseTestAddresses("192.168.20.10:5236")},
			want: "dm://L337:S@meC001#Passw0rd!@192.168.20.10:5236",
		},
		{
			// Direct mode must merge info.Props (with the same filtering as inline
			// mode) instead of silently dropping it
			name: "merges info props",
			info: &DMConnInfo{
				Username:  "u",
				Password:  "p",
				Addresses: parseTestAddresses("127.0.0.1:5236"),
				Props: map[string]string{
					"loginEncrypt":          "false",
					"appName":               "from-props",
					"user":                  "ignored",
					"sqldb:MaxOpenConns":    "10",
					ConfigDefaultStringSize: "255",
				},
			},
			urlOptions: map[string]string{"appName": "override"},
			want:       "dm://u:p@127.0.0.1:5236?appName=override&loginEncrypt=false",
		},
		{
			name: "group name reference",
			info: &DMConnInfo{Username: "u", Password: "p", GroupName: "TESTM"},
			want: "dm://u:p@TESTM",
		},
		{
			name:       "group name reference with props",
			info:       &DMConnInfo{Username: "u", Password: "p", GroupName: "TESTM"},
			urlOptions: map[string]string{"appName": "x"},
			want:       "dm://u:p@TESTM?appName=x",
		},
		{
			name: "group name reference with schema",
			info: &DMConnInfo{Username: "u", Password: "p", GroupName: "TESTM", Schema: "TEST"},
			want: "dm://u:p@TESTM?schema=TEST",
		},
		{
			name: "inline group",
			info: &DMConnInfo{Username: "SYSDBA", Password: "SYSDBA", Addresses: parseTestAddresses("127.0.0.1:5236"), GroupName: "TESTM"},
			want: "dm://SYSDBA:SYSDBA@TESTM?TESTM=(127.0.0.1:5236)",
		},
		{
			name: "inline group with schema",
			info: &DMConnInfo{Username: "u", Password: "p", Addresses: parseTestAddresses("127.0.0.1:5236"), GroupName: "SVC", Schema: "TEST"},
			want: "dm://u:p@SVC?SVC=(127.0.0.1:5236)&schema=TEST",
		},
		{
			name: "inline group multi host and ipv6",
			info: &DMConnInfo{Username: "u", Password: "p", Addresses: parseTestAddresses("[::1]:5236,127.0.0.2"), Port: 5236, GroupName: "SVC"},
			want: "dm://u:p@SVC?SVC=([::1]:5236,127.0.0.2:5236)",
		},
		{
			name: "inline group skips duplicate group prop",
			info: &DMConnInfo{
				Username:  "u",
				Password:  "p",
				Addresses: parseTestAddresses("127.0.0.1:5236"),
				GroupName: "SVC",
				Props:     map[string]string{"SVC": "evil", "appName": "x"},
			},
			want: "dm://u:p@SVC?SVC=(127.0.0.1:5236)&appName=x",
		},
		{
			name: "dotted schema omitted",
			info: &DMConnInfo{Username: "u", Password: "p", Addresses: parseTestAddresses("127.0.0.1:5236"), Schema: "MY.SCHEMA"},
			want: "dm://u:p@127.0.0.1:5236",
		},
		{
			name:    "invalid group name",
			info:    &DMConnInfo{Username: "u", Addresses: parseTestAddresses("127.0.0.1:5236"), GroupName: "BAD?NAME"},
			wantErr: true,
		},
		{
			name:    "inline group with unix socket",
			info:    &DMConnInfo{Username: "u", Addresses: []DMAddress{{Address: "/tmp/dm.sock"}}, GroupName: "SVC"},
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := buildDamengDSN(tt.info, tt.urlOptions)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("buildDamengDSN() = %q, want error", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("buildDamengDSN() error = %v, want nil", err)
			}
			if got != tt.want {
				t.Fatalf("buildDamengDSN() = %q, want %q", got, tt.want)
			}
		})
	}
}

// TestBuildDamengDSNRawCredentials pins that credentials are concatenated
// verbatim: the pinned driver splits userinfo at the last '@' and the first ':'
// and does not URL-decode, so an encoded password would fail authentication.
func TestBuildDamengDSNRawCredentials(t *testing.T) {
	info := &DMConnInfo{
		Username:  "L337",
		Password:  "S@meC001#Passw0rd!",
		Addresses: parseTestAddresses("192.168.20.10:5236"),
	}

	dsn, err := buildDamengDSN(info, nil)
	if err != nil {
		t.Fatalf("buildDamengDSN() error = %v, want nil", err)
	}

	want := "dm://L337:S@meC001#Passw0rd!@192.168.20.10:5236"
	if dsn != want {
		t.Fatalf("buildDamengDSN() = %q, want %q", dsn, want)
	}
	for _, encoded := range []string{"%40", "%23", "%21"} {
		if strings.Contains(dsn, encoded) {
			t.Fatalf("DSN %q must not URL-encode credentials (%s)", dsn, encoded)
		}
	}

	parsed, err := ParseConnString(dsn)
	if err != nil {
		t.Fatalf("ParseConnString(%q) error = %v, want nil", dsn, err)
	}
	if parsed.Username != info.Username || parsed.Password != info.Password {
		t.Fatalf("round trip credentials = (%q, %q), want (%q, %q)",
			parsed.Username, parsed.Password, info.Username, info.Password)
	}
}

func TestDamengDSN(t *testing.T) {
	tests := []struct {
		name      string
		username  string
		password  string
		port      int
		addresses []string
		options   []map[string]string
		want      string
	}{
		{name: "empty username", username: "", password: "p", port: 5236, addresses: []string{"host:1"}, want: ""},
		{name: "nil addresses", username: "u", password: "p", port: 5236, addresses: nil, want: ""},
		{name: "empty addresses", username: "u", password: "p", port: 5236, addresses: []string{}, want: ""},
		{
			name: "single host", username: "u", password: "p", port: 5236,
			addresses: []string{"127.0.0.1:5236"},
			want:      "dm://u:p@127.0.0.1:5236",
		},
		{
			name: "cluster", username: "u", password: "p", port: 5236,
			addresses: []string{"host1:1", "host2:2"},
			want:      "dm://u:p@host1:1,host2:2",
		},
		{
			name: "default port", username: "u", password: "p", port: 5236,
			addresses: []string{"localhost"},
			want:      "dm://u:p@localhost:5236",
		},
		{
			name: "bracketed ipv6", username: "u", password: "p", port: 5236,
			addresses: []string{"[::1]:5236"},
			want:      "dm://u:p@[::1]:5236",
		},
		{
			name: "bare ipv6 is an address", username: "u", password: "p", port: 5236,
			addresses: []string{"2001:db8::1:5236"},
			want:      "dm://u:p@[2001:db8::1:5236]:5236",
		},
		{
			name: "bare ipv6 without port", username: "u", password: "p", port: 5236,
			addresses: []string{"::1"},
			want:      "dm://u:p@[::1]:5236",
		},
		{
			name: "bracketed ipv6 without port", username: "u", password: "p", port: 5236,
			addresses: []string{"[::1]"},
			want:      "dm://u:p@[::1]:5236",
		},
		{
			name: "ipv4 without port", username: "u", password: "p", port: 5236,
			addresses: []string{"127.0.0.1"},
			want:      "dm://u:p@127.0.0.1:5236",
		},
		{
			name: "blank address skipped", username: "u", password: "p", port: 5236,
			addresses: []string{" ", "127.0.0.1:5236"},
			want:      "dm://u:p@127.0.0.1:5236",
		},
		{
			name: "options merged and sorted", username: "u", password: "p", port: 5236,
			addresses: []string{"127.0.0.1:5236"},
			options:   []map[string]string{{"b": "2", "a": "1"}, {"c": "3"}},
			want:      "dm://u:p@127.0.0.1:5236?a=1&b=2&c=3",
		},
		{
			name: "special characters in password", username: "u", password: "p@ss#1", port: 5236,
			addresses: []string{"h:1"},
			want:      "dm://u:p@ss#1@h:1",
		},
		{
			name: "all blank addresses", username: "u", password: "p", port: 5236,
			addresses: []string{" ", ""},
			want:      "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := damengDSN(tt.username, tt.password, tt.port, tt.addresses, tt.options...)
			if got != tt.want {
				t.Fatalf("damengDSN() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestConnOpen(t *testing.T) {
	t.Run("nil info", func(t *testing.T) {
		db, err := ConnOpen(nil)
		if !errors.Is(err, ErrIncorrectDBConnInfo) {
			t.Fatalf("ConnOpen(nil) error = %v, want %v", err, ErrIncorrectDBConnInfo)
		}
		if db != nil {
			t.Fatalf("ConnOpen(nil) db = %v, want nil", db)
		}
	})

	t.Run("invalid info", func(t *testing.T) {
		tests := []*DMConnInfo{
			{Username: "", Addresses: parseTestAddresses("127.0.0.1")},
			{Username: "SYSDBA", Addresses: []DMAddress{{Address: "bad host"}}},
			{Username: "SYSDBA"},
		}
		for _, info := range tests {
			db, err := ConnOpen(info)
			if !errors.Is(err, ErrIncorrectDBConnInfo) {
				t.Fatalf("ConnOpen(%+v) error = %v, want %v", info, err, ErrIncorrectDBConnInfo)
			}
			if db != nil {
				t.Fatalf("ConnOpen(%+v) db = %v, want nil", info, db)
			}
		}
	})

	t.Run("success direct", func(t *testing.T) {
		info := &DMConnInfo{
			Username:  "SYSDBA",
			Password:  "SYSDBA",
			Addresses: parseTestAddresses("127.0.0.1"),
			Port:      5236,
			Schema:    "TEST",
		}
		db, err := ConnOpen(info, &gorm.Config{DisableAutomaticPing: true})
		if err != nil {
			t.Fatalf("ConnOpen() error = %v, want nil", err)
		}
		if db == nil {
			t.Fatal("ConnOpen() db = nil, want non-nil")
		}
		sqlDB, err := db.DB()
		if err != nil {
			t.Fatalf("db.DB() error = %v", err)
		}
		t.Cleanup(func() { _ = sqlDB.Close() })

		dialector, ok := db.Dialector.(*dm.Dialector)
		if !ok {
			t.Fatalf("Dialector = %T, want *dm.Dialector", db.Dialector)
		}
		wantDSN := "dm://SYSDBA:SYSDBA@127.0.0.1:5236?appName=go-app&connectTimeout=15000&schema=TEST&socketTimeout=15"
		if dialector.DSN != wantDSN {
			t.Fatalf("DSN = %q, want %q", dialector.DSN, wantDSN)
		}
	})

	t.Run("success inline group", func(t *testing.T) {
		info := &DMConnInfo{
			Username:  "SYSDBA",
			Password:  "SYSDBA",
			Addresses: parseTestAddresses("127.0.0.1"),
			Port:      5236,
			Schema:    "TEST",
			GroupName: "TESTM",
		}
		db, err := ConnOpen(info, &gorm.Config{DisableAutomaticPing: true})
		if err != nil {
			t.Fatalf("ConnOpen() error = %v, want nil", err)
		}
		sqlDB, err := db.DB()
		if err != nil {
			t.Fatalf("db.DB() error = %v", err)
		}
		t.Cleanup(func() { _ = sqlDB.Close() })

		dialector := db.Dialector.(*dm.Dialector)
		wantDSN := "dm://SYSDBA:SYSDBA@TESTM?TESTM=(127.0.0.1:5236)&appName=go-app&connectTimeout=15000&schema=TEST&socketTimeout=15"
		if dialector.DSN != wantDSN {
			t.Fatalf("DSN = %q, want %q", dialector.DSN, wantDSN)
		}
	})

	t.Run("success group reference", func(t *testing.T) {
		info := &DMConnInfo{
			Username:  "SYSDBA",
			Password:  "SYSDBA",
			GroupName: "TESTM",
			Schema:    "TEST",
		}
		db, err := ConnOpen(info, &gorm.Config{DisableAutomaticPing: true})
		if err != nil {
			t.Fatalf("ConnOpen() error = %v, want nil", err)
		}
		sqlDB, err := db.DB()
		if err != nil {
			t.Fatalf("db.DB() error = %v", err)
		}
		t.Cleanup(func() { _ = sqlDB.Close() })

		dialector := db.Dialector.(*dm.Dialector)
		wantDSN := "dm://SYSDBA:SYSDBA@TESTM?appName=go-app&connectTimeout=15000&schema=TEST&socketTimeout=15"
		if dialector.DSN != wantDSN {
			t.Fatalf("DSN = %q, want %q", dialector.DSN, wantDSN)
		}
	})

	t.Run("applies dm config params", func(t *testing.T) {
		info := &DMConnInfo{
			Username:  "SYSDBA",
			Password:  "SYSDBA",
			Addresses: parseTestAddresses("127.0.0.1"),
			Port:      5236,
			Props: map[string]string{
				ConfigDefaultStringSize: "255",
				ConfigGormMode:          "1",
			},
		}
		db, err := ConnOpen(info, &gorm.Config{DisableAutomaticPing: true})
		if err != nil {
			t.Fatalf("ConnOpen() error = %v, want nil", err)
		}
		sqlDB, err := db.DB()
		if err != nil {
			t.Fatalf("db.DB() error = %v", err)
		}
		t.Cleanup(func() { _ = sqlDB.Close() })

		dialector := db.Dialector.(*dm.Dialector)
		if dialector.DefaultStringSize != 255 {
			t.Fatalf("DefaultStringSize = %d, want 255", dialector.DefaultStringSize)
		}
		if dialector.GormMode != 1 {
			t.Fatalf("GormMode = %d, want 1", dialector.GormMode)
		}
		if strings.Contains(dialector.DSN, "schema=") {
			t.Fatalf("DSN %q must not contain an empty schema property", dialector.DSN)
		}
		if strings.Contains(dialector.DSN, ConfigDefaultStringSize) || strings.Contains(dialector.DSN, ConfigGormMode) {
			t.Fatalf("DSN %q must not contain dm.Config struct keys", dialector.DSN)
		}
		wantDSN := "dm://SYSDBA:SYSDBA@127.0.0.1:5236?appName=go-app&connectTimeout=15000&socketTimeout=15"
		if dialector.DSN != wantDSN {
			t.Fatalf("DSN = %q, want %q", dialector.DSN, wantDSN)
		}
	})

	t.Run("invalid gorm props", func(t *testing.T) {
		info := &DMConnInfo{
			Username:  "SYSDBA",
			Password:  "SYSDBA",
			Addresses: parseTestAddresses("127.0.0.1"),
			Port:      5236,
			Props:     map[string]string{ConfigGormMode: "2"},
		}
		db, err := ConnOpen(info, &gorm.Config{DisableAutomaticPing: true})
		if err == nil {
			t.Fatal("ConnOpen() error = nil, want invalid GormMode error")
		}
		if db != nil {
			t.Fatalf("ConnOpen() db = %v, want nil", db)
		}
	})

	t.Run("invalid credentials", func(t *testing.T) {
		info := &DMConnInfo{
			Username:  "u:x",
			Password:  "p",
			Addresses: parseTestAddresses("127.0.0.1"),
			Port:      5236,
		}
		db, err := ConnOpen(info, &gorm.Config{DisableAutomaticPing: true})
		if err == nil {
			t.Fatal("ConnOpen() error = nil, want invalid credentials error")
		}
		if db != nil {
			t.Fatalf("ConnOpen() db = %v, want nil", db)
		}
	})

	t.Run("invalid group name", func(t *testing.T) {
		info := &DMConnInfo{
			Username:  "SYSDBA",
			Password:  "SYSDBA",
			Addresses: parseTestAddresses("127.0.0.1"),
			Port:      5236,
			GroupName: "BAD?NAME",
		}
		db, err := ConnOpen(info, &gorm.Config{DisableAutomaticPing: true})
		if !errors.Is(err, ErrIncorrectDBConnInfo) {
			t.Fatalf("ConnOpen() error = %v, want %v", err, ErrIncorrectDBConnInfo)
		}
		if db != nil {
			t.Fatalf("ConnOpen() db = %v, want nil", db)
		}
	})

	t.Run("explicit schema failure", func(t *testing.T) {
		// A schema containing '.' is not written to the DSN; instead "SET SCHEMA"
		// is executed explicitly after connecting. 127.0.0.1:1 refuses immediately,
		// so the error path can be tested without a database server.
		info := &DMConnInfo{
			Username:  "SYSDBA",
			Password:  "SYSDBA",
			Addresses: parseTestAddresses("127.0.0.1:1"),
			Schema:    "MY.SCHEMA",
		}

		type result struct {
			db  *gorm.DB
			err error
		}
		done := make(chan result, 1)
		go func() {
			db, err := ConnOpen(info, &gorm.Config{DisableAutomaticPing: true})
			done <- result{db: db, err: err}
		}()

		select {
		case res := <-done:
			if res.err == nil {
				t.Fatal("ConnOpen() error = nil, want SET SCHEMA failure")
			}
			if res.db != nil {
				t.Fatalf("ConnOpen() db = %v, want nil", res.db)
			}
		case <-time.After(30 * time.Second):
			t.Fatal("ConnOpen() hung while setting schema")
		}
	})
}

func TestQuoteDMIdentifier(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{"simple", "TEST", `"TEST"`},
		{"dotted", "MY.SCHEMA", `"MY.SCHEMA"`},
		{"embedded quote", `a"b`, `"a""b"`},
		{"embedded double quotes", `a""b`, `"a""""b"`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := quoteDMIdentifier(tt.in); got != tt.want {
				t.Fatalf("quoteDMIdentifier(%q) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}
}

func TestRedactConnString(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{"empty", "", ""},
		{"no credentials", "plainhost", "plainhost"},
		{"userinfo", "dm://user:secret@host", "dm://user:s******t@host"},
		{"query credentials", "dm://?user=admin&password=s3cr3t", "dm://?user=******&password=******"},
		{"both", "dm://u:pw@h?password=x", "dm://u:******@h?password=******"},
		{"non credential property", "dm://u:p@h?appName=x", "dm://u:******@h?appName=x"},
		{"special characters in password", "dm://L337:S@meC001#Passw0rd!@192.168.20.10:5236", "dm://L337:S****************!@192.168.20.10:5236"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := redactConnString(tt.in); got != tt.want {
				t.Fatalf("redactConnString(%q) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}
}

func TestParseConnStringRedactsCredentials(t *testing.T) {
	tests := []string{
		"dm://?user=admin&password=s3cr3t",
		"dm://S$VC?S$VC=(bad host:1)&password=s3cr3t",
	}

	for _, raw := range tests {
		t.Run(raw, func(t *testing.T) {
			_, err := ParseConnString(raw)
			if err == nil {
				t.Fatalf("ParseConnString(%q) error = nil, want error", raw)
			}
			msg := err.Error()
			if strings.Contains(msg, "s3cr3t") || strings.Contains(msg, "admin") {
				t.Fatalf("error leaks credentials: %q", msg)
			}
			if !strings.Contains(msg, "cannot resolve host list") && !strings.Contains(msg, "missing host or service name") {
				t.Fatalf("error = %q, want host-list context", msg)
			}
		})
	}
}

func TestCloseGormDB(t *testing.T) {
	closeGormDB(nil) // must not panic

	db := newOfflineGormDB(t, offlineDSN)
	closeGormDB(db) // close the pool; t.Cleanup closes it again (errors ignored)
}

func TestNormalizeDamengHost(t *testing.T) {
	tests := []struct {
		name string
		in   string
		port int
		want string
		ok   bool
	}{
		{"empty", "", 5236, "", false},
		{"blank", "  ", 5236, "", false},
		{"hostname", "localhost", 5236, "localhost:5236", true},
		{"padded hostname", "  localhost  ", 5236, "localhost:5236", true},
		{"hostname with port", "localhost:1234", 5236, "localhost:1234", true},
		{"ipv4", "127.0.0.1", 5236, "127.0.0.1:5236", true},
		{"ipv4 with port", "127.0.0.1:1234", 5236, "127.0.0.1:1234", true},
		{"bare ipv6", "::1", 5236, "[::1]:5236", true},
		{"bare ipv6 with numeric tail", "2001:db8::1:5236", 5236, "[2001:db8::1:5236]:5236", true},
		{"bracketed ipv6 with port", "[::1]:1234", 5236, "[::1]:1234", true},
		{"bracketed ipv6 without port", "[::1]", 5236, "[::1]:5236", true},
		{"malformed bracket", "[bad", 5236, "[bad", true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := normalizeDamengHost(tt.in, tt.port)
			if got != tt.want || ok != tt.ok {
				t.Fatalf("normalizeDamengHost(%q, %d) = (%q, %v), want (%q, %v)",
					tt.in, tt.port, got, ok, tt.want, tt.ok)
			}
		})
	}
}

func TestParseDBAddressWithDefault(t *testing.T) {
	tests := []struct {
		name      string
		in        string
		fallback  int
		wantValid bool
		want      []DMAddress
	}{
		{"blank", "", 5236, false, nil},
		{"only commas", ",", 5236, false, nil},
		{
			name: "default fallback", in: "localhost", fallback: 0, wantValid: true,
			want: []DMAddress{mustNewDMAddress("localhost", 5236)},
		},
		{
			name: "custom fallback", in: "localhost", fallback: 1234, wantValid: true,
			want: []DMAddress{mustNewDMAddress("localhost", 1234)},
		},
		{
			name: "negative fallback", in: "localhost", fallback: -1, wantValid: true,
			want: []DMAddress{mustNewDMAddress("localhost", 5236)},
		},
		{
			name: "explicit port wins", in: "localhost:9999", fallback: 1234, wantValid: true,
			want: []DMAddress{mustNewDMAddress("localhost", 9999)},
		},
		{
			name: "multiple", in: "a:1, b:2", fallback: 5236, wantValid: true,
			want: []DMAddress{
				mustNewDMAddress("a", 1),
				mustNewDMAddress("b", 2),
			},
		},
		{"invalid part", "a:1,bad host", 5236, false, nil},
		{
			name: "ipv6 zone", in: "fe80::1%eth0", fallback: 5236, wantValid: true,
			want: []DMAddress{mustNewDMAddress("fe80::1%eth0", 5236)},
		},
		// A zone containing brackets cannot be rendered in bracketed host:port form
		{"ipv6 zone with brackets", "0::0%]000", 5236, false, nil},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			valid, got := parseDBAddressWithDefault(tt.in, tt.fallback)
			if valid != tt.wantValid {
				t.Fatalf("parseDBAddressWithDefault(%q, %d) valid = %v, want %v", tt.in, tt.fallback, valid, tt.wantValid)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("parseDBAddressWithDefault(%q, %d) = %+v, want %+v", tt.in, tt.fallback, got, tt.want)
			}
		})
	}
}

func TestSentinelErrors(t *testing.T) {
	t.Run("connOpen", func(t *testing.T) {
		tests := []struct {
			name string
			info *DMConnInfo
			want error
		}{
			{"nil info", nil, ErrIncorrectDBConnInfo},
			{"empty username", &DMConnInfo{Addresses: parseTestAddresses("127.0.0.1")}, ErrIncorrectDBConnInfo},
			{"bad address", &DMConnInfo{Username: "u", Addresses: []DMAddress{{Address: "bad host"}}}, ErrInvalidAddress},
			{"port out of range", &DMConnInfo{Username: "u", Addresses: parseTestAddresses("127.0.0.1"), Port: 70000}, ErrInvalidAddress},
			{"bad group name", &DMConnInfo{Username: "u", Addresses: parseTestAddresses("127.0.0.1"), GroupName: "A=B"}, ErrInvalidParameter},
			{"bad username", &DMConnInfo{Username: "u:x", Addresses: parseTestAddresses("127.0.0.1")}, ErrInvalidParameter},
			{"bad gorm prop", &DMConnInfo{Username: "u", Addresses: parseTestAddresses("127.0.0.1"), Props: map[string]string{ConfigGormMode: "9"}}, ErrInvalidParameter},
		}

		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				db, err := ConnOpen(tt.info, &gorm.Config{DisableAutomaticPing: true})
				if !errors.Is(err, tt.want) {
					t.Fatalf("ConnOpen() error = %v, want errors.Is(_, %v)", err, tt.want)
				}
				if !errors.Is(err, ErrIncorrectDBConnInfo) {
					t.Fatalf("ConnOpen() error = %v, want errors.Is(_, ErrIncorrectDBConnInfo)", err)
				}
				if db != nil {
					t.Fatalf("ConnOpen() db = %v, want nil", db)
				}
			})
		}
	})

	t.Run("parseConnString", func(t *testing.T) {
		tests := []struct {
			name string
			raw  string
			want error
		}{
			{"empty", "", ErrInvalidConnectionString},
			{"missing scheme", "127.0.0.1:5236", ErrInvalidConnectionString},
			{"unsupported scheme", "pg://127.0.0.1:5236", ErrInvalidConnectionString},
			{"missing path", "dm://", ErrInvalidConnectionString},
			{"bad address", "dm://bad host", ErrInvalidAddress},
		}

		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				info, err := ParseConnString(tt.raw)
				if !errors.Is(err, tt.want) {
					t.Fatalf("ParseConnString(%q) error = %v, want errors.Is(_, %v)", tt.raw, err, tt.want)
				}
				if !errors.Is(err, ErrIncorrectDBConnInfo) {
					t.Fatalf("ParseConnString(%q) error = %v, want errors.Is(_, ErrIncorrectDBConnInfo)", tt.raw, err)
				}
				if info != nil {
					t.Fatalf("ParseConnString(%q) info = %v, want nil", tt.raw, info)
				}
			})
		}
	})
}

func TestValidateInfoPortFallback(t *testing.T) {
	info := &DMConnInfo{Username: "SYSDBA", Addresses: []DMAddress{{Address: "localhost", Port: 0, AddrType: AddrTypeHostname}}, Port: 1234}
	addresses, err := validateInfo(info)
	if err != nil {
		t.Fatalf("validateInfo() error = %v, want nil", err)
	}
	want := []DMAddress{mustNewDMAddress("localhost", 1234)}
	if !reflect.DeepEqual(addresses, want) {
		t.Fatalf("validateInfo() addresses = %+v, want %+v", addresses, want)
	}
}

func TestBuildConnStringRoundTrip(t *testing.T) {
	info := &DMConnInfo{
		Addresses: parseTestAddresses("127.0.0.1:5236,127.0.0.2:5236"),
		GroupName: "TESTM",
		Props:     map[string]string{"loginEncrypt": "false", "appName": "svc"},
	}

	built, err := buildConnString(info, info.GroupName)
	if err != nil {
		t.Fatalf("buildConnString() error = %v", err)
	}

	parsed, err := ParseConnString(built)
	if err != nil {
		t.Fatalf("ParseConnString(%q) error = %v", built, err)
	}
	if !reflect.DeepEqual(parsed.Addresses, info.Addresses) {
		t.Fatalf("Addresses = %q, want %q", parsed.Addresses, info.Addresses)
	}
	if !reflect.DeepEqual(parsed.Props, info.Props) {
		t.Fatalf("Props = %v, want %v", parsed.Props, info.Props)
	}
}
