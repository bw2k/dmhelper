package dmh

import (
	dm "dm/gorm"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"gorm.io/gorm"
)

// Driver connection property keys keep the driver's spelling. The driver
// lowercases keys when looking them up, so the driver matches them
// case-insensitively. Values in [DMConnInfo].Props with these keys are
// forwarded into the DSN query string; dmh does not interpret most of them.
//
// dmh handles a few keys itself:
//   - ConnPropUser and ConnPropPassword are dropped from the DSN; credentials
//     come from DMConnInfo.Username and Password.
//   - ConnPropSchema is managed from DMConnInfo.Schema; any casing of the key
//     in Props is replaced.
//   - ConnPropSocketTimeout defaults to 15 seconds and bounds dialing, while
//     ConnPropConnectTimeout is retained for compatibility and does not bound
//     dialing.
//   - ConnPropDoSwitch controls driver reconnects; see [ConnOpen] for the
//     dotted-schema caveat.
const (
	// Connection / timeout / identity
	ConnPropConnectTimeout = "connectTimeout"
	ConnPropSocketTimeout  = "socketTimeout" // Seconds; bounds net.DialTimeout (default 15)
	ConnPropSessionTimeout = "sessionTimeout"
	ConnPropHost           = "host"
	ConnPropPort           = "port"
	ConnPropUser           = "user"     // Excluded by isCredentialKey; not propagated to the DSN
	ConnPropPassword       = "password" // Excluded by isCredentialKey; not propagated to the DSN
	ConnPropUrl            = "url"
	ConnPropDialName       = "dialName"
	ConnPropAppName        = "appName"
	ConnPropSchema         = "schema"

	// Execution / result set
	ConnPropAutoCommit           = "autoCommit"
	ConnPropMaxRows              = "maxRows"
	ConnPropRowPrefetch          = "rowPrefetch"
	ConnPropBufPrefetch          = "bufPrefetch"
	ConnPropLobMode              = "LobMode"
	ConnPropAlwayseAllowCommit   = "AlwayseAllowCommit"
	ConnPropBatchType            = "batchType"
	ConnPropBatchNotOnCall       = "batchNotOnCall"
	ConnPropContinueBatchOnError = "continueBatchOnError"
	ConnPropBatchAllowMaxErrors  = "batchAllowMaxErrors"
	ConnPropIsBdtaRS             = "isBdtaRS"
	ConnPropClobAsString         = "clobAsString"
	ConnPropClobToBytes          = "clobToBytes"
	ConnPropStmtPoolSize         = "StmtPoolSize"
	ConnPropEscapeProcess        = "escapeProcess"
	ConnPropKeywords             = "keywords"
	ConnPropColumnNameUpperCase  = "columnNameUpperCase"
	ConnPropColumnNameCase       = "columnNameCase"

	// Read/write splitting / service name
	ConnPropRwSeparate           = "rwSeparate"
	ConnPropRwPercent            = "rwPercent"
	ConnPropRwAutoDistribute     = "rwAutoDistribute"
	ConnPropRwStandby            = "rwStandby"
	ConnPropRwHA                 = "rwHA"
	ConnPropRwIgnoreSql          = "rwIgnoreSql"
	ConnPropRwStandbyRecoverTime = "rwStandbyRecoverTime"
	ConnPropLoginPrimary         = "loginPrimary"
	ConnPropLoginMode            = "loginMode"
	ConnPropLoginStatus          = "loginStatus"
	ConnPropLoginDscCtrl         = "loginDscCtrl"
	ConnPropEpSelector           = "epSelector"
	ConnPropPrimaryKey           = "primaryKey"
	ConnPropSwitchTimes          = "switchTimes"
	ConnPropSwitchInterval       = "switchInterval"
	ConnPropDoSwitch             = "doSwitch"
	ConnPropCluster              = "cluster"
	ConnPropDriverReconnect      = "driverReconnect"
	ConnPropDbAliveCheckFreq     = "dbAliveCheckFreq"

	// Compression / encryption / compatibility
	ConnPropCompress              = "compress"
	ConnPropCompressId            = "compressId"
	ConnPropIsCompress            = "isCompress"
	ConnPropLoginEncrypt          = "loginEncrypt"
	ConnPropCommunicationEncrypt  = "communicationEncrypt"
	ConnPropDirect                = "direct"
	ConnPropDec2Double            = "dec2double"
	ConnPropCompatibleMode        = "compatibleMode"
	ConnPropComOra                = "comOra"
	ConnPropCipherPath            = "cipherPath"
	ConnPropLoginCertificate      = "loginCertificate"
	ConnPropSslCertPath           = "sslCertPath"
	ConnPropSslKeyPath            = "sslKeyPath"
	ConnPropSslFilesPath          = "sslFilesPath"
	ConnPropKerberosLoginConfPath = "kerberosLoginConfPath"
	ConnPropUKeyName              = "uKeyName"
	ConnPropUKeyPin               = "uKeyPin"
	ConnPropOsAuthType            = "osAuthType"

	// Logging / monitoring
	ConnPropLogDir               = "logDir"
	ConnPropLogLevel             = "logLevel"
	ConnPropLogFlushFreq         = "logFlushFreq"
	ConnPropLogBufferSize        = "logBufferSize"
	ConnPropLogBufferPoolSize    = "logBufferPoolSize"
	ConnPropLogFlusherQueueSize  = "logFlusherQueueSize"
	ConnPropStatEnable           = "statEnable"
	ConnPropStatDir              = "statDir"
	ConnPropStatFlushFreq        = "statFlushFreq"
	ConnPropStatSlowSqlCount     = "statSlowSqlCount"
	ConnPropStatHighFreqSqlCount = "statHighFreqSqlCount"
	ConnPropStatSqlMaxCount      = "statSqlMaxCount"
	ConnPropStatSqlRemoveMode    = "statSqlRemoveMode"

	// Miscellaneous
	ConnPropTimeZone            = "timeZone"
	ConnPropEnRsCache           = "enRsCache"
	ConnPropRsCacheSize         = "rsCacheSize"
	ConnPropRsRefreshFreq       = "rsRefreshFreq"
	ConnPropLanguage            = "language"
	ConnPropMppLocal            = "mppLocal"
	ConnPropOsName              = "osName"
	ConnPropAddressRemap        = "addressRemap"
	ConnPropUserRemap           = "userRemap"
	ConnPropDatabaseProductName = "databaseProductName"
	ConnPropCatalog             = "catalog"
	ConnPropServerOption        = "serverOption"
)

