// Command group 使用内联 EP 组（GroupName + 地址列表）连接达梦数据库，
// 然后查询 SYS.V$VERSION 打印版本信息
//
// 生成的驱动 DSN 形如 dm://user:pass@GROUP?GROUP=(host1:port1,host2:port2)，
// 服务名同时作为查询属性键，需由 dameng 驱动解析为实际主机列表
//
// 用法：
//
//	go run ./examples/group -group DM_SVC -addr 127.0.0.1:5236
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
	addr := flag.String("addr", "127.0.0.1:5236", "组内主机地址，格式 host:port（多个地址用逗号分隔）")
	user := flag.String("user", "SYSDBA", "数据库用户名")
	password := flag.String("password", "SYSDBA", "数据库密码")
	group := flag.String("group", "DM_SVC", "达梦服务（组）名")
	flag.Parse()

	// address 与 groupName 同时非空时，NewConnInfo 构造内联 EP 组
	info, err := dmh.NewConnInfo(*user, *password, *addr, *group, "", 0)
	if err != nil {
		log.Fatalf("构造连接信息失败: %v", err)
	}

	log.Printf("连接达梦内联 EP 组: group=%s hosts=%s (user=%s)", *group, *addr, *user)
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
