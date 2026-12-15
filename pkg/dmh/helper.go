package dmh

import (
	"context"
	"database/sql"
	"database/sql/driver"
	dm "dm/gorm"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/netip"
	"net/url"
	"sort"
	"strconv"
	"strings"

	"gorm.io/gorm"
)

const (
	// schemePrefix is the only scheme accepted by the pinned driver version; it must be lowercase
	schemePrefix = "dm://"

	defaultAppName        = "go-app"
	defaultConnectTimeout = "15000" // milliseconds
)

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

// ConnOpen creates a GORM connection to a Dameng database.
//
// ConnOpen validates info, builds the driver DSN from it (see DSN forms in the
// package documentation), opens a database/sql pool using the registered "dm"
// driver, and passes the pool to gorm.Open with the Dameng GORM v2 dialector.
// gormOpts are forwarded to gorm.Open.
//
// The DSN always carries the appName (default "go-app"), connectTimeout
// (default "15000" ms), and socketTimeout (default "15" seconds) properties;
// values in info.Props override the defaults. socketTimeout bounds dialing,
// connectTimeout is retained for compatibility only and does not bound dialing,
// and a custom dialer bypasses the timeout entirely. See [DMConnInfo] for how
// Props entries are split between driver DSN properties, "sqldb:" pool
// settings, and dm.Config fields. Pool settings are applied to the underlying
// *sql.DB after GORM opens; invalid pool values are ignored.
//
// A plain schema is emitted as the DSN "schema" property. For a schema
// containing '.', ConnOpen installs a driver.Connector wrapper that executes
// SET SCHEMA on every new physical connection; driver-initiated reconnects
// triggered by doSwitch may bypass this wrapper, so disable doSwitch when the
// dotted schema must survive such reconnects.
//
// Logging is opt-in via [SetLogger]; when enabled, ConnOpen logs connection
// attempts and failures with credentials redacted. On any failure after the
// pool is opened, the pool is closed before returning.
//
// Errors caused by invalid connection information wrap [ErrIncorrectDBConnInfo]
// (or its finer-grained subtypes [ErrInvalidAddress] and [ErrInvalidParameter])
// and can be matched with errors.Is. Errors returned by the driver or by the
// database/sql configuration are returned with context.
func ConnOpen(info *DMConnInfo, gormOpts ...gorm.Option) (*gorm.DB, error) {
	return connOpen(info, "dm", gormOpts...)
}

// connOpen is the core implementation of ConnOpen with an injectable driver
// name. Production always uses "dm"; tests inject a fake driver to verify
// connection pool assembly.
func connOpen(info *DMConnInfo, driverName string, gormOpts ...gorm.Option) (*gorm.DB, error) {

	addresses, err := validateInfo(info)
	if err != nil {
		return nil, err
	}

	props := map[string]string{
		ConnPropAppName:        info.getPropOrDefault(ConnPropAppName, defaultAppName),
		ConnPropConnectTimeout: info.getPropOrDefault(ConnPropConnectTimeout, defaultConnectTimeout), // 15000 ms; parsed by the driver but not used to bound dialing
		ConnPropSocketTimeout:  info.getPropOrDefault(ConnPropSocketTimeout, "15"),                   // 15 s; bounds net.DialTimeout
	}

	// The driver cannot apply a schema name containing special characters (such as
	// '.') via "SET SCHEMA schema_name", so ConnOpen selects it through a connector
	// wrapper on every new physical connection. Plain schemas are written to the
	// DSN "schema" property by buildDamengDSNFrom.
	explicitSetSchema := info.Schema != "" && strings.Contains(info.Schema, ".")

	dsn := buildDamengDSNFrom(info, addresses, props)
	if dsn == "" {
		return nil, errors.New("failed to build DSN")
	}

	// Build properties and redact the DSN only when logging is enabled; when
	// disabled, no logging logic runs at all
	if l := getLogger(); l != nil {
		l.Debug(
			"connecting to Dameng database",
			slog.String("addresses", formatHostList(info.Addresses)),
			slog.Int("port", info.Port),
			slog.String("group", info.GroupName),
			slog.String("schema", info.Schema),
			slog.String("dsn", redactConnString(dsn)),
		)
	}

	// A schema with special characters cannot be set from the DSN, so wrap the
	// connection pool and execute SET SCHEMA on each new physical connection (a
	// one-off Exec affects only a single pooled connection).
	setSchema := ""
	if explicitSetSchema {
		setSchema = info.Schema
	}
	sqlDB, err := openPool(driverName, dsn, setSchema)
	if err != nil {
		if l := getLogger(); l != nil {
			l.Error("failed to connect to Dameng database", slog.String("dsn", redactConnString(dsn)))
		}
		return nil, fmt.Errorf("failed to open Dameng connection: %w", err)
	}

	dmcfg := dm.Config{
		DSN:  dsn,
		Conn: sqlDB,
	}
	if err := applyParamsToConfig(info, &dmcfg); err != nil {
		_ = sqlDB.Close()
		return nil, fmt.Errorf("invalid Dameng connection parameters: %w", err)
	}

	db, err := gorm.Open(dm.New(dmcfg), gormOpts...)
	if err != nil {
		if l := getLogger(); l != nil {
			l.Error("failed to connect to Dameng database", slog.String("dsn", redactConnString(dsn)))
		}
		_ = sqlDB.Close()
		return nil, fmt.Errorf("failed to open Dameng connection: %w", err)
	}

	// Configure sql.DB parameters
	if err := configureSqlDB(db, info.Props); err != nil {
		// Release the connection pool so ConnOpen does not leak on failure
		closeGormDB(db)
		return nil, fmt.Errorf("failed to configure sql.DB: %w", err)
	}

	if l := getLogger(); l != nil {
		l.Debug("connected to Dameng database successfully")
	}
	return db, nil
}

