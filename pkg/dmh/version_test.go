package dmh

import (
	"dm"
	"testing"
)

func TestDriverVersion(t *testing.T) {
	got := DriverVersion()
	if got == "" {
		t.Fatal("DriverVersion() = \"\", want non-empty")
	}
	if want := dm.GetDriverVersion(); got != want {
		t.Fatalf("DriverVersion() = %q, want %q", got, want)
	}
}
