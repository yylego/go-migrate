// Package migrationstate: reports the migration status — applied version, script versions, and pending schema changes
//
// migrationstate: 报告迁移状态——已应用版本、脚本版本、待处理的结构变更
package migrationstate

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"

	"github.com/golang-migrate/migrate/v4"
	"github.com/golang-migrate/migrate/v4/source"
	"github.com/spf13/cobra"
	"github.com/yylego/erero"
	"github.com/yylego/go-migrate/checkmigration"
	"github.com/yylego/go-migrate/migrationparam"
	"github.com/yylego/tint"
	"gorm.io/gorm"
)

// Config contains configuration options the status command needs
// Provides dependencies required when performing status inspection
//
// Config 包含状态命令所需的配置选项
// 提供执行状态检查时所需的依赖
type Config struct {
	Param       *migrationparam.MigrationParam // Migration connection // 迁移连接
	ScriptsPath string                         // Path to migration scripts DIR // 迁移脚本目录路径
	Objects     []any                          // GORM objects used in schema comparisons // 用于结构比较的 GORM 模型对象
}

// Status represents the current migration status
// Contains relevant information needed to understand migration state
//
// Status 表示当前迁移状态
// 包含理解迁移状态所需的相关信息
type Status struct {
	DatabaseVersion     uint     // Current database version // 当前数据库版本
	IsUnfinished        bool     // The last migration did not finish, what golang-migrate calls dirty // 上次迁移没有跑完，即 golang-migrate 说的 dirty
	HasMigrated         bool     // Migration applied flag // 迁移已应用标志
	LatestScriptVersion uint     // Latest version in scripts DIR // 脚本目录中的最新版本
	ScriptCount         int      // Count of migration scripts // 迁移脚本数量
	PendingCount        int      // Count of pending migrations // 待执行迁移数量
	IsUpToDate          bool     // No pending migration, and the last migration finished // 没有待执行迁移，上次迁移也已完成
	PendingVersions     []uint   // List of pending migration versions // 待执行迁移版本列表
	SchemaChecked       bool     // Models were given and compared with the database // 传了模型并和数据库做了比对
	SchemaDiffCount     int      // Count of schema differences // 结构差异数量
	SchemaDiffSQLs      []string // SQL statements showing schema differences // 结构差异的 SQL 语句
}

// GetStatus inspects the applied version, script versions, and schema diff, and returns them as Status
//
// GetStatus 检查已应用版本、脚本版本和结构差异，打包成 Status 返回
func GetStatus(db *gorm.DB, migration *migrate.Migrate, scriptsPath string, objects []any) (*Status, error) {
	status := &Status{}

	// Get database version
	// 获取数据库版本
	version, unfinished, err := migration.Version()
	switch {
	case errors.Is(err, migrate.ErrNilVersion):
		// No migration has run yet: HasMigrated stays false, DatabaseVersion stays 0
		// 还没有跑过迁移：HasMigrated 保持 false，DatabaseVersion 保持 0
	case err != nil:
		return nil, erero.Wro(err)
	default:
		status.HasMigrated = true
		status.DatabaseVersion = version
		status.IsUnfinished = unfinished
	}

	// Scan scripts DIR and extract versions
	// 扫描脚本目录并提取版本
	scriptVersions, err := scanScriptVersions(scriptsPath)
	if err != nil {
		return nil, erero.Wro(err)
	}
	status.ScriptCount = len(scriptVersions)
	if len(scriptVersions) > 0 {
		status.LatestScriptVersion = scriptVersions[len(scriptVersions)-1]
	}

	// Calculate pending migrations
	// 计算待执行迁移
	for _, v := range scriptVersions {
		if !status.HasMigrated || v > status.DatabaseVersion {
			status.PendingVersions = append(status.PendingVersions, v)
		}
	}
	status.PendingCount = len(status.PendingVersions)
	// When the last migration did not finish, the database is not up to date
	// 上次迁移停在半路（未完成状态），不算已是最新
	status.IsUpToDate = status.PendingCount == 0 && !status.IsUnfinished

	// Check schema differences when objects are provided
	// 当提供对象时检查结构差异
	if len(objects) > 0 {
		migrateOps, err := checkmigration.GetMigrateOps(db, objects)
		if err != nil {
			return nil, erero.Wro(err)
		}
		status.SchemaChecked = true
		status.SchemaDiffSQLs = migrateOps.ForwardSQLs()
		status.SchemaDiffCount = len(status.SchemaDiffSQLs)
	}

	return status, nil
}

