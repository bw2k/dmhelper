# dmhelper

## 说明

Golang 版本达梦数据库驱动及 GORM V2 方言辅助库，便于使用

特点：
1. 经过 5+ 实际生产级环境和客户验证后开源
2. 采用 Apache 2 License, 商业项目可用
3. 不封装/分发达梦官方驱动，可自行更换升级

## 需求

假设你已有基本的 Go 开发知识

- Go 1.21+ 及开发环境
- GORM V2
- 达梦官方 Go 驱动源码（见下文，需自行下载）

## 快速开始

### 1. 准备达梦 Go 驱动源码（必须）

前往 [达梦官网](https://eco.dameng.com/download/) 下载 Go 驱动源码包（一般名为 `dm-go-driver.zip`）和 GORM V2 方言插件包（一般名为 `gorm_v2_dialect.zip`）。本库基于驱动版本 **8.1.4.200** 开发，请下载对应版本

> 注：本仓库**不包含也不分发**达梦官方 Go 驱动源码。无论在本仓库开发还是在其他项目中作为依赖使用，都需要先自行下载驱动源码放到本地


将驱动解压到本地 `third_party/dm`，确保：

- `third_party/dm/go.mod` 存在并声明 `module dm`
- GORM 插件位于 `third_party/dm/gorm/`

完整目录布局、版本与接入注意事项，详见 [达梦 Go 驱动源码集成](third_party/README.md)。

### 2. 在其他项目中作为依赖使用

先把驱动源码按第 1 步放到业务项目根目录下的 `third_party/dm`，然后在依赖项目根目录（即 `go.mod` 所在目录）执行命令：

```shell
go mod edit -replace dm=./third_party/dm
go get github.com/bw2k/dmhelper@latest
go mod tidy
```

- **顺序不能反**：Go 会忽略依赖方 `go.mod` 中的 `replace`，只有最终构建主模块的映射生效；`dm` 也不是可从模块代理获取的模块，本库无法替业务项目代劳。必须先加 `replace`，再 `go get`。
- `replace` 的相对路径以业务项目的 `go.mod` 为基准；`replace` 行可提交到版本库，驱动源码建议加入 `.gitignore`（是否提交遵循达梦驱动 LICENSE），队友和 CI 只需在同一路径准备好同一版本的驱动。
- 验证映射生效：`go list -m dm` 应输出 `dm v0.0.0 => ./third_party/dm`。
- `dm v0.0.0` 只是占位版本，代码来自本地目录；升级本库不会升级驱动，驱动版本由 `third_party/dm` 中的源码决定。

使用 `go.work` 的项目也可以用 `go work use ./third_party/dm` 代替 `replace`；两种方式二选一，细节与限制见 [third_party/README.md](third_party/README.md)

### 3. 基于本仓库代码开发 (Fork/Contribute)

```shell
git clone 
```

按第 1 步把驱动解压到本仓库代码根目录的 `third_party/dm` 即可。根目录 `go.mod` 已配置 `replace dm => ./third_party/dm`，`go.work` 也已引用该目录，无需再改模块配置，可直接运行测试和示例。

### 4. Show Me The Code

```go
// 1. 设置连接参数：host:port 列表 + 用户名/密码
info, err := dmh.NewConnInfo("SYSDBA", "SYSDBA", "127.0.0.1:5236", "", "", 0)
if err != nil {
	log.Fatalf("构造连接信息失败: %v", err)
}

// 可选：通过 "sqldb:" 前缀设置 database/sql 连接池参数
info.Props = map[string]string{
	dmh.SQLDBMaxOpenConns:    "20",
	dmh.SQLDBMaxIdleConns:    "10",
	dmh.SQLDBConnMaxLifetime: "30m",
}

// 2. 打开 GORM 连接
db, err := dmh.ConnOpen(info)
if err != nil {
	log.Fatalf("连接数据库失败: %v", err)
}
sqlDB, err := db.DB()
if err != nil {
	log.Fatalf("获取连接池失败: %v", err)
}
defer func() { _ = sqlDB.Close() }()

// 3. 执行查询
ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
defer cancel()

var rows []map[string]any
if err := db.WithContext(ctx).Table("SYS.V$VERSION").Find(&rows).Error; err != nil {
	log.Fatalf("查询失败: %v", err)
}

// 4. 打印结果
for _, row := range rows {
	fmt.Printf("%v\n", row)
}
```

所有示例详见 [`/examples`](examples/README.md)
注意：运行示例前需要完成第 1 步

## License

Apache License Version 2.0

## 声明

本项目非达梦官方项目，与达梦公司无关联。
遵循达梦厂家驱动包 LICENSE 文件，**本组件包不提供源代码分发，不包含任何官方源码文件**。
尊重知识产权，开发版本的达梦数据库服务端软件，请前往 [达梦官网](https://eco.dameng.com/download/) 自行下载
