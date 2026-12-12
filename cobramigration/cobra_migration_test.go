package cobramigration_test

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/golang-migrate/migrate/v4"
	"github.com/golang-migrate/migrate/v4/database/sqlite3"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/yylego/go-migrate/cobramigration"
	"github.com/yylego/go-migrate/migrationparam"
	"github.com/yylego/go-migrate/newmigrate"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestNewMigrateCmd(t *testing.T) {
	// Building the command tree opens no connection, so the builders can be left out here
	// 构建命令树不会建立连接，所以这里可以不传构建函数
	cmd := cobramigration.NewMigrateCmd(migrationparam.NewMigrationParam(nil, nil), os.DirFS(t.TempDir()))
	require.Equal(t, "migrate", cmd.Name())

	var names []string
	for _, sub := range cmd.Commands() {
		names = append(names, sub.Name())
	}
	require.ElementsMatch(t, []string{"inc", "dec"}, names)
}

func TestMigrateStepProgress(t *testing.T) {
	scripts := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(scripts, "0_notes.up.sql"), []byte("CREATE TABLE notes (id INTEGER PRIMARY KEY);"), 0600))
	require.NoError(t, os.WriteFile(filepath.Join(scripts, "0_notes.down.sql"), []byte("DROP TABLE notes;"), 0600))
	require.NoError(t, os.WriteFile(filepath.Join(scripts, "42_title.up.sql"), []byte("ALTER TABLE notes ADD COLUMN title TEXT;"), 0600))
	require.NoError(t, os.WriteFile(filepath.Join(scripts, "42_title.down.sql"), []byte("ALTER TABLE notes DROP COLUMN title;"), 0600))
	dsn := fmt.Sprintf("file:db-%s?mode=memory&cache=shared", uuid.New().String())
	param := migrationparam.NewMigrationParam(
		func() *gorm.DB {
			db, err := gorm.Open(sqlite.Open(dsn))
			require.NoError(t, err)
			return db
		},
		func(db *gorm.DB) *migrate.Migrate {
			conn, err := db.DB()
			require.NoError(t, err)
			migrationDB, err := sqlite3.WithInstance(conn, &sqlite3.Config{})
			require.NoError(t, err)
			migration, err := newmigrate.NewWithScriptsAndDatabase(&newmigrate.ScriptsAndDatabaseParam{
				ScriptsInRoot:    scripts,
				DatabaseName:     "sqlite3",
				DatabaseInstance: migrationDB,
			})
			require.NoError(t, err)
			return migration
		},
	)
	// golang-migrate keeps the current version in schema_migrations
	// Each command closes its connection when done, and this open connection keeps the in-memory database alive
	// golang-migrate 把当前版本记在 schema_migrations 表里
	// 每条命令跑完都会关掉自己的连接，这条一直开着的连接让内存库保留下来
	check, err := gorm.Open(sqlite.Open(dsn))
	require.NoError(t, err)
	checkConn, err := check.DB()
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, checkConn.Close()) })

	cmd := cobramigration.NewMigrateCmd(param, os.DirFS(scripts))
	cmd.SetArgs([]string{"inc"})
	require.NoError(t, cmd.ExecuteContext(t.Context()))
	var versions []int64
	require.NoError(t, check.Raw("SELECT version FROM schema_migrations").Scan(&versions).Error)
	require.Equal(t, []int64{0}, versions)

	cmd.SetArgs([]string{"inc"})
	require.NoError(t, cmd.ExecuteContext(t.Context()))
	require.NoError(t, check.Raw("SELECT version FROM schema_migrations").Scan(&versions).Error)
	require.Equal(t, []int64{42}, versions)

	// No step is left upward, and that is not a failure
	// 往上已经没有脚本，这不算失败
	cmd.SetArgs([]string{"inc"})
	require.NoError(t, cmd.ExecuteContext(t.Context()))
	require.NoError(t, check.Raw("SELECT version FROM schema_migrations").Scan(&versions).Error)
	require.Equal(t, []int64{42}, versions)

	cmd.SetArgs([]string{"dec"})
	require.NoError(t, cmd.ExecuteContext(t.Context()))
	require.NoError(t, check.Raw("SELECT version FROM schema_migrations").Scan(&versions).Error)
	require.Equal(t, []int64{0}, versions)

	cmd.SetArgs([]string{"dec"})
	require.NoError(t, cmd.ExecuteContext(t.Context()))
	versions = nil
	require.NoError(t, check.Raw("SELECT version FROM schema_migrations").Scan(&versions).Error)
	require.Empty(t, versions)

	// With the down script gone, the rollback gives an error, and both the version and the table remain
	// 缺少 down 脚本时回滚返回错误，版本号和表都保持原样
	cmd.SetArgs([]string{"inc"})
	require.NoError(t, cmd.ExecuteContext(t.Context()))
	require.NoError(t, os.Remove(filepath.Join(scripts, "0_notes.down.sql")))
	cmd.SetArgs([]string{"dec"})
	require.EqualError(t, cmd.ExecuteContext(t.Context()), "missing down script at version 0")
	require.NoError(t, check.Raw("SELECT version FROM schema_migrations").Scan(&versions).Error)
	require.Equal(t, []int64{0}, versions)
	require.True(t, check.Migrator().HasTable("notes"))
}
