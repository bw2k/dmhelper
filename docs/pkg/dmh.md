# Package dmh

`import "github.com/bw2k/dmhelper/pkg/dmh"`

This is a static, pkg.go.dev-style snapshot of the package documentation
generated from the source in `pkg/dmh`. The `dm` driver module is provided
locally through a `replace` directive and is not published, so pkg.go.dev cannot
build this package remotely; run `go doc ./pkg/dmh` locally for the live view.

## Overview

Package dmh provides GORM v2 connection helpers for Dameng databases: address
parsing, DSN construction and parsing, and connection configuration.

### Quick start

Build a [DMConnInfo](#type-dmconninfo) with
[NewConnInfo](#func-newconninfo) (from a host:port list) or
[ParseConnString](#func-parseconnstring) (from a DSN), optionally set its `Props`
field, and pass it to [ConnOpen](#func-connopen). `ConnOpen` returns a `*gorm.DB`
configured with the Dameng GORM v2 dialect. Close the underlying `*sql.DB`
returned by `db.DB()` when finished.

### DSN forms

`ConnOpen` derives one of three driver DSNs from `GroupName` and `Addresses`:

- Direct: `dm://user:pass@hosts[?k=v]` (`GroupName` empty)
- Service name: `dm://user:pass@Group[?k=v]` (`GroupName` set, `Addresses`
  empty, so the actual hosts are resolved from the service name)
- Inline EP group: `dm://user:pass@Group?Group=(hosts)[&k=v]` (both set)

`ParseConnString` parses these three driver forms (userinfo, `GroupName`, and
schema path) as well as the credential-free serialized form.

### Connection properties

The `Props` field of [DMConnInfo](#type-dmconninfo) carries three independent
kinds of settings:

- Driver properties (the `ConnProp*` constants and any other driver key) are
  merged into the DSN query string. The driver matches them case-insensitively.
  User and password keys are excluded because credentials come from `Username`
  and `Password`.
- `database/sql` pool settings prefixed with `sqldb:` (the `SQLDB*` constants)
  configure the connection pool instead of the DSN. Their keys must match the
  listed spelling exactly; invalid or negative values are ignored.
- `dm.Config` field keys (the `Config*` constants) are applied to the dialector
  config and are excluded from the DSN. Their keys must match exactly; invalid
  values make `ConnOpen` return an error wrapping `ErrInvalidParameter`.

`ConnOpen` always sets `appName` (default `"go-app"`), `connectTimeout`
(default `"15000"` ms), and `socketTimeout` (default `"15"` seconds) in the DSN.
Values in `Props` override these defaults.

### Security and trust boundary

The `Props` field of [DMConnInfo](#type-dmconninfo) is merged into the driver DSN
in all three modes (credential keys, `sqldb:` pool parameter keys, and
`dm.Config` field keys are excluded). Some properties make the driver read and
write local files (`svcConfPath`, `confPath`, `logDir`, `statDir`), so treat
`Props` as trusted configuration and never pass untrusted input.

Credentials are concatenated into the DSN verbatim because the driver does not
perform URL decoding. The username must not contain `:` or `?`, and the password
must not contain `?`; `@` and `#` are safe. Violations are reported as errors by
`ConnOpen` and `ParseConnString`.

The default `socketTimeout` (15 seconds) bounds dialing; `connectTimeout` is
retained for compatibility only and does not bound dialing; a custom dialer
bypasses the timeout entirely.

A service name (group name) may contain only letters, digits, `_`, `.`, and `-`,
because it is concatenated verbatim as a DSN query property key.

### Schema selection

In the pinned driver version, the `/schemaName` path is honored only in direct
mode; both group modes parse and discard it. Schema is therefore always emitted
as the DSN `schema` property, which the driver applies with `SET SCHEMA` on each
new physical connection. A schema containing `.` cannot be set from the DSN;
`ConnOpen` wraps `driver.Connector` to execute `SET SCHEMA "<escaped identifier>"`
on every connection. The wrapper covers connections created by `database/sql`,
but driver-initiated reconnects (`doSwitch`) may bypass it; disable `doSwitch`
when relying on a dotted schema across reconnects.

### Logging

Logging is disabled by default. Call [SetLogger](#func-setlogger) with a
`*slog.Logger` to enable it, or `nil` to disable it. When disabled, `ConnOpen`
performs no logging work at all (it builds no properties and does not redact the
DSN).

### Errors

Invalid input is reported via `ErrIncorrectDBConnInfo` and the wrapped
`ErrInvalidConnectionString`, `ErrInvalidAddress`, and `ErrInvalidParameter`;
callers can use `errors.Is` for fine-grained inspection.

## Index

- [Constants](#constants)
  - [Driver connection properties](#driver-connection-properties)
  - [dm.Config fields](#dmconfig-fields)
  - [sql.DB pool parameters](#sqldb-pool-parameters)
- [Variables](#variables)
- [Functions](#functions)
  - [func ConnOpen](#func-connopen)
  - [func DriverVersion](#func-driverversion)
  - [func SetLogger](#func-setlogger)
- [Types](#types)
  - [type AddrType](#type-addrtype)
  - [type DMAddress](#type-dmaddress)
    - [func NewDMAddress](#func-newdmaddress)
    - [func (da *DMAddress) String() string](#func-da-dmaddress-string)
  - [type DMConnInfo](#type-dmconninfo)
    - [func NewConnInfo](#func-newconninfo)
    - [func ParseConnString](#func-parseconnstring)

## Constants

### Driver connection properties

The `ConnProp*` constants keep the driver's spelling. The driver lowercases keys
when looking them up, so the driver matches them case-insensitively. Values in
`DMConnInfo.Props` with these keys are forwarded into the DSN query string; dmh
does not interpret most of them.

dmh handles a few keys itself:

- `ConnPropUser` and `ConnPropPassword` are dropped from the DSN; credentials
  come from `DMConnInfo.Username` and `Password`.
- `ConnPropSchema` is managed from `DMConnInfo.Schema`; any casing of the key in
  `Props` is replaced.
- `ConnPropSocketTimeout` defaults to 15 seconds and bounds dialing, while
  `ConnPropConnectTimeout` is retained for compatibility and does not bound
  dialing.
- `ConnPropDoSwitch` controls driver reconnects; see
  [ConnOpen](#func-connopen) for the dotted-schema caveat.

The individual property meanings are defined by the Dameng driver documentation.

#### Connection / timeout / identity

```go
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
)
```

#### Execution / result set

```go
const (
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
)
```

#### Read/write splitting / service name

```go
const (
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
)
```

#### Compression / encryption / compatibility

```go
const (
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
)
```

#### Logging / monitoring

```go
const (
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
)
```

#### Miscellaneous

```go
const (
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
```

### dm.Config fields

These keys are consumed into `dm.Config` and excluded from the DSN query. Keys
must match the listed spelling exactly. Empty values are ignored; invalid values
make [ConnOpen](#func-connopen) return an error wrapping `ErrInvalidParameter`.

| Constant | Value | Description |
| --- | --- | --- |
| `ConfigDefaultStringSize` | `"DefaultStringSize"` | Integer in `[1, 32767]`. |
| `ConfigGormMode` | `"GormMode"` | `0` (dm) or `1` (mysql). |

### sql.DB pool parameters

Keys with the `SqlDBPropPrefix` (`"sqldb:"`) are excluded from the driver DSN
and applied to the underlying `*sql.DB` after GORM opens. Keys must match the
listed spelling exactly. Values that are not valid non-negative integers
(counts) or non-negative `time.Duration` strings (lifetimes) are ignored.

| Constant | Value | Description |
| --- | --- | --- |
| `SqlDBPropPrefix` | `"sqldb:"` | Prefix identifying a `sql.DB` pool parameter. |
| `SQLDBMaxIdleConns` | `"sqldb:MaxIdleConns"` | Maximum number of idle connections (default 2). |
| `SQLDBMaxOpenConns` | `"sqldb:MaxOpenConns"` | Maximum number of open connections (default 0, unlimited). |
| `SQLDBConnMaxLifetime` | `"sqldb:ConnMaxLifetime"` | Maximum connection lifetime (default 0, unlimited). |
| `SQLDBConnMaxIdleTime` | `"sqldb:ConnMaxIdleTime"` | Maximum idle time (default 0, unlimited). |

## Variables

```go
var (
	// ErrIncorrectDBConnInfo indicates invalid database connection information
	ErrIncorrectDBConnInfo = errors.New("incorrect database connection information, check username, password, address, port and type")
	// ErrInvalidConnectionString indicates a malformed connection string; it wraps ErrIncorrectDBConnInfo
	ErrInvalidConnectionString = fmt.Errorf("%w: invalid connection string", ErrIncorrectDBConnInfo)
	// ErrInvalidAddress indicates an invalid database address or port; it wraps ErrIncorrectDBConnInfo
	ErrInvalidAddress = fmt.Errorf("%w: invalid address", ErrIncorrectDBConnInfo)
	// ErrInvalidParameter indicates an invalid connection parameter; it wraps ErrIncorrectDBConnInfo
	ErrInvalidParameter = fmt.Errorf("%w: invalid parameter", ErrIncorrectDBConnInfo)
)
```

`ErrInvalidConnectionString`, `ErrInvalidAddress`, and `ErrInvalidParameter`
wrap `ErrIncorrectDBConnInfo`, so `errors.Is(err, ErrIncorrectDBConnInfo)` is
true for all of them. Use the finer-grained sentinel to distinguish errors:

```go
if errors.Is(err, dmh.ErrInvalidAddress) {
	// handle an invalid database address or port
}
```

## Functions

### func ConnOpen

```go
func ConnOpen(info *DMConnInfo, gormOpts ...gorm.Option) (*gorm.DB, error)
```

ConnOpen creates a GORM connection to a Dameng database.

ConnOpen validates `info`, builds the driver DSN from it (see
[DSN forms](#dsn-forms) in the package overview), opens a `database/sql` pool
using the registered `"dm"` driver, and passes the pool to `gorm.Open` with the
Dameng GORM v2 dialector. `gormOpts` are forwarded to `gorm.Open`.

The DSN always carries the `appName` (default `"go-app"`), `connectTimeout`
(default `"15000"` ms), and `socketTimeout` (default `"15"` seconds) properties;
values in `info.Props` override the defaults. `socketTimeout` bounds dialing,
`connectTimeout` is retained for compatibility only and does not bound dialing,
and a custom dialer bypasses the timeout entirely. See
[DMConnInfo](#type-dmconninfo) for how `Props` entries are split between driver
DSN properties, `sqldb:` pool settings, and `dm.Config` fields. Pool settings
are applied to the underlying `*sql.DB` after GORM opens; invalid pool values
are ignored.

A plain schema is emitted as the DSN `schema` property. For a schema containing
`.`, ConnOpen installs a `driver.Connector` wrapper that executes `SET SCHEMA`
on every new physical connection; driver-initiated reconnects triggered by
`doSwitch` may bypass this wrapper, so disable `doSwitch` when the dotted schema
must survive such reconnects.

Logging is opt-in via [SetLogger](#func-setlogger); when enabled, ConnOpen logs
connection attempts and failures with credentials redacted. On any failure after
the pool is opened, the pool is closed before returning.

Errors caused by invalid connection information wrap `ErrIncorrectDBConnInfo` (or
its finer-grained subtypes `ErrInvalidAddress` and `ErrInvalidParameter`) and can
be matched with `errors.Is`. Errors returned by the driver or by the
`database/sql` configuration are returned with context.

#### Example

This example requires a running Dameng server, so it has no output and is only
compiled by `go test`.

```go
info, err := dmh.NewConnInfo("SYSDBA", "SYSDBA", "127.0.0.1:5236", "", "SYSDBA", 0)
if err != nil {
	log.Fatal(err)
}
info.Props = map[string]string{
	dmh.SQLDBMaxOpenConns: "20",
	dmh.SQLDBMaxIdleConns: "10",
}

db, err := dmh.ConnOpen(info)
if err != nil {
	log.Fatal(err)
}
sqlDB, err := db.DB()
if err != nil {
	log.Fatal(err)
}
defer func() { _ = sqlDB.Close() }()
```

### func DriverVersion

```go
func DriverVersion() string
```

DriverVersion returns the version reported by the Dameng driver package linked
into the build (`dm.GetDriverVersion`), not the dmhelper module version. With the
local replace of `dm` by `third_party/dm`, it reflects the driver source
extracted there and changes only when that source is replaced.

### func SetLogger

```go
func SetLogger(l *slog.Logger)
```

SetLogger sets the package-wide logger used by dmh. Logging is disabled by
default; passing `nil` disables it again. SetLogger is safe for concurrent use
and affects subsequent [ConnOpen](#func-connopen) calls.

When enabled, ConnOpen logs connection attempts and successful connections at
Debug level and failures at Error level, with credentials redacted from the DSN.
SetLogger does not configure GORM's logger; pass `gorm.Config.Logger` through
ConnOpen's `gormOpts` to control GORM logging.

## Types

### type AddrType

```go
type AddrType byte
```

AddrType represents the type of a database address.

```go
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
```

### type DMAddress

```go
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
```

DMAddress represents a database address (host/IP plus port).

#### func NewDMAddress

```go
func NewDMAddress(addr string, port int) (DMAddress, error)
```

NewDMAddress creates a DMAddress and derives `AddrType` from `addr`. Leading and
trailing whitespace in `addr` is trimmed. `addr` must be a bare hostname or IP
(IPv4 or IPv6, not `host:port`); `port` is given explicitly (0 means the default
port 5236). If the address is invalid or the port is out of range, it returns
the zero DMAddress and an error wrapping `ErrInvalidAddress`.

##### Example

```go
addr, err := dmh.NewDMAddress("2001:db8::1", 0)
if err != nil {
	log.Fatal(err)
}
fmt.Println(addr.String())

_, err = dmh.NewDMAddress("127.0.0.1:5236", 0)
fmt.Println(errors.Is(err, dmh.ErrInvalidAddress))
// Output:
// [2001:db8::1]:5236
// true
```

#### func (da *DMAddress) String() string

```go
func (da *DMAddress) String() string
```

String returns the string form of `da`, in `host:port` form suitable for a host
list: IPv6 addresses are bracketed. The port is omitted when `da.Port` is not
positive. A nil receiver returns `"<nil>"`. If `da.AddrType` is `AddrTypeInvalid`
it is re-derived from `Address`, so a DMAddress struct literal can omit
`AddrType`; if `Address` still cannot be classified, String returns
`"<invalid>"`.

##### Example

```go
addresses := []dmh.DMAddress{
	{Address: "db.example.com", Port: 5236},
	{Address: "2001:db8::1"},
	{Address: "2001:db8::1", Port: 5236},
}
for _, addr := range addresses {
	fmt.Println(addr.String())
}
// Output:
// db.example.com:5236
// [2001:db8::1]
// [2001:db8::1]:5236
```

### type DMConnInfo

```go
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
```

DMConnInfo represents database connection information.

Construct a DMConnInfo with NewConnInfo or ParseConnString, or as a struct
literal with a Username and at least one address or a GroupName. The zero value
is not valid.

#### func NewConnInfo

```go
func NewConnInfo(username, password, address, groupName, schema string, port int) (*DMConnInfo, error)
```

NewConnInfo creates a DMConnInfo from a string address, so a `host:port` list can
be passed directly.

`address` follows the same syntax as the `ParseConnString` authority: comma
separated, containing IPv4, IPv6, or hostnames; items without a port fall back
to `port`. When `address` is empty, `groupName` must be set (service-name form).

An invalid address format or port returns an error wrapping `ErrInvalidAddress`;
an invalid group name or credentials returns an error wrapping
`ErrInvalidParameter`; an empty address and `groupName` return
`ErrIncorrectDBConnInfo`.

##### Example

```go
info, err := dmh.NewConnInfo("SYSDBA", "SYSDBA", "127.0.0.1:5236,db.example.com", "", "", 5237)
if err != nil {
	log.Fatal(err)
}
info.Props = map[string]string{
	dmh.SQLDBMaxOpenConns: "20",
}
fmt.Println(info.Username)
fmt.Println(info.Addresses[0].String())
fmt.Println(info.Addresses[1].String())
fmt.Println(info.Props[dmh.SQLDBMaxOpenConns])
// Output:
// SYSDBA
// 127.0.0.1:5236
// db.example.com:5237
// 20
```

#### func ParseConnString

```go
func ParseConnString(raw string) (*DMConnInfo, error)
```

ParseConnString parses a Dameng connection string into a DMConnInfo.

Supported forms:

1. Direct host list (optionally with userinfo and a schema path):
   `dm://[user:password@]host:port[,host:port][/schemaName][?prop=val&prop=val]`
2. Service-name form (`GroupName` set, no inline hosts):
   `dm://user:password@GroupName[/schemaName][?prop=val&prop=val]`
3. Inline EP group (`GroupName` and host list both set):
   `dm://user:password@GroupName[/schemaName]?GroupName=(host1:port1,host2:port2)[&prop=val]`
4. Credential-free serialized form produced by `buildConnString`:
   `dm://Group?Group=(hosts)?prop=val?...` and `dm://hosts?prop=val...`

Rules:

- Only the `dm` scheme is accepted (case-insensitive);
- Both `?` and `&` are accepted as property separators (Dameng's `?` and the
  standard `&`);
- A trailing `;` is removed;
- userinfo is split at the last `@` and the first `:` (driver rule); the
  `user`/`username` and `password`/`pwd` properties override it;
- The path segment after the authority is the schema (`/schemaName`); a
  `schema=` property overrides it;
- An inline EP group is a query property whose key equals the authority
  (case-insensitive) and whose value is a non-empty EP list; brackets may be
  omitted, and the parsed host list is written to `ConnInfo.Addresses`;
- Without an inline group, an authority with userinfo and a single-label service
  name is treated as the service-name form (`dm://u:p@Group`); otherwise it is
  parsed as a direct host list. An explicit port forces direct mode
  (`dm://u:p@localhost:5236`); a dotted group name is parsed as a host;
- Without credentials, `Username`/`Password` are empty, and the caller must
  supply them before connecting.

The returned `*DMConnInfo` can be passed directly to
[ConnOpen](#func-connopen) after supplying `Username` and `Password` if they were
absent. Errors wrap `ErrInvalidConnectionString`, `ErrInvalidAddress`, or
`ErrInvalidParameter` (and therefore `ErrIncorrectDBConnInfo`); use `errors.Is`
to distinguish them.

##### Example

```go
info, err := dmh.ParseConnString("dm://SYSDBA:SYSDBA@127.0.0.1:5236/SYSDBA?appName=report&connectTimeout=5000")
if err != nil {
	log.Fatal(err)
}
fmt.Println(info.Username)
fmt.Println(info.Schema)
fmt.Println(info.Addresses[0].String())
fmt.Println(info.Props[dmh.ConnPropAppName])
// Output:
// SYSDBA
// SYSDBA
// 127.0.0.1:5236
// report
```
