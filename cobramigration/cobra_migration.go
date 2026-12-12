// Package cobramigration: Cobra CLI commands to run golang-migrate migrations
// Includes version reporting and single migration steps
//
// cobramigration: 运行 golang-migrate 迁移的 Cobra CLI 命令
// 涵盖版本查看和单步迁移
package cobramigration

import (
	"errors"
	"fmt"
	"io/fs"

	"github.com/golang-migrate/migrate/v4"
	"github.com/spf13/cobra"
	"github.com/yylego/go-migrate/internal/utils"
	"github.com/yylego/go-migrate/migrationparam"
	"github.com/yylego/tint"
)

// NewMigrateCmd builds the migrate command tree with its subcommands
// Connections open just when a command runs, not while the tree is built; each run cleans them up
// The root of scripts must be the same scripts path that param uses
// Each command moves one step, and no command runs the pending scripts in one go: with AI running the migrations,
// the point is to take one step, read the result, and then decide on the next one
//
// NewMigrateCmd 构建 migrate 命令树及其子命令
// 连接在命令运行时才建立（而非构建命令树时），每次运行结束会清理
// scripts 的根目录须与 param 使用的迁移脚本目录一致
// 每条命令只走一步，不提供一次跑完全部脚本的命令：现在由 AI 执行迁移，
// 要的是走一步、看清结果、再决定下一步
func NewMigrateCmd(param *migrationparam.MigrationParam, scripts fs.FS) *cobra.Command {
	// Create root command
	var rootCmd = &cobra.Command{
		Use:          "migrate",
		Short:        "Database migration",
		Long:         "Database migration",
		Args:         cobra.NoArgs,
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			migration, cleanup := param.Migration()
			defer cleanup()

			version, unfinished, err := migration.Version()
			if err != nil {
				// No version yet is fine; show "none", since 0 can be a version in use
				// 还没有版本属正常；显示 none，因为 0 也可以是一个真实的版本号
				if errors.Is(err, migrate.ErrNilVersion) {
					tint.BLUE.ShowMessage("none")
					return nil
				}
				return fmt.Errorf("read migration version: %w", err)
			}
			if unfinished {
				tint.RED.ShowMessage(version, "(DIRTY)")
			} else {
				tint.GREEN.ShowMessage(version)
			}
			return nil
		},
	}

	rootCmd.AddCommand(
		newStepCmd(param, scripts, "inc", "Run next step (+1)", 1),
		newStepCmd(param, scripts, "dec", "Rollback one step (-1)", -1),
	)

	return rootCmd
}

func newStepCmd(param *migrationparam.MigrationParam, scripts fs.FS, name, description string, step int) *cobra.Command {
	return &cobra.Command{
		Use:          name,
		Short:        description,
		Args:         cobra.NoArgs,
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if scripts == nil {
				return errors.New("migration scripts are required")
			}
			entries, err := fs.ReadDir(scripts, ".")
			if err != nil {
				return fmt.Errorf("read migration scripts: %w", err)
			}
			migration, cleanup := param.Migration()
			defer cleanup()

			if err := utils.CheckStep(migration, entries, step); err != nil {
				return err
			}
			return utils.ReportStep(cmd, migration, entries, migration.Steps(step))
		},
	}
}