// normalizeAddresses validates info.Addresses and returns a copy with ports
// filled in: items with port 0 fall back to info.Port and then to the default
// port 5236, and AddrType is re-derived. A nil info or empty address list
// returns ErrIncorrectDBConnInfo; an invalid address or port returns
// ErrInvalidAddress.
func normalizeAddresses(info *DMConnInfo) ([]DMAddress, error) {
	if info == nil || len(info.Addresses) == 0 {
		return nil, ErrIncorrectDBConnInfo
	}

	addresses := make([]DMAddress, 0, len(info.Addresses))
	for _, addr := range info.Addresses {
		port := addr.Port
		if port == dbNoPort {
			port = info.Port
			if port == dbNoPort {
				port = defaultPort
			}
		}
		normalized, err := NewDMAddress(addr.Address, port)
		if err != nil {
			return nil, err
		}
		addresses = append(addresses, normalized)
	}
	return addresses, nil
}

// validateInfo parses info.Addresses and validates the remaining connection
// fields (username, port, group name, credentials), returning the parsed
// address list for reuse when building the DSN.
func validateInfo(info *DMConnInfo) ([]DMAddress, error) {
	if info == nil || info.Username == "" {
		return nil, ErrIncorrectDBConnInfo
	}

	// The service-name form has no inline address list; the service name resolves
	// the actual hosts. Other forms require addresses.
	var addresses []DMAddress
	if len(info.Addresses) > 0 {
		var err error
		addresses, err = normalizeAddresses(info)
		if err != nil {
			return nil, err
		}
	} else if info.GroupName == "" {
		return nil, ErrIncorrectDBConnInfo
	}

	if info.Port != dbNoPort && !isValidPort(info.Port) {
		return nil, fmt.Errorf("%w: invalid port %d", ErrInvalidAddress, info.Port)
	}
	// The group name is concatenated verbatim into the DSN, so it must be a safe identifier
	if info.GroupName != "" && !isValidGroupName(info.GroupName) {
		return nil, fmt.Errorf("%w: invalid group name %q: allowed characters are letters, digits, '_', '.' and '-'", ErrInvalidParameter, info.GroupName)
	}
	if err := validateCredentials(info.Username, info.Password); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidParameter, err)
	}
	return addresses, nil
}

// formatHostList renders the parsed addresses as a comma-separated host:port
// list.
func formatHostList(addresses []DMAddress) string {
	parts := make([]string, len(addresses))
	for i := range addresses {
		parts[i] = addresses[i].String()
	}
	return strings.Join(parts, ",")
}

