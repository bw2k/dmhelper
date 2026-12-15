package dmh_test

import (
	"errors"
	"fmt"
	"log"

	"github.com/bw2k/dmhelper/pkg/dmh"
)

// ExampleConnOpen shows the typical connection flow. It has no Output comment
// and is compiled but not executed, because it requires a running Dameng
// server.
func ExampleConnOpen() {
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
}

func ExampleNewConnInfo() {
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
}

func ExampleParseConnString() {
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
}

func ExampleNewDMAddress() {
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
}

func ExampleDMAddress_String() {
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
}
