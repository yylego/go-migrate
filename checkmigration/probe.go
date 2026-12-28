package checkmigration

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/yylego/go-migrate/migrationparam"
	"gorm.io/gorm"
)

// probeDialect keeps SQL output scoped to the capture's debug flag.
// probeDialect 将 SQL 输出限定在捕获器的调试开关内。
type probeDialect struct {
	gorm.Dialector
	capture *statementCapture
}

func (d probeDialect) Migrator(db *gorm.DB) gorm.Migrator {
	// AutoMigrate wraps its execution session in GORM's stdout SQL log.
	// Restore the capture at each migration dispatch; retain DryRun and the dialect.
	// AutoMigrate 为执行会话包上直接打印到 stdout 的日志器。
	// 每次分派迁移操作时恢复捕获器，保留 DryRun 和原有方言行为。
	session := db.Session(&gorm.Session{
		Logger: d.capture,
	})
	return d.Dialector.Migrator(session)
}

// probeConn records the failed reads that GORM drops: with the MySQL and SQLite drivers, HasTable, HasIndex and HasConstraint
// read one row, and give false when that read breaks, with no trace of it in the log
//
// probeConn 记下 GORM 丢掉的读取错误：在 MySQL 和 SQLite 上，HasTable、HasIndex、HasConstraint
// 读一行数据，忽略它的错误直接返回 false，日志里也看不到
type probeConn struct {
	gorm.ConnPool
	capture *statementCapture
}

func (c *probeConn) QueryRowContext(ctx context.Context, statement string, args ...any) *sql.Row {
	row := c.ConnPool.QueryRowContext(ctx, statement, args...)
	if err := row.Err(); err != nil {
		c.capture.recordFault(statement, err)
	}
	return row
}

// newProbeSession builds a session that reads the schema, the supplied db stays as it is
// Once the reads are done, check probeFault of the capture: some GORM functions hide failed reads
//
// newProbeSession 创建读取结构用的会话，不改动传入的 db
// 读完以后要看捕获器的 probeFault：GORM 有些函数会把错误藏起来
func newProbeSession(db *gorm.DB, config *gorm.Session) (*gorm.DB, *statementCapture, error) {
	if db == nil {
		return nil, nil, fmt.Errorf("db is nil")
	}
	if db.Error != nil {
		return nil, nil, db.Error
	}
	capture := &statementCapture{
		sqls:      make([]string, 0),
		debugMode: migrationparam.DebugMode(),
	}
	config.Logger = capture
	// Passing the context makes GORM clone the statement, so the connection set below does not leak into the supplied db
	// 带上 context，GORM 就会复制一份 Statement，下面换掉的连接池才不会影响传入的 db
	config.Context = db.Statement.Context
	probe := db.Session(config)
	probe.Statement.ConnPool = &probeConn{
		ConnPool: probe.Statement.ConnPool,
		capture:  capture,
	}
	return probe, capture, nil
}
