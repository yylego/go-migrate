// Package checkmigration: reports the schema changes that GORM AutoMigrate would run
// Captures AutoMigrate's SQL via DryRun mode and keeps the DDL statements
//
// checkmigration: 报告 GORM AutoMigrate 会执行的 schema 变更
// 用 DryRun 模式捕获 AutoMigrate 的 SQL，只留 DDL 语句
package checkmigration

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/yylego/go-migrate/migrationparam"
	"github.com/yylego/tint"
	"github.com/yylego/zaplog"
	"go.uber.org/zap"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// statementCapture implements the GORM log interface to collect the SQL it sees
// Records each SQL statement into a slice during DryRun mode
//
// statementCapture 实现 GORM 日志接口，收集经过的 SQL
// 在 DryRun 模式下把每条 SQL 记进切片
type statementCapture struct {
	sqls       []string // Collection of captured SQL statements // 捕获的 SQL 语句集合
	debugMode  bool     // Enable debug output // 调试模式
	probeFault error    // First failed metadata read // 首个元数据查询错误
}

func (c *statementCapture) LogMode(mode logger.LogLevel) logger.Interface {
	if c.debugMode {
		zaplog.SUG.Debugln("mode", int(mode))
	}
	return c
}

func (c *statementCapture) Info(_ context.Context, msg string, data ...any) {
	if c.debugMode {
		zaplog.SUG.Infoln("info", fmt.Sprintf(msg, data...))
	}
}

func (c *statementCapture) Warn(_ context.Context, msg string, data ...any) {
	if c.debugMode {
		zaplog.SUG.Warnln("warn", fmt.Sprintf(msg, data...))
	}
}

func (c *statementCapture) Error(_ context.Context, msg string, data ...any) {
	if c.debugMode {
		zaplog.SUG.Errorln("error", fmt.Sprintf(msg, data...))
	}
}

func (c *statementCapture) Trace(_ context.Context, begin time.Time, fc func() (string, int64), err error) {
	sqx, _ := fc()
	if err != nil {
		c.recordFault(sqx, err)
	}
	if c.debugMode {
		zaplog.SUG.Debugln("SQL>>>", tint.GREEN.Sprint(sqx), "<<<END")
	}
	c.sqls = append(c.sqls, sqx)
}

func (c *statementCapture) recordFault(sqx string, err error) {
	if c.probeFault == nil {
		c.probeFault = fmt.Errorf("schema metadata read failed (%s): %w", sqx, err)
	}
}

// GetMigrateOps returns DDL operations with probe errors preserved.
// Failed probes return no incomplete operations. DryRun can read database metadata.
// GetMigrateOps 返回 DDL 操作及探测错误，失败时不返回不完整结果。
// DryRun 仍可能读取数据库；错误返回不代表驱动已支持所有探测操作。
func GetMigrateOps(db *gorm.DB, objects []any) (MigrationOps, error) {
	if db == nil {
		return nil, fmt.Errorf("migration probe: db is nil")
	}
	if db.Error != nil {
		return nil, fmt.Errorf("migration probe: %w", db.Error)
	}
	results, err := probeMigrateOps(db, objects, false)
	if err != nil {
		if models := findFailedModels(db, objects); len(models) > 0 {
			return nil, fmt.Errorf("migration probe: %w (failing models when probed one at a time: %s)", err, strings.Join(models, ", "))
		}
		return nil, fmt.Errorf("migration probe: %w", err)
	}
	return results, nil
}

// findFailedModels probes the models one at a time, and names the failing ones with the Go type and the table
// Relationships are left out of these probes, otherwise one gets blamed when the one it refers to is at fault
// It comes back with none when the fault shows up just when the models are probed as a group
//
// findFailedModels 逐个探测模型，列出失败的那些，写明 Go 类型和表名
// 这时不带关联关系，否则关联的模型有问题，这个模型也跟着失败
// 只有放在一起探测才出错时，返回空的结果
func findFailedModels(db *gorm.DB, objects []any) []string {
	var models []string
	for _, object := range objects {
		if _, err := probeMigrateOps(db, []any{object}, true); err != nil {
			stmt := &gorm.Statement{
				DB: db,
			}
			if cause := stmt.Parse(object); cause != nil {
				models = append(models, fmt.Sprintf("%T", object))
				continue
			}
			models = append(models, fmt.Sprintf("%T (table %s)", object, stmt.Schema.Table))
		}
	}
	return models
}

