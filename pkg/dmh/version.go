package dmh

import "dm"

// DriverVersion returns the version reported by the Dameng driver package
// linked into the build (dm.GetDriverVersion), not the dmhelper module version.
// With the local replace of dm by third_party/dm, it reflects the driver source
// extracted there and changes only when that source is replaced.
func DriverVersion() string {
	return dm.GetDriverVersion()
}