// buildDSN assembles the driver DSN dm://user:pass@authority[?k=v&...].
// Credentials are concatenated verbatim (the driver does not decode userinfo).
// groupName selects the form:
//   - groupName and hosts both set: inline EP group,
//     dm://user:pass@Group?Group=(hosts)[&k=v...];
//   - groupName set, hosts empty: service-name form, dm://user:pass@Group[?k=v...];
//   - groupName empty: direct host list, dm://user:pass@hosts[?k=v...].
//
// It returns "" when username or authority is empty, and the caller reports the
// build error.
func buildDSN(username, password, groupName, hosts string, props url.Values) string {
	authority := groupName
	if authority == "" {
		authority = hosts
	}
	if username == "" || authority == "" {
		return ""
	}

	inlineGroup := groupName != "" && hosts != ""
	if inlineGroup {
		// The driver lowercases query keys and applies properties afterwards, so a
		// property with the same name would override the EP list; remove it first
		for k := range props {
			if strings.EqualFold(k, groupName) {
				delete(props, k)
			}
		}
	}

	var sb strings.Builder
	sb.Grow(len(schemePrefix) + len(username) + len(password) + len(authority) + len(hosts) + 32)
	sb.WriteString(schemePrefix)
	sb.WriteString(username)
	sb.WriteByte(':')
	sb.WriteString(password)
	sb.WriteByte('@')
	sb.WriteString(authority)

	switch {
	case inlineGroup:
		sb.WriteByte('?')
		sb.WriteString(groupName)
		sb.WriteString("=(")
		sb.WriteString(hosts)
		sb.WriteByte(')')
		if len(props) > 0 {
			sb.WriteByte('&')
			sb.WriteString(props.Encode())
		}
	case len(props) > 0:
		sb.WriteByte('?')
		sb.WriteString(props.Encode())
	}
	return sb.String()
}

// buildDamengDSNFrom builds the driver DSN for each GroupName mode from
// validated parts. It merges info.Props (excluding credential/pool/config
// keys) with urlOptions (overriding same-named keys) and applies the "schema"
// property.
func buildDamengDSNFrom(info *DMConnInfo, addresses []DMAddress, urlOptions map[string]string) string {
	props := mergeDSNProps(info, skipDriverProp, urlOptions)
	applySchemaProp(info, props)
	return buildDSN(info.Username, info.Password, info.GroupName, formatHostList(addresses), props)
}

// applySchemaProp writes a plain schema to the DSN "schema" property (which the
// driver applies in every mode). A schema containing '.' is not written; ConnOpen
// sets it via a connector wrapper, and buildDamengDSN callers must select it
// themselves. Any case variant already present is replaced so info.Schema stays
// the single source of truth.
func applySchemaProp(info *DMConnInfo, props url.Values) {
	if info == nil || info.Schema == "" {
		return
	}
	for k := range props {
		if strings.EqualFold(k, ConnPropSchema) {
			delete(props, k)
		}
	}
	if !strings.Contains(info.Schema, ".") {
		props.Set(ConnPropSchema, info.Schema)
	}
}

// schemaConnector wraps driver.Connector to execute SET SCHEMA on each new
// physical connection, so the schema selection survives pool reuse and
// recreation (a one-off sql.DB.Exec affects only a single connection).
type schemaConnector struct {
	base   driver.Connector
	schema string
}

func (c *schemaConnector) Connect(ctx context.Context) (driver.Conn, error) {
	conn, err := c.base.Connect(ctx)
	if err != nil {
		return nil, err
	}
	if err := execSetSchema(ctx, conn, c.schema); err != nil {
		_ = conn.Close()
		return nil, err
	}
	return conn, nil
}

func (c *schemaConnector) Driver() driver.Driver {
	return c.base.Driver()
}

// driverConnector adapts a driver that does not implement
// driver.DriverContext to driver.Connector.
type driverConnector struct {
	drv driver.Driver
	dsn string
}

func (c *driverConnector) Connect(context.Context) (driver.Conn, error) {
	return c.drv.Open(c.dsn)
}

func (c *driverConnector) Driver() driver.Driver {
	return c.drv
}

// execSetSchema executes "SET SCHEMA <quoted>" on conn, trying the context
// Execer, the legacy Execer, and prepared statements in turn.
func execSetSchema(ctx context.Context, conn driver.Conn, schema string) error {
	query := "SET SCHEMA " + quoteDMIdentifier(schema)
	if execer, ok := conn.(driver.ExecerContext); ok {
		_, err := execer.ExecContext(ctx, query, nil)
		return err
	}
	if execer, ok := conn.(driver.Execer); ok {
		_, err := execer.Exec(query, nil)
		return err
	}
	if preparer, ok := conn.(driver.ConnPrepareContext); ok {
		stmt, err := preparer.PrepareContext(ctx, query)
		if err != nil {
			return err
		}
		defer stmt.Close()
		if stmtCtx, ok := stmt.(driver.StmtExecContext); ok {
			_, err = stmtCtx.ExecContext(ctx, nil)
			return err
		}
		_, err = stmt.Exec(nil)
		return err
	}
	stmt, err := conn.Prepare(query)
	if err != nil {
		return err
	}
	defer stmt.Close()
	_, err = stmt.Exec(nil)
	return err
}

