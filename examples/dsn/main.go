// Command dsn 使用完整 DSN 连接达梦数据库，然后查询 SYS.V$VERSION 打印版本信息
//
// DSN 支持 userinfo、schema 路径、schema= 属性以及服务名/内联 EP 组形态，
// 具体规则见 dmh.ParseConnString
//
// 用法：
//
//	go run ./examples/dsn -dsn 'dm://SYSDBA:SYSDBA@127.0.0.1:5236'
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"sort"
	"time"

	"github.com/bw2k/dmhelper/pkg/dmh"
)

func main() {
	dsn := flag.String("dsn", "dm://SYSDBA:SYSDBA@127.0.0.1:5236", "达梦连接串")
	flag.Parse()

	info, err := dmh.ParseConnString(*dsn)
	if err != nil {
		log.Fatalf("解析连接串失败: %v", err)
	}

	log.Printf("连接达梦数据库: schema=%q group=%q addresses=%d", info.Schema, info.GroupName, len(info.Addresses))
	db, err := dmh.ConnOpen(info)
	if err != nil {
		log.Fatalf("连接数据库失败: %v", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		log.Fatalf("获取底层连接池失败: %v", err)
	}
	defer func() { _ = sqlDB.Close() }()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	var rows []map[string]any
	if err := db.WithContext(ctx).Raw("SELECT * FROM SYS.V$VERSION").Scan(&rows).Error; err != nil {
		log.Fatalf("查询 SYS.V$VERSION 失败: %v", err)
	}
	if len(rows) == 0 {
		fmt.Println("SYS.V$VERSION 没有返回任何行")
		return
	}

	for _, row := range rows {
		printRow(row)
	}
}

// printRow 按列名排序打印一行，保证输出稳定
func printRow(row map[string]any) {
	keys := make([]string, 0, len(row))
	for k := range row {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		fmt.Printf("%s = %v\n", k, row[k])
	}
}
