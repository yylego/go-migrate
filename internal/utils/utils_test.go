package utils_test

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/golang-migrate/migrate/v4"
	"github.com/golang-migrate/migrate/v4/database/sqlite3"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/yylego/go-migrate/internal/utils"
	"github.com/yylego/go-migrate/newmigrate"
)

func TestCheckStep(t *testing.T) {
	t.Run("case-1", func(t *testing.T) {
		// The scripts path holds no scripts: an error, not "no step available"
		// 脚本目录里没有脚本：返回错误，不当成"没有下一步"
		scriptsPath := t.TempDir()
		migration := newSqliteMigration(t, scriptsPath)
		entries, err := os.ReadDir(scriptsPath)
		require.NoError(t, err)
		require.EqualError(t, utils.CheckStep(migration, entries, 1), "no migration scripts found, check the scripts path")
	})

	t.Run("case-2", func(t *testing.T) {
		scriptsPath := t.TempDir()
		require.NoError(t, os.WriteFile(filepath.Join(scriptsPath, "000001_create_users.up.sql"), []byte("CREATE TABLE users (id INTEGER PRIMARY KEY);"), 0o644))
		require.NoError(t, os.WriteFile(filepath.Join(scriptsPath, "000001_create_users.down.sql"), []byte("DROP TABLE users;"), 0o644))
		migration := newSqliteMigration(t, scriptsPath)
		entries, err := os.ReadDir(scriptsPath)
		require.NoError(t, err)
		require.NoError(t, utils.CheckStep(migration, entries, 1))
		require.NoError(t, migration.Steps(1))

		// At the latest version, no step is left upward, and that is not a failure
		// 已是最新版本，往上没有脚本，这不算失败
		require.NoError(t, utils.CheckStep(migration, entries, 1))

		// The database is at version 1, yet the scripts start at version 2
		// 数据库在版本 1，脚本目录里却只有版本 2
		unmatchedPath := t.TempDir()
		require.NoError(t, os.WriteFile(filepath.Join(unmatchedPath, "000002_create_notes.up.sql"), []byte("CREATE TABLE notes (id INTEGER PRIMARY KEY);"), 0o644))
		entries, err = os.ReadDir(unmatchedPath)
		require.NoError(t, err)
		require.EqualError(t, utils.CheckStep(migration, entries, 1), "no script matches database version 1, check the scripts path")
	})
}

func newSqliteMigration(t *testing.T, scriptsPath string) *migrate.Migrate {
	migration, err := newmigrate.NewWithScriptsAndDBSource[*sqlite3.Sqlite](&newmigrate.ScriptsAndDBSourceParam{
		ScriptsInRoot: scriptsPath,
		ConnectSource: fmt.Sprintf("sqlite3://file:/db-%s?mode=memory&cache=shared", uuid.New().String()),
	})
	require.NoError(t, err)
	t.Cleanup(func() {
		sourceCause, databaseCause := migration.Close()
		require.NoError(t, sourceCause)
		require.NoError(t, databaseCause)
	})
	return migration
}
