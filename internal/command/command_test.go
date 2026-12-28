package command_test

import (
	"bytes"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/yylego/go-migrate/internal/command"
)

func TestNewRootCmd(t *testing.T) {
	scripts := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(scripts, "000001_create_notes.up.sql"), []byte("CREATE TABLE notes (id INTEGER PRIMARY KEY);"), 0600))
	require.NoError(t, os.WriteFile(filepath.Join(scripts, "000001_create_notes.down.sql"), []byte("DROP TABLE notes;"), 0600))
	require.NoError(t, os.WriteFile(filepath.Join(scripts, "000002_add_title.up.sql"), []byte("ALTER TABLE notes ADD COLUMN title TEXT;"), 0600))
	require.NoError(t, os.WriteFile(filepath.Join(scripts, "000002_add_title.down.sql"), []byte("ALTER TABLE notes DROP COLUMN title;"), 0600))
	db, dbURL := newSqliteDB(t)

	var out bytes.Buffer
	cmd := command.NewRootCmd()
	cmd.SetOut(&out)
	cmd.SetArgs([]string{"status", "--database", dbURL, "--path", scripts})
	require.NoError(t, cmd.ExecuteContext(t.Context()))
	require.Equal(t, "Database version: none\nPending migrations: 2 [1 2]\n", out.String())

	cmd = command.NewRootCmd()
	cmd.SetArgs([]string{"inc", "--database", dbURL, "--path", scripts})
	require.NoError(t, cmd.ExecuteContext(t.Context()))

	out.Reset()
	cmd = command.NewRootCmd()
	cmd.SetOut(&out)
	cmd.SetArgs([]string{"status", "--database", dbURL, "--path", scripts})
	require.NoError(t, cmd.ExecuteContext(t.Context()))
	require.Equal(t, "Database version: 1\nPending migrations: 1 [2]\n", out.String())

	// With the path pointing at a place that has no scripts, status says so instead of "nothing pending"
	// 脚本目录指错、里面没有脚本时，status 直接说明，不写成没有待执行的
	blank := t.TempDir()
	out.Reset()
	cmd = command.NewRootCmd()
	cmd.SetOut(&out)
	cmd.SetArgs([]string{"status", "--database", dbURL, "--path", blank})
	require.NoError(t, cmd.ExecuteContext(t.Context()))
	require.Equal(t, fmt.Sprintf("Database version: 1 (no script matches this version, check the scripts path)\nPending migrations: unknown, no scripts found at %q\n", blank), out.String())

	// Deployment scripts use --check: an error while a script is pending, none once each script has run
	// 部署脚本用 --check：还有待执行的脚本时返回错误，全部执行完就通过
	cmd = command.NewRootCmd()
	cmd.SetArgs([]string{"status", "--check", "--database", dbURL, "--path", scripts})
	require.EqualError(t, cmd.ExecuteContext(t.Context()), "migration status check: pending migrations: 1")

	cmd = command.NewRootCmd()
	cmd.SetArgs([]string{"inc", "--database", dbURL, "--path", scripts})
	require.NoError(t, cmd.ExecuteContext(t.Context()))

	cmd = command.NewRootCmd()
	cmd.SetArgs([]string{"status", "--check", "--database", dbURL, "--path", scripts})
	require.NoError(t, cmd.ExecuteContext(t.Context()))

	// Version 2 adds the title column, so the insert works
	// 版本 2 新增 title 列，插入才能成功
	_, err := db.Exec("INSERT INTO notes (title) VALUES (?)", "sample")
	require.NoError(t, err)

	// No step is left upward, and that is not a failure
	// 往上已经没有脚本，这不算失败
	cmd = command.NewRootCmd()
	cmd.SetArgs([]string{"inc", "--database", dbURL, "--path", scripts})
	require.NoError(t, cmd.ExecuteContext(t.Context()))

	// Rolling back version 2 drops the title column
	// 回滚版本 2 会删掉 title 列
	cmd = command.NewRootCmd()
	cmd.SetArgs([]string{"dec", "--database", dbURL, "--path", scripts})
	require.NoError(t, cmd.ExecuteContext(t.Context()))
	var columns int
	require.NoError(t, db.QueryRow("SELECT count(*) FROM pragma_table_info('notes') WHERE name = 'title'").Scan(&columns))
	require.Equal(t, 0, columns)
}

func TestMissingDownScript(t *testing.T) {
	scripts := filepath.Join(t.TempDir(), "migration scripts")
	require.NoError(t, os.Mkdir(scripts, 0700))
	require.NoError(t, os.WriteFile(
		filepath.Join(scripts, "000001_create_notes.up.sql"),
		[]byte("CREATE TABLE notes (id INTEGER PRIMARY KEY);"),
		0600,
	))
	_, dbURL := newSqliteDB(t)

	var out bytes.Buffer
	cmd := command.NewRootCmd()
	cmd.SetOut(&out)
	cmd.SetArgs([]string{"inc", "--database", dbURL, "--path", scripts})
	require.NoError(t, cmd.ExecuteContext(t.Context()))

	cmd = command.NewRootCmd()
	cmd.SetArgs([]string{"dec", "--database", dbURL, "--path", scripts})
	require.EqualError(t, cmd.ExecuteContext(t.Context()), "missing down script at version 1")

	out.Reset()
	cmd = command.NewRootCmd()
	cmd.SetOut(&out)
	cmd.SetArgs([]string{"status", "--database", dbURL, "--path", scripts})
	require.NoError(t, cmd.ExecuteContext(t.Context()))
	require.Equal(t, "Database version: 1\nPending migrations: 0 []\n", out.String())
}