// openPool creates a *sql.DB for driverName. driverName is the lookup key in
// the database/sql global registry and is injected by the caller: "dm" in
// production, or an in-memory fake driver registered with sql.Register in
// tests, so pool assembly can be verified without a database. When setSchema is
// non-empty it wraps the driver connector so every new physical connection
// executes SET SCHEMA, and it pings once so an initial connection failure
// surfaces at open time.
func openPool(driverName, dsn, setSchema string) (*sql.DB, error) {
	// sql.Open is lazy: it does not dial and only needs the driver to be registered
	probe, err := sql.Open(driverName, dsn)
	if err != nil {
		return nil, err
	}
	baseDriver := probe.Driver()
	_ = probe.Close()

	var connector driver.Connector
	if driverCtx, ok := baseDriver.(driver.DriverContext); ok {
		connector, err = driverCtx.OpenConnector(dsn)
		if err != nil {
			return nil, err
		}
	} else {
		connector = &driverConnector{drv: baseDriver, dsn: dsn}
	}
	if setSchema != "" {
		connector = &schemaConnector{base: connector, schema: setSchema}
	}

	db := sql.OpenDB(connector)
	if setSchema != "" {
		if err := db.Ping(); err != nil {
			_ = db.Close()
			return nil, err
		}
	}
	return db, nil
}

// splitConnKV splits "key=value" at the first '='; without '=' it returns
// ok=false (bare attribute).
func splitConnKV(seg string) (key, val string, ok bool) {
	eq := strings.Index(seg, "=")
	if eq < 0 {
		return "", "", false
	}
	return seg[:eq], seg[eq+1:], true
}

// quoteDMIdentifier double-quotes a Dameng identifier and escapes inner double
// quotes (SQL standard), so a dotted name stays a single quoted identifier.
func quoteDMIdentifier(name string) string {
	return `"` + strings.ReplaceAll(name, `"`, `""`) + `"`
}

// redactConnString redacts credentials in a Dameng connection string for
// diagnostics: first the credential query properties
// (user/username/password/pwd, case-insensitive), then the password in the
// dm://user:pass@host userinfo.
func redactConnString(raw string) string {
	return maskDSNPassword(redactConnQuery(raw), schemePrefix)
}

// redactConnQuery redacts credential property values while preserving the '?'
// and '&' separators.
func redactConnQuery(raw string) string {
	var sb strings.Builder
	sb.Grow(len(raw))

	start := 0
	for i := 0; i <= len(raw); i++ {
		if i < len(raw) && raw[i] != '?' && raw[i] != '&' {
			continue
		}
		sb.WriteString(redactConnSegment(raw[start:i]))
		if i < len(raw) {
			sb.WriteByte(raw[i])
		}
		start = i + 1
	}
	return sb.String()
}

// redactConnSegment redacts the value of a credential key=value segment.
func redactConnSegment(seg string) string {
	eq := strings.IndexByte(seg, '=')
	if eq < 0 || !isCredentialKey(strings.TrimSpace(seg[:eq])) {
		return seg
	}
	return seg[:eq+1] + "******"
}

// validateCredentials rejects credentials the driver cannot parse
// unambiguously: the driver splits userinfo at the last '@' and the first ':',
// and the query string at the last '?', so a username containing ':' or '?' or
// a password containing '?' silently truncates or corrupts the DSN. '@' and
// '#' are safe and allowed. Error messages never echo credentials.
func validateCredentials(username, password string) error {
	if strings.ContainsAny(username, ":?") {
		return errors.New("username must not contain ':' or '?'")
	}
	if strings.Contains(password, "?") {
		return errors.New("password must not contain '?'")
	}
	return nil
}

// closeGormDB closes the *sql.DB behind a GORM handle (if any), releasing the
// connection pool when gorm.Open succeeds but a later step fails.
func closeGormDB(gormDB *gorm.DB) {
	if gormDB == nil {
		return
	}
	if sqlDB, err := gormDB.DB(); err == nil && sqlDB != nil {
		_ = sqlDB.Close()
	}
}

