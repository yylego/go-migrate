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
	"strings"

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
	Param         *migrationparam.MigrationParam // Migration connection // 迁移连接
	ScriptsPath   string                         // Path to migration scripts DIR // 迁移脚本目录路径
	Objects       []any                          // GORM objects used in schema comparisons // 用于结构比较的 GORM 模型对象
	AcceptedDiffs []string                       // Differences reviewed and accepted, each the complete text that status prints past the "-> 1 ->" mark, see Status.AcceptDiffs // 看过并认可的差异，每条是 status 在 "-> 1 ->" 后面打印的整条文字，见 Status.AcceptDiffs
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
	IsScriptMissing     bool     // No script matches the database version, which happens when the scripts path is wrong and when the database is ahead of the scripts // 没有脚本对得上数据库版本：脚本目录不对，或者脚本比数据库旧
	PendingCount        int      // Count of pending migrations // 待执行迁移数量
	IsUpToDate          bool     // Scripts exist, none is pending, one matches the database version, and the last migration finished // 有脚本且没有待执行的，数据库版本对得上脚本，上次迁移也已完成
	PendingVersions     []uint   // List of pending migration versions // 待执行迁移版本列表
	SchemaChecked       bool     // Models were given and compared with the database // 传了模型并和数据库做了比对
	SchemaDiffCount     int      // Count of schema differences, accepted ones left out // 结构差异数量，不含已认可的
	SchemaDiffSQLs      []string // SQL statements showing schema differences, accepted ones left out // 结构差异的 SQL 语句，不含已认可的
	DatabaseExtras      []string // Columns, indexes and constraints that the database has and the models do not, accepted ones left out // 数据库里有、模型里没有的列、索引、约束，不含已认可的
	AcceptedDiffs       []string // Differences that AcceptDiffs matched // AcceptDiffs 对上的差异
	OutdatedAccepts     []string // Accepted differences that match nothing now, drop them from the list // 认可名单里已经不存在的差异，该从名单里去掉
}

// AcceptDiffs moves the differences in the accepted list out of SchemaDiffSQLs and DatabaseExtras, so the ones left are new
// Some differences between hand-written scripts and models are harmless, such as integer and bigint. Which ones, the project decides
// It compares the complete text, a statement that changes in some part counts as a new difference
//
// AcceptDiffs 把认可名单里的差异从 SchemaDiffSQLs 和 DatabaseExtras 移走，留下来的就是新出现的
// 手写脚本和模型之间有些差异没有影响，如 integer 和 bigint，哪些算没有影响由项目自己定
// 比对的是整条文字，语句有任何变化都算新的差异
func (status *Status) AcceptDiffs(accepted []string) {
	status.SchemaDiffSQLs = status.takeAccepted(status.SchemaDiffSQLs, accepted)
	status.SchemaDiffCount = len(status.SchemaDiffSQLs)
	status.DatabaseExtras = status.takeAccepted(status.DatabaseExtras, accepted)
	if status.SchemaChecked {
		for _, item := range accepted {
			if !slices.Contains(status.AcceptedDiffs, item) {
				status.OutdatedAccepts = append(status.OutdatedAccepts, item)
			}
		}
	}
}

// takeAccepted moves the accepted items into AcceptedDiffs and returns the remaining ones
// takeAccepted 把认可的几条移到 AcceptedDiffs，返回剩下的
func (status *Status) takeAccepted(items []string, accepted []string) []string {
	var remaining []string
	for _, item := range items {
		if slices.Contains(accepted, item) {
			status.AcceptedDiffs = append(status.AcceptedDiffs, item)
		} else {
			remaining = append(remaining, item)
		}
	}
	return remaining
}

