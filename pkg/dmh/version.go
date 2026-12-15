package dmh

import "dm"

// DriverVersion returns the Dameng driver version.
func DriverVersion() string {
	return dm.GetDriverVersion()
}