func TestUnfinishedStep(t *testing.T) {
	scripts := t.TempDir()
	// The first statement takes effect, then the second one fails
	// 前一条语句已经生效，后一条失败
	require.NoError(t, os.WriteFile(filepath.Join(scripts, "000001_create_notes.up.sql"), []byte("CREATE TABLE notes (id INTEGER PRIMARY KEY); ALTER TABLE missing ADD COLUMN title TEXT;"), 0600))
	require.NoError(t, os.WriteFile(filepath.Join(scripts, "000001_create_notes.down.sql"), []byte("DROP TABLE notes;"), 0600))
	_, dbURL := newSqliteDB(t)

	cmd := command.NewRootCmd()
	cmd.SetArgs([]string{"inc", "--database", dbURL, "--path", scripts})
	require.Error(t, cmd.ExecuteContext(t.Context()))

	// The next command says what to do, and changes nothing
	// 再执行时说明该怎么处理，不改动数据库
	cmd = command.NewRootCmd()
	cmd.SetArgs([]string{"inc", "--database", dbURL, "--path", scripts})
	require.EqualError(t, cmd.ExecuteContext(t.Context()), "INC: not started, since the last step (heading to version 1) did not finish: check which of its statements took effect, finish the step in the database (undoing it works too), then record the resulting version with dirty = false in the migration records table (schema_migrations unless renamed)")

	var out bytes.Buffer
	cmd = command.NewRootCmd()
	cmd.SetOut(&out)
	cmd.SetArgs([]string{"status", "--database", dbURL, "--path", scripts})
	require.NoError(t, cmd.ExecuteContext(t.Context()))
	require.Equal(t, "Database version: 1 (DIRTY)\nPending migrations: 0 []\n", out.String())
}

func TestUnfinishedRollback(t *testing.T) {
	scripts := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(scripts, "000001_create_notes.up.sql"), []byte("CREATE TABLE notes (id INTEGER PRIMARY KEY);"), 0600))
	require.NoError(t, os.WriteFile(filepath.Join(scripts, "000001_create_notes.down.sql"), []byte("DROP TABLE notes; DROP TABLE missing;"), 0600))
	_, dbURL := newSqliteDB(t)

	cmd := command.NewRootCmd()
	cmd.SetArgs([]string{"inc", "--database", dbURL, "--path", scripts})
	require.NoError(t, cmd.ExecuteContext(t.Context()))

	cmd = command.NewRootCmd()
	cmd.SetArgs([]string{"dec", "--database", dbURL, "--path", scripts})
	require.Error(t, cmd.ExecuteContext(t.Context()))

	// The rollback was heading to the state with no script applied
	// 回滚要去的是一个脚本都没有执行的状态
	cmd = command.NewRootCmd()
	cmd.SetArgs([]string{"inc", "--database", dbURL, "--path", scripts})
	require.EqualError(t, cmd.ExecuteContext(t.Context()), "INC: not started, since the last step (heading to version none) did not finish: check which of its statements took effect, finish the step in the database (undoing it works too), then record the resulting version with dirty = false in the migration records table (schema_migrations unless renamed)")
}

func TestPasswordNotShown(t *testing.T) {
	// A bare % in the password breaks the URL; the message must not show the password
	// 密码里的 % 没有编码，地址解析失败；报错里不能出现密码
	cmd := command.NewRootCmd()
	cmd.SetArgs([]string{"status", "--database", "postgres://login:abc%zzz@127.0.0.1:5432/app", "--path", t.TempDir()})
	require.EqualError(t, cmd.ExecuteContext(t.Context()), `parse the --database URL: invalid URL escape "%zz"; percent-encode the password, such as %25 in place of %`)
}

func TestMigrateArgs(t *testing.T) {
	cmd := command.NewRootCmd()
	cmd.SetArgs([]string{"inc", "3"})
	require.EqualError(t, cmd.ExecuteContext(t.Context()), `unknown command "3" for "go-migrate inc"`)

	cmd = command.NewRootCmd()
	cmd.SetArgs([]string{"dec", "3"})
	require.EqualError(t, cmd.ExecuteContext(t.Context()), `unknown command "3" for "go-migrate dec"`)

	_, dbURL := newSqliteDB(t)
	t.Setenv("DATABASE_URL", dbURL)
	cmd = command.NewRootCmd()
	cmd.SetArgs([]string{"inc"})
	require.EqualError(t, cmd.ExecuteContext(t.Context()), "pass --database with the target database URL")
}

// newSqliteDB opens a SQLite database in RAM with a unique name, and gives the address that the command connects to
// Each command closes its connection when done, and the connection opened here keeps the database alive
//
// newSqliteDB 打开一个名字唯一的内存库，并返回命令连接它用的地址
// 每条命令跑完都会关掉自己的连接，这里打开的连接让内存库保留到测试结束
func newSqliteDB(t *testing.T) (*sql.DB, string) {
	dsn := fmt.Sprintf("file:/db-%s?mode=memory&cache=shared", uuid.New().String())
	db, err := sql.Open("sqlite3", dsn)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	require.NoError(t, db.PingContext(t.Context()))
	return db, "sqlite3://" + dsn
}
