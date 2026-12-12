// Package newmigrate_test provides tests that validate migration instance creation
//
// newmigrate_test 包提供验证迁移实例创建的测试
package newmigrate_test

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/golang-migrate/migrate/v4/database/sqlite3"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/yylego/go-migrate/newmigrate"
)

func TestNewWithScriptsAndDBSource(t *testing.T) {
	// Spaces, #, ? and % in the scripts path are plain path content, not URL syntax
	// 脚本路径里的空格、#、?、% 是路径内容，不会被当作 URL 语法
	path := filepath.Join(t.TempDir(), "scripts #1?v2%done")
	require.NoError(t, os.Mkdir(path, 0700))
	require.NoError(t, os.WriteFile(filepath.Join(path, "1_init.up.sql"), []byte("CREATE TABLE notes (id INTEGER PRIMARY KEY);"), 0600))

	migration, err := newmigrate.NewWithScriptsAndDBSource[*sqlite3.Sqlite](&newmigrate.ScriptsAndDBSourceParam{
		ScriptsInRoot: path,
		ConnectSource: fmt.Sprintf("sqlite3://file:/db-%s?mode=memory&cache=shared", uuid.New().String()),
	})
	require.NoError(t, err)
	t.Cleanup(func() {
		sourceCause, databaseCause := migration.Close()
		require.NoError(t, sourceCause)
		require.NoError(t, databaseCause)
	})

	require.NoError(t, migration.Steps(1))
	version, unfinished, err := migration.Version()
	require.NoError(t, err)
	require.Equal(t, uint(1), version)
	require.False(t, unfinished)
}

func TestNewWithScriptsAndDatabase(t *testing.T) {
	// Spaces, #, ? and % in the scripts path are plain path content, not URL syntax
	// 脚本路径里的空格、#、?、% 是路径内容，不会被当作 URL 语法
	path := filepath.Join(t.TempDir(), "scripts #1?v2%done")
	require.NoError(t, os.Mkdir(path, 0700))
	require.NoError(t, os.WriteFile(filepath.Join(path, "1_init.up.sql"), []byte("CREATE TABLE notes (id INTEGER PRIMARY KEY);"), 0600))

	dsn := fmt.Sprintf("file:db-%s?mode=memory&cache=shared", uuid.New().String())
	conn, err := sql.Open("sqlite3", dsn)
	require.NoError(t, err)
	migrationDB, err := sqlite3.WithInstance(conn, &sqlite3.Config{})
	require.NoError(t, err)

	migration, err := newmigrate.NewWithScriptsAndDatabase(&newmigrate.ScriptsAndDatabaseParam{
		ScriptsInRoot:    path,
		DatabaseName:     "sqlite3",
		DatabaseInstance: migrationDB,
	})
	require.NoError(t, err)
	t.Cleanup(func() {
		sourceCause, databaseCause := migration.Close()
		require.NoError(t, sourceCause)
		require.NoError(t, databaseCause)
	})

	require.NoError(t, migration.Steps(1))
	version, unfinished, err := migration.Version()
	require.NoError(t, err)
	require.Equal(t, uint(1), version)
	require.False(t, unfinished)
}

func TestNewWithEmbedFsAndDatabase(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, os.Mkdir(filepath.Join(root, "migrations"), 0700))
	require.NoError(t, os.WriteFile(filepath.Join(root, "migrations", "1_init.up.sql"), []byte("CREATE TABLE notes (id INTEGER PRIMARY KEY);"), 0600))

	dsn := fmt.Sprintf("file:db-%s?mode=memory&cache=shared", uuid.New().String())
	conn, err := sql.Open("sqlite3", dsn)
	require.NoError(t, err)
	migrationDB, err := sqlite3.WithInstance(conn, &sqlite3.Config{})
	require.NoError(t, err)

	migration, err := newmigrate.NewWithEmbedFsAndDatabase(&newmigrate.EmbedFsAndDatabaseParam{
		MigrationsFS:     os.DirFS(root),
		EmbedPath:        "migrations",
		DatabaseName:     "sqlite3",
		DatabaseInstance: migrationDB,
	})
	require.NoError(t, err)
	t.Cleanup(func() {
		sourceCause, databaseCause := migration.Close()
		require.NoError(t, sourceCause)
		require.NoError(t, databaseCause)
	})

	require.NoError(t, migration.Steps(1))
	version, unfinished, err := migration.Version()
	require.NoError(t, err)
	require.Equal(t, uint(1), version)
	require.False(t, unfinished)
}
