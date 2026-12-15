package dmh

import (
	"errors"
	"strings"
	"testing"

	dm "dm/gorm"
	"gorm.io/gorm"
)

func TestConnParamKeysRegistered(t *testing.T) {
	seen := make(map[string]bool, len(dmConnParamKeys))
	for _, key := range dmConnParamKeys {
		if seen[key] {
			t.Fatalf("duplicate key %q in dmConnParamKeys", key)
		}
		seen[key] = true
	}

	for _, key := range []string{ConfigDefaultStringSize, ConfigGormMode} {
		if !seen[key] {
			t.Fatalf("key %q missing from dmConnParamKeys: %v", key, dmConnParamKeys)
		}
	}
	if seen[ConnPropConnectTimeout] {
		t.Fatalf("connectTimeout is a DSN property, not a dm.Config key: %v", dmConnParamKeys)
	}
}

func TestApplyParamsToConfig(t *testing.T) {
	tests := []struct {
		name     string
		props    map[string]string
		wantSize uint
		wantMode int
		wantErr  bool
	}{
		{"nil props", nil, 0, 0, false},
		{"empty props", map[string]string{}, 0, 0, false},
		{"default string size", map[string]string{ConfigDefaultStringSize: "255"}, 255, 0, false},
		{"default string size min", map[string]string{ConfigDefaultStringSize: "1"}, 1, 0, false},
		{"default string size max", map[string]string{ConfigDefaultStringSize: "32767"}, 32767, 0, false},
		{"default string size non-numeric", map[string]string{ConfigDefaultStringSize: "abc"}, 0, 0, true},
		{"default string size negative", map[string]string{ConfigDefaultStringSize: "-1"}, 0, 0, true},
		{"default string size overflow", map[string]string{ConfigDefaultStringSize: "4294967296"}, 0, 0, true},
		{"default string size zero", map[string]string{ConfigDefaultStringSize: "0"}, 0, 0, true},
		{"default string size too large", map[string]string{ConfigDefaultStringSize: "32768"}, 0, 0, true},
		{"default string size empty", map[string]string{ConfigDefaultStringSize: ""}, 0, 0, false},
		{"gorm mode mysql", map[string]string{ConfigGormMode: "1"}, 0, 1, false},
		{"gorm mode dm", map[string]string{ConfigGormMode: "0"}, 0, 0, false},
		{"gorm mode negative", map[string]string{ConfigGormMode: "-1"}, 0, 0, true},
		{"gorm mode out of range", map[string]string{ConfigGormMode: "2"}, 0, 0, true},
		{"gorm mode non-numeric", map[string]string{ConfigGormMode: "abc"}, 0, 0, true},
		{"both", map[string]string{ConfigDefaultStringSize: "128", ConfigGormMode: "1"}, 128, 1, false},
		{"keys are case sensitive", map[string]string{strings.ToLower(ConfigDefaultStringSize): "255", strings.ToLower(ConfigGormMode): "1"}, 0, 0, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := &dm.Config{}
			err := applyParamsToConfig(&DMConnInfo{Props: tt.props}, cfg)
			if (err != nil) != tt.wantErr {
				t.Fatalf("applyParamsToConfig(%v) error = %v, wantErr %v", tt.props, err, tt.wantErr)
			}
			if cfg.DefaultStringSize != tt.wantSize || cfg.GormMode != tt.wantMode {
				t.Fatalf("DefaultStringSize = %d, GormMode = %d, want %d, %d",
					cfg.DefaultStringSize, cfg.GormMode, tt.wantSize, tt.wantMode)
			}
		})
	}
}

func TestConfigureSqlDB(t *testing.T) {
	t.Run("nil db", func(t *testing.T) {
		if err := configureSqlDB(nil, nil); err == nil {
			t.Fatal("configureSqlDB(nil, nil) error = nil, want error")
		}
	})

	t.Run("nil params", func(t *testing.T) {
		db := newOfflineGormDB(t, offlineDSN)
		if err := configureSqlDB(db, nil); err != nil {
			t.Fatalf("configureSqlDB(db, nil) error = %v, want nil", err)
		}
	})

	t.Run("invalid connection pool", func(t *testing.T) {
		// A gorm.DB without ConnPool in Config cannot expose *sql.DB
		db := &gorm.DB{Config: &gorm.Config{}}
		if err := configureSqlDB(db, map[string]string{"k": "v"}); !errors.Is(err, gorm.ErrInvalidDB) {
			t.Fatalf("configureSqlDB(db, ...) error = %v, want %v", err, gorm.ErrInvalidDB)
		}
	})

	t.Run("applies valid params", func(t *testing.T) {
		db := newOfflineGormDB(t, offlineDSN)
		params := map[string]string{
			SQLDBMaxIdleConns:    "3",
			SQLDBMaxOpenConns:    "9",
			SQLDBConnMaxLifetime: "1m",
			SQLDBConnMaxIdleTime: "30s",
		}
		if err := configureSqlDB(db, params); err != nil {
			t.Fatalf("configureSqlDB(db, %v) error = %v, want nil", params, err)
		}

		sqlDB, err := db.DB()
		if err != nil {
			t.Fatalf("db.DB() error = %v", err)
		}
		if got := sqlDB.Stats().MaxOpenConnections; got != 9 {
			t.Fatalf("MaxOpenConnections = %d, want 9", got)
		}
	})

	t.Run("ignores invalid params", func(t *testing.T) {
		db := newOfflineGormDB(t, offlineDSN)
		params := map[string]string{
			SQLDBMaxIdleConns:    "-1",
			SQLDBMaxOpenConns:    "abc",
			SQLDBConnMaxLifetime: "-1s",
			SQLDBConnMaxIdleTime: "abc",
		}
		if err := configureSqlDB(db, params); err != nil {
			t.Fatalf("configureSqlDB(db, %v) error = %v, want nil", params, err)
		}

		sqlDB, err := db.DB()
		if err != nil {
			t.Fatalf("db.DB() error = %v", err)
		}
		if got := sqlDB.Stats().MaxOpenConnections; got != 0 {
			t.Fatalf("MaxOpenConnections = %d, want 0 (unchanged)", got)
		}
	})
}