// normalizeDamengHost normalizes a single Dameng address to host:port form. A
// bare IP (IPv4/IPv6, including zones) is treated as having no port; an
// explicit port requires the bracket form ([::1]:5236). An empty address
// returns ok=false.
func normalizeDamengHost(addr string, fallbackPort int) (string, bool) {
	trimmed := strings.TrimSpace(addr)
	if trimmed == "" {
		return "", false
	}
	port := strconv.Itoa(fallbackPort)

	// Bracketed IPv6, optionally with a port
	if strings.HasPrefix(trimmed, "[") {
		if host, portStr, err := net.SplitHostPort(trimmed); err == nil {
			return net.JoinHostPort(host, portStr), true
		}
		inner := strings.TrimSuffix(strings.TrimPrefix(trimmed, "["), "]")
		if ip, err := netip.ParseAddr(inner); err == nil && ip.Is6() {
			return net.JoinHostPort(ip.String(), port), true
		}
		// Malformed brackets: return as-is and let the driver reject it
		return trimmed, true
	}

	// Bare IP (IPv4/IPv6/zone): no explicit port
	if ip, err := netip.ParseAddr(trimmed); err == nil {
		// A zone containing brackets cannot be bracketed safely; treat it as unusable
		if strings.ContainsAny(ip.Zone(), "[]") {
			return "", false
		}
		return net.JoinHostPort(ip.String(), port), true
	}

	// host:port
	if host, portStr, err := net.SplitHostPort(trimmed); err == nil {
		return net.JoinHostPort(host, portStr), true
	}

	// Bare hostname
	return net.JoinHostPort(trimmed, port), true
}

