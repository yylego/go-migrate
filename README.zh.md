<!-- TEMPLATE (ZH) BEGIN: BADGES -->

[![GitHub Workflow Status (branch)](https://img.shields.io/github/actions/workflow/status/yylego/go-migrate/release.yml?branch=main&label=BUILD)](https://github.com/yylego/go-migrate/actions/workflows/release.yml?query=branch%3Amain)
[![GoDoc](https://pkg.go.dev/badge/github.com/yylego/go-migrate)](https://pkg.go.dev/github.com/yylego/go-migrate)
[![Coverage Status](https://img.shields.io/coveralls/github/yylego/go-migrate/main.svg)](https://coveralls.io/github/yylego/go-migrate?branch=main)
[![Supported Go Versions](https://img.shields.io/badge/Go-1.26%2B-lightgrey.svg)](https://go.dev/)
[![GitHub Release](https://img.shields.io/github/release/yylego/go-migrate.svg)](https://github.com/yylego/go-migrate/releases)
[![Go Report Card](https://goreportcard.com/badge/github.com/yylego/go-migrate)](https://goreportcard.com/report/github.com/yylego/go-migrate)

<!-- TEMPLATE (ZH) CLOSE: BADGES -->

# go-migrate

执行带版本号的 SQL 迁移，并用 GORM 模型核对数据库结构。

---

## 迁移流程

![go-migrate overview](assets/go-migrate-overview.svg)

![go-migrate workflow](assets/go-migrate-workflow.svg)

<!-- TEMPLATE (ZH) BEGIN: LANGUAGE NAVIGATION -->

## 英文文档

[ENGLISH README](README.md)

<!-- TEMPLATE (ZH) CLOSE: LANGUAGE NAVIGATION -->

## 核心特性

- **结构检查**：用 GORM 模型核对数据库结构
- **多数据库支持**：通过 golang-migrate 支持 MySQL、PostgreSQL、SQLite
- **迁移命令**：可以直接用独立 CLI，也可以接进 Go 项目
- **状态检查功能**：检查数据库版本、待处理迁移和结构差异

## 核心包

| 包名             | 用途                                                  |
| ---------------- | ----------------------------------------------------- |
| `checkmigration` | 对比 GORM 模型与数据库，捕获 SQL 差异                 |
| `newmigrate`     | golang-migrate 构造函数的薄封装，直接调官方函数也一样 |
| `migrationparam` | 迁移连接管理和调试模式控制                            |
| `cobramigration` | Cobra CLI 命令（inc/dec）                             |
| `migrationstate` | 检查迁移状态                                          |

## 结构检查的适用范围

`checkmigration.CheckMigrate(db, objects)` 返回 `([]string, error)`，`GetMigrateOps` 返回 `(MigrationOps, error)`。探测失败不返回不完整结果，由调用方处理错误；需要失败即 panic 的调用方可显式使用 `must.Done(err)`：

```go
sqls, err := checkmigration.CheckMigrate(db, objects)
must.Done(err)
```

这些接口通过 GORM DryRun 捕获 SQL，仍会读取数据库结构。PostgreSQL 的列信息查询使用独立的非 DryRun 会话，DDL 继续预演，不改变调用方配置。查询失败会返回错误，不会被当成“表不存在”。探测范围取决于 GORM AutoMigrate，只找得出模型需要、数据库缺少的；数据库多出来的列、索引、约束用 `checkmigration.FindExtras(db, objects)` 查。探测失败不代表结构一致。

在 PostgreSQL 上：

- 列注释有变化时结果里带 `COMMENT ON COLUMN`。非主键列还会多出一条类型没变的 `ALTER TABLE ... ALTER COLUMN ... TYPE`，这条是 GORM 自己带出来的，所以改一处注释会看到两条语句。
- 列改成自增时带建序列的语句。
- 列取消自增探测不出来：探测返回 `dry run mode unsupported` 错误，这种改动需要自己写迁移脚本。

在 SQLite 上，改列类型探测不出来：SQLite 方言在 DryRun 下会 panic，探测把它接成错误返回。

## 用命令行执行 SQL 迁移

先用 `go install` 安装 `go-migrate` 命令。运行时用 `--database` 指定目标库的连接地址。SQL 脚本默认从 `./scripts` 读取，可用 `--path` 指定其他目录。

```sh
go install github.com/yylego/go-migrate/cmd/go-migrate@latest
go-migrate --database 'sqlite3://./demo.db' status
go-migrate --database 'sqlite3://./demo.db' inc
```

| 命令     | 用途                                                              |
| -------- | ----------------------------------------------------------------- |
| `status` | 显示已记录的迁移版本、是否有未完成的迁移，以及待执行的 SQL 版本。 |
| `inc`    | 执行下一次迁移。                                                  |
| `dec`    | 回滚一次迁移。                                                    |

命令支持 PostgreSQL、MySQL 和 SQLite，使用 SQLite 需要启用 CGO 编译。

部署脚本用 `status --check`：上次迁移没有跑完、脚本对不上数据库版本、还有待执行的迁移时，以错误退出。

连接数据库时可能初始化迁移记录表。需要用 GORM 模型核对数据库结构时，可以调用 Go API。`inc` 和 `dec` 每次只走一步，需要对应方向的 SQL 脚本。迁移成功后，命令在同一行显示当前版本和两个方向剩余的脚本数量。

### PostgreSQL 密码文件

推荐通过 `passfile` 指定密码文件，避免密码出现在终端历史里。文件归运行命令的账号所有，权限设为 `0600`。每行依次填写主机、端口、数据库、用户名和密码。

```text
db.example.com:5432:app:migrator:REPLACE_WITH_PASSWORD
```

```sh
go-migrate --database 'postgres://migrator@db.example.com:5432/app?passfile=/etc/go-migrate/pgpass&sslmode=verify-full' status
```

[PostgreSQL 密码文件格式](https://www.postgresql.org/docs/current/libpq-pgpass.html)

## 安装 Go 库

`newmigrate` 的文件构造函数通过 `ScriptsInRoot` 接收文件系统路径，名称可以包含空格、`#`、`?` 和 `%`；路径编码由包内部完成。

```bash
go get github.com/yylego/go-migrate/cobramigration
```

## 在 Go 项目中接入迁移

### 用于结构检查的 GORM 模型

```go
type Account struct {
    ID   uint   `gorm:"primarykey"`
    Name string `gorm:"size:100"`
    Age  int
}
```

### 注册迁移命令

示例通过 `setupDatabase()` 使用项目已有的 GORM 连接配置。可以直接运行的完整程序见演示：[MySQL](internal/demos/demo1x/main.go)、[PostgreSQL](internal/demos/demo2x/main.go)。

```go
package main

import (
    "os"

    "github.com/yylego/go-migrate/cobramigration"
    "github.com/yylego/go-migrate/migrationparam"
    "github.com/yylego/go-migrate/migrationstate"
    "github.com/yylego/go-migrate/newmigrate"
    "github.com/golang-migrate/migrate/v4"
    mysqlmigrate "github.com/golang-migrate/migrate/v4/database/mysql"
    "github.com/spf13/cobra"
    "github.com/yylego/must"
    "github.com/yylego/rese"
    "gorm.io/gorm"
)

func main() {
    scriptsPath := "./scripts"

    // MigrationParam 延迟初始化和统一资源管理
    param := migrationparam.NewMigrationParam(
        func() *gorm.DB {
            return setupDatabase() // 你的 GORM 配置
        },
        func(db *gorm.DB) *migrate.Migrate {
            conn := rese.P1(db.DB())
            migrationDB := rese.V1(mysqlmigrate.WithInstance(conn, &mysqlmigrate.Config{}))
            return rese.P1(newmigrate.NewWithScriptsAndDatabase(&newmigrate.ScriptsAndDatabaseParam{
                ScriptsInRoot:    scriptsPath,
                DatabaseName:     "mysql",
                DatabaseInstance: migrationDB,
            }))
        },
    )

    objects := []any{
        &Account{},
    }

    rootCmd := &cobra.Command{Use: "app"}
    rootCmd.AddCommand(cobramigration.NewMigrateCmd(param, os.DirFS(scriptsPath)))
    rootCmd.AddCommand(migrationstate.NewStatusCmd(&migrationstate.Config{
        Param:       param,
        ScriptsPath: scriptsPath,
        Objects:     objects,
    }))

    must.Done(rootCmd.Execute())
}
```

### 查看状态并执行一步

![go-migrate steps](assets/go-migrate-steps.svg)

```bash
# 步骤 1: 检查当前状态
go run . status

# 步骤 2: 编写迁移脚本（手动编写或借助 AI）
# 创建: scripts/000001_xxx.up.sql 和 scripts/000001_xxx.down.sql

# 步骤 3: 执行迁移
go run . migrate inc
```

## SQL 脚本与结构检查

给 SQL 迁移脚本编号，并在执行前审阅。可以让 AI 根据 GORM 模型的变更起草 SQL。

通过 Go 接入时，可以同时查看迁移版本和模型与数据库之间的结构差异。

## Go 项目内的迁移命令

| 命令          | 描述                                 |
| ------------- | ------------------------------------ |
| `status`      | 显示数据库版本、待处理迁移、结构差异 |
| `migrate`     | 显示当前迁移版本                     |
| `migrate inc` | 执行下一次迁移                       |
| `migrate dec` | 回滚一次迁移                         |

没有待执行脚本、上次迁移也已跑完、数据库版本在脚本里找得到时，`status` 才显示 "up to date"。上次迁移没有跑完（golang-migrate 称为 dirty）时，版本后面显示 `(DIRTY)`，`Status.IsUpToDate` 为 false。脚本目录指错，或者脚本比数据库旧时，`status` 会写明没有脚本对得上，`Status.IsUpToDate` 同样为 false。没有传模型时不比对结构，输出里写明 "not checked"。

`status` 从两个方向比对模型和数据库：

- `Schema Differences`：模型需要、数据库缺少的，显示成 GORM 会执行的 SQL。
- `Database Extras`：数据库里有、模型里没有的列、索引、约束，如 `users: constraint chk_users_age`。删掉模型字段却忘记写迁移脚本，或者有人直接在数据库里加过列，都会在这里显示。只报告，不生成删除语句。没有对应模型的表不看；SQLite 的约束不看。

手写脚本和模型之间有些差异没有影响，如 `integer` 和 `bigint`。看过以后，把 `status` 在序号（如 `-> 1 ->`）后面打印的整条文字放进 `AcceptedDiffs`，以后就只显示新出现的差异。名单里已经不存在的那几条会单独列出，免得名单过时：

```go
migrationstate.NewStatusCmd(&migrationstate.Config{
    Param:       param,
    ScriptsPath: scriptsPath,
    Objects:     objects,
    AcceptedDiffs: []string{
        "users: constraint chk_users_age",
    },
})
```

`status --check` 供部署脚本使用：上次迁移没有跑完、脚本对不上数据库版本、还有待执行的迁移、还有没认可的差异时，以错误退出。

尚未执行迁移时，版本 `0` 也计入待执行列表；执行过的版本 `0` 则作为已有迁移记录处理。

`migrate inc` 或 `migrate dec` 每次只走一步，执行后显示当前版本和两个方向各剩多少脚本。每次只走一步是有意的设计：人或 AI 走一步、看清结果、再决定下一步。

脚本目录里没有脚本，或者没有脚本能对上数据库当前的版本时，`inc` 返回错误，请检查脚本目录。

### 中途失败的处理

![go-migrate unfinished step](assets/go-migrate-unfinished.svg)

某一步执行到一半失败时，golang-migrate 会把数据库标成 `dirty`，标记还在时 `inc` 和 `dec` 都不执行。只有一种情况 `status` 不显示 `(DIRTY)`：回滚第一个脚本时中途失败，版本显示为 none，再执行 `inc` 或 `dec` 会报出没有跑完的那一步。处理办法：

1. 查清脚本里哪些语句已经生效。
2. 选一个方向：要往前，就在数据库里把剩下的语句执行完；要退回，就把已经生效的撤销。
3. 更新迁移记录表 `schema_migrations`：`dirty` 改成 false，`version` 写成数据库现在实际所在的版本。补完的，是这一步要去的版本；撤销的，是这一步之前的版本。数据库回到一个脚本都没有执行的状态时，删掉这一行。

## 数据库支持

通过 golang-migrate 驱动支持 MySQL、PostgreSQL、SQLite：

```go
// MySQL
import mysqlmigrate "github.com/golang-migrate/migrate/v4/database/mysql"
migrationDB := rese.V1(mysqlmigrate.WithInstance(conn, &mysqlmigrate.Config{}))

// PostgreSQL
import postgresmigrate "github.com/golang-migrate/migrate/v4/database/postgres"
migrationDB := rese.V1(postgresmigrate.WithInstance(conn, &postgresmigrate.Config{}))

// SQLite
import sqlite3migrate "github.com/golang-migrate/migrate/v4/database/sqlite3"
migrationDB := rese.V1(sqlite3migrate.WithInstance(conn, &sqlite3migrate.Config{}))
```

## 高级配置

### 调试模式

默认 `status` 只打印结果和结构差异，不打印探测 SQL。开启调试模式后显示详细 SQL；两种模式都保留 SQL 捕获和错误检查。演示命令可使用 `status --debug`：

```go
import "github.com/yylego/go-migrate/migrationparam"

// 启用迁移操作的调试模式
migrationparam.SetDebugMode(true)

// 检查当前调试模式状态
if migrationparam.DebugMode() {
    // 调试日志已启用
}
```

### 嵌入式迁移

```go
//go:embed migrations
var migrationsFS embed.FS

migration := rese.P1(newmigrate.NewWithEmbedFsAndDatabase(&newmigrate.EmbedFsAndDatabaseParam{
    MigrationsFS:     &migrationsFS,
    EmbedPath:        "migrations",
    DatabaseName:     "mysql",
    DatabaseInstance: migrationDB,
}))
```

`MigrationsFS` 接受任意 `fs.FS`；用 `embed.FS` 时脚本随二进制一起打包。

## 示例

参见 [internal/demos](internal/demos) 中的完整工作示例：

- [demo1x](internal/demos/demo1x)：MySQL 集成与 Makefile 命令
- [demo2x](internal/demos/demo2x)：PostgreSQL 集成与 Makefile 命令

```bash
cd internal/demos/demo1x
make STATUS       # 检查状态
make MIGRATE-INC  # 单步执行
```

<!-- TEMPLATE (ZH) BEGIN: STANDARD PROJECT FOOTER -->
<!-- VERSION 2025-11-25 03:52:28.131064 +0000 UTC -->

## 📄 许可证类型

MIT 许可证 - 详见 [LICENSE](LICENSE)。

---

## 💬 联系与反馈

非常欢迎贡献代码！报告 BUG、建议功能、贡献代码：

- 🐛 **问题报告？** 在 GitHub 上提交问题并附上重现步骤
- 💡 **新颖思路？** 创建 issue 讨论
- 📖 **文档疑惑？** 报告问题，帮助我们完善文档
- 🚀 **需要功能？** 分享使用场景，帮助理解需求
- ⚡ **性能瓶颈？** 报告慢操作，协助解决性能问题
- 🔧 **配置困扰？** 询问复杂设置的相关问题
- 📢 **关注进展？** 关注仓库以获取新版本和功能
- 🌟 **成功案例？** 分享这个包如何改善工作流程
- 💬 **反馈意见？** 欢迎提出建议和意见

---

## 🔧 代码贡献

新代码贡献，请遵循此流程：

1. **Fork**：在 GitHub 上 Fork 仓库（使用网页界面）
2. **克隆**：克隆 Fork 的项目（`git clone https://github.com/yourname/repo-name.git`）
3. **导航**：进入克隆的项目（`cd repo-name`）
4. **分支**：创建功能分支（`git checkout -b feature/xxx`）
5. **编码**：实现您的更改，并给主要用法写测试
6. **测试**：（Golang 项目）确保测试通过（`go test ./...`）并遵循 Go 代码风格约定
7. **文档**：面向用户的更改需要更新文档
8. **暂存**：暂存更改（`git add .`）
9. **提交**：提交更改（`git commit -m "Add feature xxx"`）
10. **推送**：推送到分支（`git push origin feature/xxx`）
11. **PR**：在 GitHub 上打开 Merge Request（在 GitHub 网页上）并提供详细描述

请确保测试通过并包含相关的文档更新。

---

## 🌟 项目支持

非常欢迎通过提交 Merge Request 和报告问题来贡献此项目。

**项目支持：**

- ⭐ **给予星标**如果项目对您有帮助
- 🤝 **分享项目**给团队成员和（golang）编程朋友
- 📝 **撰写博客**关于开发工具和工作流程 - 我们提供写作支持
- 🌟 **加入生态** - 致力于支持开源和（golang）开发场景

**祝你用这个包编程愉快！** 🎉🎉🎉

<!-- TEMPLATE (ZH) CLOSE: STANDARD PROJECT FOOTER -->