// dm.Config struct field keys. These keys are not written to the DSN query;
// they are consumed by ConnOpen and applied to dm.Config. Keys must match the
// listed spelling exactly.
//
//   - ConfigDefaultStringSize must be an integer in [1, 32767].
//   - ConfigGormMode must be 0 (dm) or 1 (mysql).
//
// Empty values are ignored; invalid values make [ConnOpen] return an error
// wrapping [ErrInvalidParameter].
const (
	ConfigDefaultStringSize = "DefaultStringSize"
	ConfigGormMode          = "GormMode"
)

// sql.DB connection pool parameters. Keys with the SqlDBPropPrefix ("sqldb:")
// are excluded from the driver DSN and applied to the underlying *sql.DB after
// GORM opens. Keys must match the listed spelling exactly. Values that are not
// valid non-negative integers (counts) or non-negative time.Duration strings
// (lifetimes) are ignored.
//
//   - SQLDBMaxIdleConns sets the maximum number of idle connections (default 2).
//   - SQLDBMaxOpenConns sets the maximum number of open connections (default 0,
//     unlimited).
//   - SQLDBConnMaxLifetime sets the maximum connection lifetime (default 0,
//     unlimited).
//   - SQLDBConnMaxIdleTime sets the maximum idle time (default 0, unlimited).
const (
	SqlDBPropPrefix = "sqldb:"

	SQLDBMaxIdleConns    = "sqldb:MaxIdleConns"    // int; default 2
	SQLDBMaxOpenConns    = "sqldb:MaxOpenConns"    // int; default 0 (unlimited)
	SQLDBConnMaxLifetime = "sqldb:ConnMaxLifetime" // duration string; default 0 (unlimited)
	SQLDBConnMaxIdleTime = "sqldb:ConnMaxIdleTime" // duration string; default 0 (unlimited)
)