// ParseConnString parses a Dameng connection string into a DMConnInfo.
//
// Supported forms:
//  1. Direct host list (optionally with userinfo and a schema path):
//     dm://[user:password@]host:port[,host:port][/schemaName][?prop=val&prop=val]
//  2. Service-name form (GroupName set, no inline hosts):
//     dm://user:password@GroupName[/schemaName][?prop=val&prop=val]
//  3. Inline EP group (GroupName and host list both set):
//     dm://user:password@GroupName[/schemaName]?GroupName=(host1:port1,host2:port2)[&prop=val]
//  4. Credential-free serialized form produced by buildConnString:
//     dm://Group?Group=(hosts)?prop=val?...; and dm://hosts?prop=val...;
//
// Rules:
//   - Only the dm scheme is accepted (case-insensitive);
//   - Both '?' and '&' are accepted as property separators (Dameng's '?' and
//     the standard '&');
//   - A trailing ';' is removed;
//   - userinfo is split at the last '@' and the first ':' (driver rule); the
//     user/username and password/pwd properties override it;
//   - The path segment after the authority is the schema (/schemaName); a
//     schema= property overrides it;
//   - An inline EP group is a query property whose key equals the authority
//     (case-insensitive) and whose value is a non-empty EP list; brackets may
//     be omitted, and the parsed host list is written to ConnInfo.Addresses;
//   - Without an inline group, an authority with userinfo and a single-label
//     service name is treated as the service-name form (dm://u:p@Group);
//     otherwise it is parsed as a direct host list. An explicit port forces
//     direct mode (dm://u:p@localhost:5236); a dotted group name is parsed as a
//     host;
//   - Without credentials, Username/Password are empty, and the caller must
//     supply them before connecting.
//
// The returned *DMConnInfo can be passed directly to [ConnOpen] after
// supplying Username and Password if they were absent. Errors wrap
// [ErrInvalidConnectionString], [ErrInvalidAddress], or [ErrInvalidParameter]
// (and therefore [ErrIncorrectDBConnInfo]); use errors.Is to distinguish them.
func ParseConnString(raw string) (*DMConnInfo, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, fmt.Errorf("%w: empty connection string", ErrInvalidConnectionString)
	}

	// Remove the trailing ';' (Dameng connection string style)
	raw = strings.TrimRight(raw, ";")

	// Parse the scheme: take the part before "://" and accept only dm
	schemeEnd := strings.Index(raw, "://")
	if schemeEnd < 0 {
		return nil, fmt.Errorf("%w: missing scheme, expected dm://", ErrInvalidConnectionString)
	}
	scheme := strings.ToLower(raw[:schemeEnd])
	if scheme != "dm" {
		return nil, fmt.Errorf("%w: unsupported scheme %q, expected dm://", ErrInvalidConnectionString, raw[:schemeEnd])
	}
	body := raw[schemeEnd+3:]

	// Split the URL and query string at the first '?'. The query string is then
	// split on '?' and '&' to support multiple '?' separators.
	urlPart, queryPart := body, ""
	if q := strings.IndexByte(body, '?'); q >= 0 {
		urlPart, queryPart = body[:q], body[q+1:]
	}
	segs := splitConnProps(queryPart)

	info := newConnInfo("", "", nil, "", "")
	inlineIdx := -1

	authorityPath := urlPart
	hasUserinfo := false
	if at := strings.LastIndexByte(urlPart, '@'); at >= 0 {
		hasUserinfo = true
		userinfo, rest := urlPart[:at], urlPart[at+1:]
		// The driver sets credentials only when userinfo contains ':'; otherwise
		// it keeps the default user. Match that behavior
		if user, pass, ok := strings.Cut(userinfo, ":"); ok {
			info.Username, info.Password = user, pass
		}
		authorityPath = rest
	}

	// catalog: the path segment is the schema only when the authority itself is
	// not a valid address. An IPv6 zone may contain '/', so blindly splitting at
	// the last '/' would corrupt addresses such as [fe80::1%eth0/1]:5236
	authority, schemaPath := authorityPath, ""
	wholeValid := false
	if valid, _ := parseDBAddress(authorityPath); valid {
		wholeValid = true
	} else if i := strings.LastIndexByte(authorityPath, '/'); i > 0 {
		authority, schemaPath = authorityPath[:i], authorityPath[i+1:]
	}
	if authority == "" {
		return nil, fmt.Errorf("%w: missing host or service name in connection string", ErrInvalidConnectionString)
	}
	info.Schema = schemaPath

	// 1) Inline EP group: property key equals the authority and the value is non-empty
	for i, p := range segs {
		key, val, ok := splitConnKV(p)
		if !ok || !strings.EqualFold(strings.TrimSpace(key), authority) {
			continue
		}
		inner := strings.TrimSpace(val)
		if inner == "" {
			continue
		}
		if strings.HasPrefix(inner, "(") && strings.HasSuffix(inner, ")") {
			inner = strings.TrimSpace(inner[1 : len(inner)-1])
		}
		valid, addresses := parseDBAddress(inner)
		if !valid {
			return nil, fmt.Errorf("%w: cannot resolve host list from connection string: %s", ErrInvalidAddress, redactConnString(raw))
		}
		info.GroupName = authority
		info.Addresses = addresses
		inlineIdx = i
		break
	}

	// 2) Without an inline group, classify the authority
	if inlineIdx < 0 {
		addressValid := wholeValid
		var addresses []DMAddress
		if addressValid {
			_, addresses = parseDBAddress(authority)
		} else if valid, parsed := parseDBAddress(authority); valid {
			addressValid = true
			addresses = parsed
		}
		switch {
		case addressValid && (!hasUserinfo || !isBareGroupName(authority)):
			info.Addresses = addresses
		case isValidGroupName(authority):
			info.GroupName = authority
		default:
			// Redact credentials: the raw string may contain a password=... property
			return nil, fmt.Errorf("%w: cannot resolve host list from connection string: %s", ErrInvalidAddress, redactConnString(raw))
		}
	}

	// 3) Write properties: the inline group is already in Addresses; user/password
	// are promoted to fields; schema is promoted to Schema; the rest go to Props
	for i, p := range segs {
		if i == inlineIdx {
			continue
		}
		key, val, ok := splitConnKV(p)
		if !ok {
			// Record a bare attribute (e.g. ?flag) with an empty value
			info.addProp(strings.TrimSpace(p), "")
			continue
		}
		key = strings.TrimSpace(key)
		val = strings.TrimSpace(val)

		switch strings.ToLower(key) {
		case "user", "username":
			info.Username = val
		case "password", "pwd":
			info.Password = val
		case ConnPropSchema:
			info.Schema = val
		default:
			info.addProp(key, val)
		}
	}

	if info.GroupName != "" && !isValidGroupName(info.GroupName) {
		return nil, fmt.Errorf("%w: invalid group name %q: allowed characters are letters, digits, '_', '.' and '-'", ErrInvalidParameter, info.GroupName)
	}
	if err := validateCredentials(info.Username, info.Password); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidParameter, err)
	}

	return info, nil
}

// splitConnProps splits the query string on '?' and '&', discarding empty
// segments.
func splitConnProps(query string) []string {
	if query == "" {
		return nil
	}
	return strings.FieldsFunc(query, func(r rune) bool {
		return r == '?' || r == '&'
	})
}

