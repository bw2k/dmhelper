package dmh

import "testing"

func BenchmarkParseDBAddress(b *testing.B) {
	const addr = "127.0.0.1:5236,127.0.0.2:5236,[::1]:5236,localhost"

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if valid, _ := parseDBAddress(addr); !valid {
			b.Fatal("parseDBAddress() returned invalid")
		}
	}
}

func BenchmarkBuildDamengDSN(b *testing.B) {
	info := &DMConnInfo{
		Username:  "SYSDBA",
		Password:  "SYSDBA",
		Addresses: parseTestAddresses("127.0.0.1,127.0.0.2"),
		Port:      5236,
		Props:     map[string]string{"loginEncrypt": "false"},
	}
	urlOptions := map[string]string{ConnPropAppName: "bench", ConnPropSocketTimeout: "15"}

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := buildDamengDSN(info, urlOptions); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkBuildDamengInlineDSN(b *testing.B) {
	info := &DMConnInfo{
		Username:  "SYSDBA",
		Password:  "SYSDBA",
		Addresses: parseTestAddresses("127.0.0.1,127.0.0.2"),
		Port:      5236,
		GroupName: "TESTM",
		Props:     map[string]string{"loginEncrypt": "false"},
	}
	urlOptions := map[string]string{ConnPropAppName: "bench", ConnPropSocketTimeout: "15"}

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := buildDamengDSN(info, urlOptions); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkParseConnString(b *testing.B) {
	const raw = "dm://TESTM?TESTM=(127.0.0.1:5236,127.0.0.2:5236)?loginEncrypt=false&appName=bench;"

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := ParseConnString(raw); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkDamengDSN(b *testing.B) {
	addresses := []string{"127.0.0.1:5236", "127.0.0.2:5236"}
	options := map[string]string{ConnPropAppName: "bench"}

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if dsn := damengDSN("SYSDBA", "SYSDBA", 5236, addresses, options); dsn == "" {
			b.Fatal("damengDSN() returned empty")
		}
	}
}