// scanScriptVersions reads script DIR and extracts version numbers
// Returns sorted list of unique version numbers
//
// scanScriptVersions 读取脚本目录并提取版本号
// 返回排序后的唯一版本号列表
func scanScriptVersions(scriptsPath string) ([]uint, error) {
	entries, err := os.ReadDir(scriptsPath)
	if err != nil {
		return nil, erero.Wro(err)
	}

	versionSet := make(map[uint]bool)
	for _, item := range entries {
		if item.IsDir() {
			continue
		}
		migration, err := source.DefaultParse(item.Name())
		if err != nil {
			continue // Skip files that don't match migration pattern // 跳过不匹配迁移模式的文件
		}
		versionSet[migration.Version] = true
	}

	return slices.Sorted(maps.Keys(versionSet)), nil
}

// ShowStatus outputs status information in a readable format
// Colored output improves reading experience
// The result (versions, schema diff SQL) prints in each run as the command output
//
// ShowStatus 以可读格式输出状态信息
// 彩色输出提升阅读体验
// 结果（版本、结构差异 SQL）作为命令输出，每次都会打印
func ShowStatus(status *Status) {
	tint.CYAN.ShowMessage("=== Migration Status ===")

	// Database version
	// 数据库版本
	if status.HasMigrated {
		if status.IsUnfinished {
			tint.RED.ShowMessage(fmt.Sprintf("Database Version: %d (DIRTY)", status.DatabaseVersion))
		} else {
			tint.GREEN.ShowMessage(fmt.Sprintf("Database Version: %d", status.DatabaseVersion))
		}
	} else {
		tint.YELLOW.ShowMessage("Database Version: (none - no migration records)")
	}

	// Script info
	// 脚本信息
	if status.ScriptCount > 0 {
		tint.GREEN.ShowMessage(fmt.Sprintf("Scripts Latest: %d (%d scripts)", status.LatestScriptVersion, status.ScriptCount))
	} else {
		tint.YELLOW.ShowMessage("Scripts Latest: (none - no scripts found)")
	}

	// Pending migrations
	// 待执行迁移
	switch {
	case status.PendingCount > 0:
		tint.YELLOW.ShowMessage(fmt.Sprintf("Pending Migrations: %d", status.PendingCount))
		fmt.Println("  Versions:", status.PendingVersions)
	case status.IsUnfinished:
		tint.YELLOW.ShowMessage("Pending Migrations: 0 (not up to date - the last migration did not finish)")
	default:
		tint.GREEN.ShowMessage("Pending Migrations: 0 (up to date)")
	}

	// Schema differences
	// 结构差异
	switch {
	case !status.SchemaChecked:
		tint.YELLOW.ShowMessage("Schema Differences: (not checked - no models given)")
	case status.SchemaDiffCount > 0:
		tint.YELLOW.ShowMessage(fmt.Sprintf("Schema Differences: %d", status.SchemaDiffCount))
		fmt.Println("  (GORM detected schema differences; inspect migration scripts before applying changes)")
		for i, statement := range status.SchemaDiffSQLs {
			fmt.Println("->", i+1, "->", statement)
		}
	default:
		tint.GREEN.ShowMessage("Schema Differences: 0 (Models match database)")
	}
}

// NewStatusCmd creates the cobra command that prints the migration status
//
// NewStatusCmd 创建打印迁移状态的 cobra 命令
func NewStatusCmd(cfg *Config) *cobra.Command {
	return &cobra.Command{
		Use:          "status",
		Short:        "Show migration status",
		Long:         "Show current database version, script versions, pending migrations and schema differences",
		Args:         cobra.NoArgs,
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			migration, cleanup := cfg.Param.Migration()
			defer cleanup()

			db, cleanup2 := cfg.Param.DB()
			defer cleanup2()
			status, err := GetStatus(db, migration, cfg.ScriptsPath, cfg.Objects)
			if err != nil {
				return err
			}
			ShowStatus(status)
			return nil
		},
	}
}
