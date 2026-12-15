// Command connect 使用最常见的 ip:port + 用户名/密码 方式连接达梦实例，
// 然后通过 gorm 的 Table() 语法查询 SYS.V$VERSION 打印版本信息
//
// 同时演示通过 "sqldb:" 前缀设置 database/sql 原生连接池参数
//
// 用法：
//
//	go run ./examples/connect -addr 127.0.0.1:5236 -user SYSDBA -password SYSDBA
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"sort"
	"time"

	"github.com/bw2k/dmhelper/pkg/dmh"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func main() {
	addr := flag.String("addr", "127.0.0.1:5236", "数据库地址，格式 host:port（多个地址用逗号分隔）")
	user := flag.String("user", "SYSDBA", "数据库用户名")
	password := flag.String("password", "SYSDBA", "数据库密码")
	flag.Parse()

	// NewConnInfo 接受逗号分隔的 host:port 列表；未指定端口的项回退到 port 参数
	info, err := dmh.NewConnInfo(*user, *password, *addr, "", "", 0)
	if err != nil {
		log.Fatalf("构造连接信息失败: %v", err)
	}

	// 通过 "sqldb:" 前缀设置 database/sql 原生连接池参数；这些键不会写入驱动 DSN
	info.Props = map[string]string{
		dmh.SQLDBMaxIdleConns:    "10",
		dmh.SQLDBMaxOpenConns:    "20",
		dmh.SQLDBConnMaxLifetime: "30m",
		dmh.SQLDBConnMaxIdleTime: "5m",
	}

	log.Printf("连接达梦数据库: %s (user=%s)", *addr, *user)
	// 通过 gorm.Option 自定义 GORM 行为；这里把 GORM 日志级别调为 Warn
	db, err := dmh.ConnOpen(info, &gorm.Config{
		Logger: logger.Default.LogMode(logger.Warn),
	})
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

	// 使用 gorm 的 Table() 链式 API 查询；达梦方言会把 SYS.V$VERSION 引用为 "SYS"."V$VERSION"
	var rows []map[string]any
	if err := db.WithContext(ctx).Table("SYS.V$VERSION").Find(&rows).Error; err != nil {
		log.Fatalf("查询 SYS.V$VERSION 失败: %v", err)
	}

	// 打印连接池状态，验证 sqldb: 参数已生效
	stats := sqlDB.Stats()
	log.Printf("连接池: MaxOpenConnections=%d OpenConnections=%d InUse=%d Idle=%d",
		stats.MaxOpenConnections, stats.OpenConnections, stats.InUse, stats.Idle)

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