// isBareGroupName reports whether s is a single-label group name (no dot),
// distinguishing the service-name form from a direct hostname.
func isBareGroupName(s string) bool {
	return isValidGroupName(s) && !strings.ContainsRune(s, '.')
}

// buildConnString builds a Dameng-style credential-free connection string from
// info, the inverse of ParseConnString.
//
// Forms:
//   - groupName and hosts both set (inline): dm://<svc>?<svc>=(hosts)?prop=val?...;
//   - groupName set, hosts empty (service-name form): dm://<svc>?prop=val?...;
//   - groupName empty (direct): dm://hosts?prop=val?...;
//
// Rules:
//   - An empty groupName falls back to info.GroupName (preserving the
//     ParseConnString → buildConnString round trip); an explicit non-empty value
//     wins;
//   - The host list comes from info.Addresses, normalized via
//     normalizeAddresses and DMAddress.String() (mirroring buildDamengDSN); a
//     host without a port falls back to info.Port and then 5236; only the
//     service-name form may have an empty host list;
//   - Properties come from merging info.Props with urlOptions, where urlOptions
//     overrides same-named keys; info.Schema is written to the "schema" property
//     (single source of truth);
//   - No credentials are emitted: user/username/password/pwd in info.Props are
//     skipped;
//   - Properties are sorted by key and separated by '?', with a trailing ';'
//     (Dameng connection string style);
//   - This is the credential-free serialized form, not the driver connection
//     DSN; buildDamengDSN produces the connection DSN
//     (dm://user:pass@authority?k=v form).
//
// It returns an error when info is nil, the group name is not a safe
// identifier, or the host list is invalid.
func buildConnString(info *DMConnInfo, groupName string, urlOptions ...map[string]string) (string, error) {
	if info == nil {
		return "", errors.New("DMConnInfo is nil")
	}
	// groupName is the serialization choice; fall back to info.GroupName when
	// empty so the round trip preserves the group name
	if groupName == "" {
		groupName = info.GroupName
	}
	if groupName != "" && !isValidGroupName(groupName) {
		return "", fmt.Errorf("%w: invalid group name %q: allowed characters are letters, digits, '_', '.' and '-'", ErrInvalidParameter, groupName)
	}

	// Normalize and render the address list (mirroring buildDamengDSN); the
	// service-name form allows no inline hosts
	var hosts string
	if len(info.Addresses) > 0 {
		addresses, err := normalizeAddresses(info)
		if err != nil {
			return "", err
		}
		hosts = formatHostList(addresses)
	} else if groupName == "" {
		return "", ErrIncorrectDBConnInfo
	}

	// Merge properties: info.Props is the base, urlOptions overrides same-named
	// keys; credential keys are skipped
	props := mergeDSNProps(info, isCredentialKey, urlOptions...)
	// info.Schema is the single source of the schema property
	if info.Schema != "" {
		for k := range props {
			if strings.EqualFold(k, ConnPropSchema) {
				delete(props, k)
			}
		}
		props.Set(ConnPropSchema, info.Schema)
	}

	// Sort by key for stable, testable output
	keys := make([]string, 0, len(props))
	for k := range props {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	// Handle the group-name syntax
	var sb strings.Builder
	switch {
	case groupName != "" && hosts != "":
		sb.WriteString(schemePrefix)
		sb.WriteString(groupName)
		sb.WriteString("?")
		sb.WriteString(groupName)
		sb.WriteString("=(")
		sb.WriteString(hosts)
		sb.WriteString(")")
	case groupName != "":
		sb.WriteString(schemePrefix)
		sb.WriteString(groupName)
	default:
		sb.WriteString(schemePrefix)
		sb.WriteString(hosts)
	}
	for _, k := range keys {
		sb.WriteString("?")
		sb.WriteString(k)
		sb.WriteString("=")
		sb.WriteString(props.Get(k))
	}
	sb.WriteString(";")

	return sb.String(), nil
}

// buildDamengDSN builds the Dameng driver connection DSN.
//
// GroupName selects the mode (see buildDSN): empty means a direct host list;
// set together with Addresses means an inline EP group; set with empty
// Addresses means the service-name form. A plain schema is emitted as the
// "schema" property; a schema containing '.' is omitted because ConnOpen
// installs a connector wrapper that selects it on each new connection.
//
// It merges info.Props (excluding credential, sqldb:, and dm.Config keys) with
// urlOptions (overriding same-named keys) and returns the DSN. It returns an
// error when info is nil, credentials are invalid, the address format is
// invalid, the group name is invalid, or building fails.
func buildDamengDSN(info *DMConnInfo, urlOptions map[string]string) (string, error) {
	addresses, err := validateInfo(info)
	if err != nil {
		return "", err
	}

	dsn := buildDamengDSNFrom(info, addresses, urlOptions)
	if dsn == "" {
		return "", errors.New("failed to build DSN")
	}

	return dsn, nil
}

// damengDSN builds a Dameng connection DSN and supports cluster mode. The
// username and password are not URL-encoded but concatenated verbatim to
// preserve the special characters the driver expects (such as # and @). The
// username must not contain ':' and the password must not contain '?', or the
// driver silently truncates or corrupts the DSN; callers should validate via
// buildDamengDSN.
//
// Addresses may be hostnames, IPv4, or IPv6 (with an explicit port). A bare IP
// is treated as having no port; an explicit IPv6 port requires the bracket form
// [2001:db8::1]:5236. The bare "2001:db8::1:5236" is itself a valid IPv6
// address and is parsed as one (appending the default port).
//
// Parameters:
//   - username: database username
//   - password: database password
//   - port: default port used when an address has no port
//   - addresses: host:port strings, which may include bracketed IPv6 addresses
//   - options: optional query parameters
//
// Example:
//
//	Standalone: damengDSN("user", "pass", 5236, []string{"localhost:5236"})
//	Cluster:    damengDSN("user", "pass", 5236, []string{"host1:5236", "host2:5236"})
//	IPv6:       damengDSN("user", "pass", 5236, []string{"[::1]:5236"})
func damengDSN(username, password string, port int, addresses []string, options ...map[string]string) string {
	if username == "" || len(addresses) == 0 {
		return ""
	}

	// Query parameters
	props := url.Values{}
	for _, opt := range options {
		for key, value := range opt {
			props.Add(key, value)
		}
	}

	// Build the cluster-mode host string: host1:port1,host2:port2,...
	hostParts := make([]string, 0, len(addresses))
	for _, addr := range addresses {
		if host, ok := normalizeDamengHost(addr, port); ok {
			hostParts = append(hostParts, host)
		}
	}

	if len(hostParts) == 0 {
		return ""
	}

	// Build the DSN: username and password are not URL-encoded as the driver
	// requires, in the form
	// dm://username:password@host1:port1,host2:port2?key1=val1&key2=val2
	return buildDSN(username, password, "", strings.Join(hostParts, ","), props)
}

// parseDBAddress parses a database address string into a list of DMAddress;
// items without a port use the package default port 5236. Use
// parseDBAddressWithDefault when a custom fallback port (such as info.Port) is
// needed.
//
// Supported address formats:
//   - IPv4: 192.168.1.1, 192.168.1.1:3306
//   - IPv6: 2001:db8::1, [2001:db8::1]:3306
//   - Hostname: localhost, localhost:3306, host1:3306,host2:3306
//
// Comma-separated addresses are parsed one by one, and every item must be
// valid; empty items (from leading/trailing or consecutive commas) are ignored.
//
// Returns:
//   - bool: true if all addresses parse successfully, otherwise false
//   - []DMAddress: the parsed result; nil on validation failure
func parseDBAddress(address string) (bool, []DMAddress) {
	return parseDBAddressWithDefault(address, defaultPort)
}

// parseDBAddressWithDefault is like parseDBAddress but uses fallbackPort for
// items without an explicit port; fallbackPort <= 0 uses the default port 5236.
// Passing info.Port lets portless items fall back to the caller's port instead
// of a hard-coded default.
func parseDBAddressWithDefault(address string, fallbackPort int) (bool, []DMAddress) {
	if isBlankString(address) {
		return false, nil
	}

	if fallbackPort <= 0 {
		fallbackPort = defaultPort
	}

	trimmedAddr := strings.TrimSpace(address)

	// Split and parse multiple addresses
	addrParts := strings.Split(trimmedAddr, ",")
	result := make([]DMAddress, 0, len(addrParts))

	for _, part := range addrParts {
		trimmedPart := strings.TrimSpace(part)

		if trimmedPart == "" {
			continue
		}

		valid, parsedAddr := parseSingleHostPort(trimmedPart, fallbackPort)
		if !valid {
			return false, nil
		}

		result = append(result, parsedAddr)
	}

	// No valid address remains after filtering empty items
	if len(result) == 0 {
		return false, nil
	}

	return true, result
}
