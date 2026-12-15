// Package dmh provides GORM v2 connection helpers for Dameng databases:
// address parsing, DSN construction and parsing, and connection configuration.
//
// # DSN forms
//
// ConnOpen derives one of three driver DSNs from GroupName and Addresses:
//
//   - Direct:      dm://user:pass@hosts[?k=v] (GroupName empty)
//   - Service name: dm://user:pass@Group[?k=v] (GroupName set, Addresses empty,
//     so the actual hosts are resolved from the service name)
//   - Inline EP group: dm://user:pass@Group?Group=(hosts)[&k=v] (both set)
//
// ParseConnString parses these three driver forms (userinfo, GroupName, and
// schema path) as well as the credential-free serialized form.
//
// # Security and trust boundary
//
// DMConnInfo.Props is merged into the driver DSN in all three modes
// (credential keys, sqldb: pool parameter keys, and dm.Config field keys are
// excluded). Some properties make the driver read and write local files
// (svcConfPath, confPath, logDir, statDir), so treat Props as trusted
// configuration and never pass untrusted input.
//
// Credentials are concatenated into the DSN verbatim because the driver does
// not perform URL decoding. The username must not contain ':' or '?', and the
// password must not contain '?'; '@' and '#' are safe. Violations are reported
// as errors by ConnOpen and ParseConnString.
//
// The default socketTimeout (15 seconds) bounds dialing; connectTimeout is
// retained for compatibility only and does not bound dialing; a custom dialer
// bypasses the timeout entirely.
//
// A service name (group name) may contain only letters, digits, '_', '.', and
// '-', because it is concatenated verbatim as a DSN query property key.
//
// # Schema selection
//
// In the pinned driver version, the /schemaName path is honored only in direct
// mode; both group modes parse and discard it. Schema is therefore always
// emitted as the DSN "schema" property, which the driver applies with
// SET SCHEMA on each new physical connection. A schema containing '.' cannot be
// set from the DSN; ConnOpen wraps driver.Connector to execute
// SET SCHEMA "<escaped identifier>" on every connection. The wrapper covers
// connections created by database/sql, but driver-initiated reconnects
// (doSwitch) may bypass it; disable doSwitch when relying on a dotted schema
// across reconnects. ConnOpen omits dotted schemas entirely, so callers must
// select them after connecting.
//
// # Logging
//
// Logging is disabled by default. Call SetLogger with a *slog.Logger to enable
// it, or nil to disable it. When disabled, ConnOpen performs no logging work at
// all (it builds no properties and does not redact the DSN).
//
// # Errors
//
// Invalid input is reported via ErrIncorrectDBConnInfo and the wrapped
// ErrInvalidConnectionString, ErrInvalidAddress, and ErrInvalidParameter;
// callers can use errors.Is for fine-grained inspection.
package dmh
