# 达梦 Go 驱动源码集成

本仓库不分发达梦官方 Go 驱动源码，只提交本说明文件。`third_party/dm` 是本地开发目录：克隆仓库后并不存在，按本文解压官方源码后才出现，且不随仓库提交。业务项目作为依赖使用本库时，同样需要自己准备该目录。

## 获取与版本

请前往达梦官网下载两个官方压缩包：

- Go 驱动源码包（一般名为 `dm-go-driver.zip`）
- GORM V2 方言插件包（一般名为 `gorm_v2_dialect.zip`）

本库验证的驱动版本为 **8.1.4.200（2026.02.12 / 43876）**，可使用对应版本的两个压缩包。驱动代码直接参与编译，升级本库不会升级驱动；需要升级驱动时，应显式替换本地目录并重新测试

## 目录布局

把驱动源码解压到项目根目录下的 `third_party/dm`，GORM 方言插件解压到 `third_party/dm/gorm`。正确结构：

```text
<项目根目录>
└── third_party
    └── dm
        ├── go.mod          # module dm
        ├── go.sum
        ├── a.go            # 及 b.go ~ z*.go 等其余驱动源码
        ├── i18n/           # 驱动子包
        ├── parser/
        ├── security/
        ├── util/
        ├── VERSION
        └── gorm            # GORM v2 方言插件：dm 模块内的包，不是独立模块
            ├── create.go
            ├── dm.go
            ├── dm_test.go
            └── migrator.go
```

注意：

- 驱动根目录必须是模块根，`go.mod` 声明 `module dm`
- `gorm/` 下不应有独立的 `go.mod`
- 不要多套一层目录（例如解压成 `third_party/dm/dm/go.mod`），也不要只解压部分文件

## 在其他项目中作为依赖使用

业务项目同样需要先把驱动源码按上面的布局放到自己的 `third_party/dm`，再执行下列步骤：

```shell
go mod edit -replace dm=./third_party/dm
go get github.com/bw2k/dmhelper@latest
go mod tidy
```

- **必须先添加 `replace` 再执行 `go get`**：Go 会忽略依赖方 `go.mod` 中的 `replace`，只有最终构建主模块的映射生效；`dm` 也不是可从模块代理获取的模块，本库无法替业务项目提供该映射。

### 备选：使用 go.work 

使用 Go 工作区的业务项目可以不写 `replace`，改为在业务项目根目录执行：

```shell
go work init . ./third_party/dm
# 已有 go.work 时
go work use ./third_party/dm
```

限制：

- 只对激活该工作区的命令生效，不随发布库传递
- 设了 `GOWORK=off` 或 CI 未使用该工作区时会失败
- 与 `go.mod` 里的 `replace` 二选一，不要同时保留两个来源
- 多仓库可以让 `go.work` 指向共享的驱动检出目录，但驱动源码仍须存在于本机或构建机

## 基于本仓库代码开发 (Fork/Contribute)

1. 按上面的布局把两个压缩包解压到仓库根目录的 `third_party/dm`
2. 直接运行测试或示例即可。根目录 `go.mod` 已有 `replace dm => ./third_party/dm`，`go.work` 也已 `use ./third_party/dm`，无需修改模块配置

`third_party/dm` 不在版本库中。缺少该目录时，`go build`、`go test` 和示例都会在解析 `dm` 时失败，请先完成上述准备。不要把驱动源码提交到仓库。

### 多模块与库链注意

- 每个最终构建的主模块（应用、命令行工具、集成测试模块）都需要自己的映射；共享库或包装库 `go.mod` 里的 `replace`、以及它的 `go.work`，都不会传递给引用它的应用
- 如果发布依赖 dmhelper 的上层库，必须把同样的前置条件写进其文档；团队可以用私有应用模板或 monorepo 约定统一准备驱动源码和 `replace`

### 常见错误

| 现象 | 原因与处理 |
| --- | --- |
| `malformed module path "dm": missing dot in first path element` | 业务主模块缺少 `replace dm => ...`，或先 `go get` 了 dmhelper 却还没加映射。在业务项目 `go.mod` 所在目录执行 `go mod edit -replace dm=./third_party/dm` 后重试 |
| `replacement directory ./third_party/dm does not exist` | 驱动源码未解压、路径写错，或相对路径不是按业务项目 `go.mod` 所在目录计算。确认该目录下存在 `go.mod` |
| 找不到 `dm/gorm` 或 `third_party/dm/go.mod` | 压缩包未按布局解压：多套了一层、只解压了部分文件，或未把插件解压到 `third_party/dm/gorm` |