// Check gives an error when the last migration did not finish, when the scripts do not match the database version,
// when migrations are pending, and when the models do not match the database
// It serves deployment scripts, see the --check flag of the status command
//
// Check 在上次迁移没有跑完、脚本对不上数据库版本、还有待执行的迁移、模型和数据库还有差异时返回错误
// 供部署脚本使用，见 status 命令的 --check 参数
func (status *Status) Check() error {
	var causes []string
	if status.IsUnfinished {
		causes = append(causes, "the last migration did not finish")
	}
	switch {
	case status.ScriptCount == 0:
		causes = append(causes, "no migration scripts found, check the scripts path")
	case status.IsScriptMissing:
		causes = append(causes, fmt.Sprintf("no script matches database version %d, check the scripts path", status.DatabaseVersion))
	}
	if status.PendingCount > 0 {
		causes = append(causes, fmt.Sprintf("pending migrations: %d", status.PendingCount))
	}
	if status.SchemaDiffCount > 0 {
		causes = append(causes, fmt.Sprintf("schema differences: %d", status.SchemaDiffCount))
	}
	if len(status.DatabaseExtras) > 0 {
		causes = append(causes, fmt.Sprintf("database extras: %d", len(status.DatabaseExtras)))
	}
	if len(causes) > 0 {
		// Work left to do is an expected result, not a fault in the program, so it comes back with no log and no stack
		// 还有事没做完是正常的检查结果，不是程序出错，所以不打日志、不带调用栈
		return fmt.Errorf("migration status check: %s", strings.Join(causes, ", "))
	}
	return nil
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
		// No script is applied: HasMigrated stays false, DatabaseVersion stays 0
		// When the rollback of the first script fails in the middle, golang-migrate gives this same result without the unfinished mark,
		// so IsUnfinished stays false here; the next inc / dec reports the unfinished step
		// 没有脚本生效：HasMigrated 保持 false，DatabaseVersion 保持 0
		// 回滚第一个脚本时中途失败，golang-migrate 返回的也是这个结果，不带 dirty 标记，
		// 所以这时 IsUnfinished 是 false；再执行 inc / dec 时会报出没有跑完的那一步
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
	status.IsScriptMissing = status.HasMigrated && !slices.Contains(scriptVersions, status.DatabaseVersion)

	// Calculate pending migrations
	// 计算待执行迁移
	for _, v := range scriptVersions {
		if !status.HasMigrated || v > status.DatabaseVersion {
			status.PendingVersions = append(status.PendingVersions, v)
		}
	}
	status.PendingCount = len(status.PendingVersions)
	// Nothing pending is not enough: the last migration can be unfinished, and the scripts can be missing
	// 只凭没有待执行的脚本还不够：上次迁移可能停在半路，脚本也可能根本没找到
	status.IsUpToDate = status.PendingCount == 0 && !status.IsUnfinished && status.ScriptCount > 0 && !status.IsScriptMissing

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

		extras, err := checkmigration.FindExtras(db, objects)
		if err != nil {
			return nil, erero.Wro(err)
		}
		for _, extra := range extras {
			status.DatabaseExtras = append(status.DatabaseExtras, extra.String())
		}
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
	fmt.Println(tint.CYAN.Sprint("=== Migration Status ==="))

	// Database version
	// 数据库版本
	if status.HasMigrated {
		switch {
		case status.IsUnfinished:
			fmt.Println(tint.RED.Sprint(fmt.Sprintf("Database Version: %d (DIRTY)", status.DatabaseVersion)))
		case status.IsScriptMissing:
			fmt.Println(tint.RED.Sprint(fmt.Sprintf("Database Version: %d (no script matches this version - check the scripts path)", status.DatabaseVersion)))
		default:
			fmt.Println(tint.GREEN.Sprint(fmt.Sprintf("Database Version: %d", status.DatabaseVersion)))
		}
	} else {
		fmt.Println(tint.YELLOW.Sprint("Database Version: (none - no script applied)"))
	}

	// Script info
	// 脚本信息
	if status.ScriptCount > 0 {
		fmt.Println(tint.GREEN.Sprint(fmt.Sprintf("Scripts Latest: %d (%d scripts)", status.LatestScriptVersion, status.ScriptCount)))
	} else {
		fmt.Println(tint.YELLOW.Sprint("Scripts Latest: (none - no scripts found)"))
	}

	// Pending migrations
	// 待执行迁移
	switch {
	case status.PendingCount > 0:
		fmt.Println(tint.YELLOW.Sprint(fmt.Sprintf("Pending Migrations: %d", status.PendingCount)))
		fmt.Println("  Versions:", status.PendingVersions)
	case status.IsUnfinished:
		fmt.Println(tint.YELLOW.Sprint("Pending Migrations: 0 (not up to date - the last migration did not finish)"))
	case status.ScriptCount == 0:
		fmt.Println(tint.YELLOW.Sprint("Pending Migrations: 0 (no scripts to compare with - check the scripts path)"))
	case status.IsScriptMissing:
		fmt.Println(tint.YELLOW.Sprint("Pending Migrations: 0 (not up to date - see the database version above)"))
	default:
		fmt.Println(tint.GREEN.Sprint("Pending Migrations: 0 (up to date)"))
	}

	// Schema differences: what the models need and the database lacks
	// 结构差异：模型需要而数据库缺少的
	switch {
	case !status.SchemaChecked:
		fmt.Println(tint.YELLOW.Sprint("Schema Differences: (not checked - no models given)"))
	case status.SchemaDiffCount > 0:
		fmt.Println(tint.YELLOW.Sprint(fmt.Sprintf("Schema Differences: %d", status.SchemaDiffCount)))
		fmt.Println("  (GORM detected schema differences; inspect migration scripts before applying changes)")
		for i, statement := range status.SchemaDiffSQLs {
			fmt.Println("->", i+1, "->", statement)
		}
	default:
		fmt.Println(tint.GREEN.Sprint("Schema Differences: 0 (the database has what the models need)"))
	}

	// Database extras: what the database has and the models do not
	// 数据库多出来的：数据库里有而模型里没有的
	switch {
	case !status.SchemaChecked:
		// The line above says that no models are given
		// 上一行已经写明没有传模型
	case len(status.DatabaseExtras) > 0:
		fmt.Println(tint.YELLOW.Sprint(fmt.Sprintf("Database Extras: %d", len(status.DatabaseExtras))))
		fmt.Println("  (the database has these and the models do not)")
		for i, extra := range status.DatabaseExtras {
			fmt.Println("->", i+1, "->", extra)
		}
	default:
		fmt.Println(tint.GREEN.Sprint("Database Extras: 0"))
	}

	// Accepted differences
	// 已认可的差异
	if len(status.AcceptedDiffs) > 0 {
		fmt.Printf("Accepted Differences: %d (left out above)\n", len(status.AcceptedDiffs))
	}
	if len(status.OutdatedAccepts) > 0 {
		fmt.Println(tint.YELLOW.Sprint(fmt.Sprintf("Outdated Accepted Differences: %d (these match nothing now, drop them from the accepted list)", len(status.OutdatedAccepts))))
		for i, statement := range status.OutdatedAccepts {
			fmt.Println("->", i+1, "->", statement)
		}
	}
}

// NewStatusCmd creates the cobra command that prints the migration status
// With --check it also returns an error when something is left to do, see Status.Check
//
// NewStatusCmd 创建打印迁移状态的 cobra 命令
// 带上 --check 时，还有事情没做完就返回错误，见 Status.Check
func NewStatusCmd(cfg *Config) *cobra.Command {
	var check bool
	cmd := &cobra.Command{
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
			status.AcceptDiffs(cfg.AcceptedDiffs)
			ShowStatus(status)
			if check {
				return status.Check()
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&check, "check", false, "exit with a non-zero code when the last migration did not finish, when the scripts do not match the database version, when migrations are pending, and when the models do not match the database")
	return cmd
}
