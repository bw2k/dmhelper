# examples

每个子目录都是一个可独立运行的示例程序，演示 `github.com/bw2k/dmhelper/pkg/dmh` 的不同连接方式
所有示例都需要一个可达的达梦数据库实例，默认连接本机 `127.0.0.1:5236`、用户 `SYSDBA`

| 目录 | 说明 | 运行方式                                                                           |
|---|---|--------------------------------------------------------------------------------|
| `connect` | 最常见的 `ip:port` + 用户名/密码（`NewConnInfo`） | `go run ./examples/connect -addr 127.0.0.1:5236 -user SYSDBA -password SYSDBA` |
| `dsn` | 完整 DSN（`ParseConnString`，支持 schema 与组形态） | `go run ./examples/dsn -dsn 'dm://SYSDBA:SYSDBA@127.0.0.1:5236'`               |
| `group` | 内联 EP 组（`GroupName` + 地址列表） | `go run ./examples/group -group DM_SVC -addr 127.0.0.1:5236`                   |

三个示例都会查询并打印系统表 `SYS.V$VERSION` 的版本信息。使用 `go run ./examples/<name> -h` 可查看全部参数