// dmConnParamKeys are the property keys mapped to dm.Config fields and consumed
// by applyParamsToConfig; they are not written to the DSN query string.
var dmConnParamKeys = []string{
	ConfigDefaultStringSize,
	ConfigGormMode,
}

// skipDriverProp reports whether a property key must be excluded from the driver
// DSN: credential keys are promoted to userinfo, sqldb: keys configure the
// connection pool, and dm.Config field keys are applied separately.
func skipDriverProp(key string) bool {
	return isCredentialKey(key) ||
		strings.HasPrefix(strings.ToLower(key), SqlDBPropPrefix) ||
		isDMConfigStructKey(key)
}

// mergeDSNProps merges info.Props (base) with urlOptions (overrides), discarding
// keys for which skip returns true.
func mergeDSNProps(info *DMConnInfo, skip func(string) bool, urlOptions ...map[string]string) url.Values {
	props := url.Values{}
	if info != nil {
		for k, v := range info.Props {
			if skip(k) {
				continue
			}
			props.Set(k, v)
		}
	}
	for _, opt := range urlOptions {
		for k, v := range opt {
			if skip(k) {
				continue
			}
			props.Set(k, v)
		}
	}
	return props
}

// isDMConfigStructKey reports whether key is a dm.Config field key. Such keys are
// consumed by dm.Config fields and must not be written to the DSN query string.
func isDMConfigStructKey(key string) bool {
	lk := strings.ToLower(key)
	return lk == strings.ToLower(ConfigDefaultStringSize) ||
		lk == strings.ToLower(ConfigGormMode)
}

// applyParamsToConfig writes connection parameters from info into cfg, returning
// an error for invalid values.
func applyParamsToConfig(info *DMConnInfo, cfg *dm.Config) error {
	for _, key := range dmConnParamKeys {
		value := info.getPropOrDefault(key, "")
		if value == "" {
			continue
		}

		switch key {
		case ConfigDefaultStringSize:
			size, err := strconv.ParseUint(value, 10, 32)
			if err != nil || size < 1 || size > 32767 {
				return fmt.Errorf("%w: %s must be an integer in [1, 32767], got %q", ErrInvalidParameter, ConfigDefaultStringSize, value)
			}
			cfg.DefaultStringSize = uint(size)
		case ConfigGormMode:
			// Compatibility mode: 0 = dm, 1 = mysql
			mode, err := strconv.Atoi(value)
			if err != nil || (mode != 0 && mode != 1) {
				return fmt.Errorf("%w: %s must be 0 (dm) or 1 (mysql), got %q", ErrInvalidParameter, ConfigGormMode, value)
			}
			cfg.GormMode = mode
		}
	}
	return nil
}

// configureSqlDB configures the sql.DB pool parameters behind a GORM DB handle.
func configureSqlDB(gormDB *gorm.DB, params map[string]string) error {
	if gormDB == nil {
		return errors.New("invalid database target to configure")
	}
	if params == nil {
		return nil
	}

	sqlDB, err := gormDB.DB()
	if err != nil {
		return err
	}

	if val, ok := getValidIntVal(SQLDBMaxIdleConns, params); ok {
		sqlDB.SetMaxIdleConns(val)
	}
	if val, ok := getValidIntVal(SQLDBMaxOpenConns, params); ok {
		sqlDB.SetMaxOpenConns(val)
	}
	if val, ok := getValidDuration(SQLDBConnMaxLifetime, params); ok {
		sqlDB.SetConnMaxLifetime(val)
	}
	if val, ok := getValidDuration(SQLDBConnMaxIdleTime, params); ok {
		sqlDB.SetConnMaxIdleTime(val)
	}

	return nil
}