// probeMigrateOps runs AutoMigrate in DryRun mode and gives the DDL it would execute
// probeMigrateOps 在 DryRun 模式下运行 AutoMigrate，返回它会执行的 DDL
func probeMigrateOps(db *gorm.DB, objects []any, ignoreRelationships bool) (MigrationOps, error) {
	// Use DryRun mode with statementCapture to capture SQL without execution
	// 使用 DryRun 模式和 statementCapture 来捕获 SQL 而不执行
	probe, capture, err := newProbeSession(db, &gorm.Session{
		DryRun: true,
	})
	if err != nil {
		return nil, err
	}
	adaptPostgresProbe(probe)
	probe.Dialector = probeDialect{
		Dialector: probe.Dialector,
		capture:   capture,
	}
	if ignoreRelationships {
		probe.IgnoreRelationshipsWhenMigrating = true
	}
	err = runProbeMigrate(probe, objects)
	// APIs such as HasTable can hide metadata read errors from AutoMigrate.
	// HasTable 等布尔接口可能吞掉查询错误，不能把探测失败误报为缺表。
	if capture.probeFault != nil {
		return nil, capture.probeFault
	}
	if err != nil {
		return nil, err
	}

	results := make([]*MigrationOp, 0, len(capture.sqls))
	for _, forwardSQL := range capture.sqls {
		// Keep the DDL that AutoMigrate emits; skip the HasTable-style probing SELECT
		// 只留 AutoMigrate 产出的 DDL；跳过 HasTable 等操作使用的探测 SELECT
		if migrationOp, match := NewMigrationOp(forwardSQL); match {
			results = append(results, migrationOp)
		}
	}
	return results, nil
}

// runProbeMigrate runs AutoMigrate on the probe session and turns a panic of the database dialect into an error
// Some dialects read the database on paths that do not support DryRun and panic there (SQLite, when a column type changes)
//
// runProbeMigrate 在探测会话上运行 AutoMigrate，把数据库方言抛出的 panic 接成 error 返回
// 有的方言在不支持 DryRun 的路径上读库时会 panic（SQLite 改列类型时就是这样）
func runProbeMigrate(probe *gorm.DB, objects []any) (err error) {
	defer func() {
		if caught := recover(); caught != nil {
			err = fmt.Errorf("the dialect does not support this operation in the DryRun probe, it panicked: %v", caught)
		}
	}()
	return probe.AutoMigrate(objects...)
}

// CheckMigrate returns SQL statements and a probe error without asserting success.
// CheckMigrate 返回 SQL 及探测错误，由调用方决定失败后的处理方式。
func CheckMigrate(db *gorm.DB, objects []any) ([]string, error) {
	steps, err := GetMigrateOps(db, objects)
	if err != nil {
		return nil, err
	}
	sqs := steps.ForwardSQLs()
	if migrationparam.DebugMode() {
		zaplog.LOG.Debug("missing", zap.Int("size", len(steps)))
		if len(sqs) > 0 {
			debugMigrationSqs(sqs)
		}
		zaplog.SUG.Debugln("success")
	}
	return sqs, nil
}

func debugMigrationSqs(sqs []string) {
	zaplog.SUG.Debugln("-")
	for idx, sqx := range sqs {
		zaplog.SUG.Debug(
			"missing:",
			fmt.Sprintf("(%d/%d)", idx+1, len(sqs)),
			"\n",
			tint.PINK.Sprint("----------------"),
			"\n\n",
			tint.PINK.Sprint(sqx+";"),
			"\n\n",
			tint.PINK.Sprint("----------------"),
		)
	}
	zaplog.SUG.Debugln("-")
	zaplog.SUG.Debugln("-")
	zaplog.SUG.Debug(
		"scripts:",
		"\n",
		tint.CYAN.Sprint("----------------"),
		"\n\n",
		tint.CYAN.Sprint(strings.Join(sqs, ";\n\n")+";"),
		"\n\n",
		tint.CYAN.Sprint("----------------"),
	)
	zaplog.SUG.Debugln("-")
	zaplog.SUG.Debugln("-")
}
