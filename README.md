<!-- TEMPLATE (EN) BEGIN: BADGES -->

[![GitHub Workflow Status (branch)](https://img.shields.io/github/actions/workflow/status/yylego/go-migrate/release.yml?branch=main&label=BUILD)](https://github.com/yylego/go-migrate/actions/workflows/release.yml?query=branch%3Amain)
[![GoDoc](https://pkg.go.dev/badge/github.com/yylego/go-migrate)](https://pkg.go.dev/github.com/yylego/go-migrate)
[![Coverage Status](https://img.shields.io/coveralls/github/yylego/go-migrate/main.svg)](https://coveralls.io/github/yylego/go-migrate?branch=main)
[![Supported Go Versions](https://img.shields.io/badge/Go-1.26%2B-lightgrey.svg)](https://go.dev/)
[![GitHub Release](https://img.shields.io/github/release/yylego/go-migrate.svg)](https://github.com/yylego/go-migrate/releases)
[![Go Report Card](https://goreportcard.com/badge/github.com/yylego/go-migrate)](https://goreportcard.com/report/github.com/yylego/go-migrate)

<!-- TEMPLATE (EN) CLOSE: BADGES -->

# go-migrate

Run versioned SQL migrations and check database schemas against GORM models.

---

## Migration Flow

![go-migrate overview](assets/go-migrate-overview.svg)

![go-migrate workflow](assets/go-migrate-workflow.svg)

<!-- TEMPLATE (EN) BEGIN: LANGUAGE NAVIGATION -->

## CHINESE README

[中文说明](README.zh.md)

<!-- TEMPLATE (EN) CLOSE: LANGUAGE NAVIGATION -->

## Features

- **Schema Checks**: Compare GORM models with the database
- **Multi-Database Support**: Works with MySQL, PostgreSQL, SQLite through golang-migrate
- **Migration Commands**: Run SQL scripts through a standalone CLI, and from within a Go program
- **Status Inspection**: Check database version, pending migrations and schema differences

## Core Packages

| Package          | Purpose                                                                                 |
| ---------------- | --------------------------------------------------------------------------------------- |
| `checkmigration` | Compare GORM models with database, capture SQL differences                              |
| `newmigrate`     | Thin pass-through to the golang-migrate constructors; calling them as-is works the same |
| `migrationparam` | Migration connection management and debug mode settings                                 |
| `cobramigration` | Cobra CLI commands (inc/dec)                                                            |
| `migrationstate` | Check migration status                                                                  |

## Schema Check Limits

`checkmigration.CheckMigrate(db, objects)` returns `([]string, error)`; `GetMigrateOps` returns `(MigrationOps, error)`. Failed probes return no incomplete results, and the code that calls them handles the `error`. To panic on failure, use `must.Done(err)`:

```go
sqls, err := checkmigration.CheckMigrate(db, objects)
must.Done(err)
```

These APIs capture SQL through GORM DryRun and read schema metadata. PostgreSQL column metadata uses a separate session with DryRun off; DDL stays in DryRun and the supplied configuration remains intact. Failed reads produce errors instead of missing-table results. Scope follows GORM AutoMigrate, which finds what the models need and the database lacks; `checkmigration.FindExtras(db, objects)` lists the columns, indexes and constraints that exist just in the database. A failed probe does not mean the schema matches.

On PostgreSQL:

- A changed column comment gives `COMMENT ON COLUMN`. On a column outside the `PRIMARY KEY`, GORM itself adds an `ALTER TABLE ... ALTER COLUMN ... TYPE` statement with the unchanged type, so one changed comment shows up as two statements.
- A column that turns auto-increment gives the sequence statements.
- A column that stops being auto-increment cannot be probed: the probe returns a `dry run mode unsupported` error, so write the migration script without the probe.

On SQLite, a changed column type cannot be probed: the SQLite dialect panics in DryRun, and the probe returns that as an error.

## Run SQL from the Command Line

`go install` puts the `go-migrate` command in place. Pass the target database URL with `--database`. Scripts default to `./scripts`; set `--path` to use a different location.

```sh
go install github.com/yylego/go-migrate/cmd/go-migrate@latest
go-migrate --database 'sqlite3://./demo.db' status
go-migrate --database 'sqlite3://./demo.db' inc
```

| Command  | Action                                                                                   |
| -------- | ---------------------------------------------------------------------------------------- |
| `status` | Show the recorded version, marked `DIRTY` when unfinished, and the pending SQL versions. |
| `inc`    | Run the next migration.                                                                  |
| `dec`    | Revert one migration.                                                                    |

The CLI supports PostgreSQL, MySQL and SQLite. Building with SQLite support requires CGO.

In deployment scripts, use `status --check`: it exits with a non-zero code when the last migration did not finish, when the scripts do not match the database version, and when migrations are pending.

Opening the database can initialize the migration records table. Use the Go API to compare GORM models with the database. `inc` and `dec` each run one step, which needs the SQL script in that direction. When the step succeeds, the command prints the resulting version and the remaining script counts in both directions on one line.

### PostgreSQL Password File

Use `passfile` so that the password does not show up on the command line. The account that runs the command must own the file with mode `0600`. Add a line with the host, port, database, login and password.

```text
db.example.com:5432:app:migrator:REPLACE_WITH_PASSWORD
```

```sh
go-migrate --database 'postgres://migrator@db.example.com:5432/app?passfile=/etc/go-migrate/pgpass&sslmode=verify-full' status
```

[PostgreSQL password file format](https://www.postgresql.org/docs/current/libpq-pgpass.html)

## Go Package Installation

The `newmigrate` file constructors accept filesystem paths in `ScriptsInRoot`, including names with spaces, `#`, `?`, and `%`; path encoding happens inside the package.

```bash
go get github.com/yylego/go-migrate/cobramigration
```

## Add Migration Commands to a Go Project

### GORM Models to Check

```go
type Account struct {
    ID   uint   `gorm:"primarykey"`
    Name string `gorm:"size:100"`
    Age  int
}
```

### Command Setup

This example uses the project's existing GORM connection setup through `setupDatabase()`. The complete runnable programs are in the demos: [MySQL](internal/demos/demo1x/main.go), [PostgreSQL](internal/demos/demo2x/main.go).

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

    // MigrationParam with on-demand initialization and unified resource management
    param := migrationparam.NewMigrationParam(
        func() *gorm.DB {
            return setupDatabase() // GORM setup goes here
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

### Check Status and Run One Step

![go-migrate steps](assets/go-migrate-steps.svg)

```bash
# Step 1: Check current status
go run . status

# Step 2: Write migration scripts (hand-written / AI-generated)
# e.g., scripts/000001_xxx.up.sql and scripts/000001_xxx.down.sql

# Step 3: Execute migration
go run . migrate inc
```

## SQL Scripts and Schema Checks

Write and review versioned SQL scripts. An AI assistant can draft the SQL from the changes in the GORM models.

The Go integration can check the database against GORM models alongside the recorded migration status.

## Commands in the Go Integration

| Command       | Description                                            |
| ------------- | ------------------------------------------------------ |
| `status`      | Show database version, pending migrations, schema diff |
| `migrate`     | Show current migration version                         |
| `migrate inc` | Execute next migration                                 |
| `migrate dec` | Rollback one migration                                 |

`status` says "up to date" when no script is pending, the last migration finished, and one of the scripts matches the database version. When the last migration did not finish (`dirty` in golang-migrate terms), the version shows `(DIRTY)` and `Status.IsUpToDate` is false. When the scripts path is wrong, and when the database is ahead of the scripts, `status` says that no script matches, and `Status.IsUpToDate` is false too. With no models given, the schema is not compared, and the output says "not checked".

`status` compares the models with the database in both directions:

- `Schema Differences`: what the models need and the database lacks, shown as the SQL that GORM would run.
- `Database Extras`: columns, indexes and constraints that the database has and the models do not, such as `users: constraint chk_users_age`. A field dropped from the models with no migration script, and a column added to the database with no script, show up here. It just reports, and gives no SQL that drops things. Tables outside the given models are skipped, and so are constraints on SQLite.

Some differences between hand-written scripts and models are harmless, such as `integer` and `bigint`. Once a difference is reviewed, put the complete text that `status` prints past the `-> 1 ->` mark in `AcceptedDiffs`, and `status` shows the new ones alone. Accepted differences that match nothing get listed, so the list does not go stale:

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

`status --check` serves deployment scripts: it exits with a non-zero code when the last migration did not finish, when the scripts do not match the database version, when migrations are pending, and when differences that are not accepted remain.

Version `0` is pending when no migration has run; an applied version `0` is tracked as an existing migration.

`migrate inc` and `migrate dec` each run one step, then print the resulting version with the remaining forward and rollback script counts. One step at a time is a deliberate design: the person, and these days the AI, takes one step, reads the result, and then decides on the next one.

`inc` returns an error when the scripts path holds no scripts, and also when none of them matches the current database version. In both cases, check the scripts path.

### Recovering from a Failed Step

![go-migrate unfinished step](assets/go-migrate-unfinished.svg)

When a step fails in the middle, golang-migrate marks the database as `dirty`, and both `inc` and `dec` refuse to run while the mark is there. In one case `status` does not show `(DIRTY)`: when the rollback of the first script fails in the middle, the version shows as none, and the next `inc` / `dec` reports the unfinished step. To resolve it:

1. Find out which statements of the script took effect.
2. Choose a direction. To go on, run the remaining statements in the database; to go back, undo the ones that took effect.
3. Update the migration records table `schema_migrations`: set `dirty` to false, and set `version` to where the database stands now. Once completed, that is the version the step was heading to; once undone, the version before the step. When the database is back to the state with no script applied, delete the row.

## Database Support

Works with MySQL, PostgreSQL, SQLite through golang-migrate drivers:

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

## Advanced Configuration

### Debug Mode

The default `status` output contains results and schema differences without probe SQL. Enable debug mode to inspect SQL traces; SQL capture and fault checks remain active in both modes. The demo commands accept `status --debug`:

```go
import "github.com/yylego/go-migrate/migrationparam"

// Enable debug mode to see migration details
migrationparam.SetDebugMode(true)

// Check current debug mode status
if migrationparam.DebugMode() {
    // Debug logging is enabled
}
```

### Embedded Migrations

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

`MigrationsFS` takes a `fs.FS`; an `embed.FS` ships the scripts inside the built program.

## Examples

See [internal/demos/](internal/demos) with complete working examples:

- [demo1x](internal/demos/demo1x): MySQL integration with Makefile commands
- [demo2x](internal/demos/demo2x): PostgreSQL integration with Makefile commands

```bash
cd internal/demos/demo1x
make STATUS       # Check status
make MIGRATE-INC  # Execute next
```

<!-- TEMPLATE (EN) BEGIN: STANDARD PROJECT FOOTER -->
<!-- VERSION 2025-11-25 03:52:28.131064 +0000 UTC -->

## 📄 License

MIT License - see [LICENSE](LICENSE).

---

## 💬 Contact & Feedback

Contributions are welcome! Report bugs, suggest features, and contribute code:

- 🐛 **Mistake reports?** Open an issue on GitHub with reproduction steps
- 💡 **Fresh ideas?** Create an issue to discuss
- 📖 **Documentation confusing?** Report it so we can improve
- 🚀 **Need new features?** Share the use cases to help us understand requirements
- ⚡ **Performance issue?** Help us optimize through reporting slow operations
- 🔧 **Configuration problem?** Ask questions about complex setups
- 📢 **Follow project progress?** Watch the repo to get new releases and features
- 🌟 **Success stories?** Share how this package improved the workflow
- 💬 **Feedback?** We welcome suggestions and comments

---

## 🔧 Development

New code contributions, follow this process:

1. **Fork**: Fork the repo on GitHub (using the webpage UI).
2. **Clone**: Clone the forked project (`git clone https://github.com/yourname/repo-name.git`).
3. **Navigate**: Navigate to the cloned project (`cd repo-name`)
4. **Branch**: Create a feature branch (`git checkout -b feature/xxx`).
5. **Code**: Implement the changes, with tests on the main use cases
6. **Testing**: (Golang project) Ensure tests pass (`go test ./...`) and follow Go code style conventions
7. **Documentation**: Update documentation to support client-facing changes
8. **Stage**: Stage changes (`git add .`)
9. **Commit**: Commit changes (`git commit -m "Add feature xxx"`)
10. **Push**: Push to the branch (`git push origin feature/xxx`).
11. **PR**: Open a merge request on GitHub (on the GitHub webpage) with detailed description.

Please ensure tests pass and include relevant documentation updates.

---

## 🌟 Support

Welcome to contribute to this project via submitting merge requests and reporting issues.

**Project Support:**

- ⭐ **Give GitHub stars** if this project helps you
- 🤝 **Share with teammates** and (golang) programming friends
- 📝 **Write tech blogs** about development tools and workflows - we provide content writing support
- 🌟 **Join the ecosystem** - committed to supporting open source and the (golang) development scene

**Have Fun Coding with this package!** 🎉🎉🎉

<!-- TEMPLATE (EN) CLOSE: STANDARD PROJECT FOOTER -->
