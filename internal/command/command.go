// Package command builds the commands of the standalone go-migrate CLI
// The main package just starts them, so tests exercise this package and leave main alone
//
// command: 构建独立命令行 go-migrate 的各条命令
// main 包只负责启动，测试都写在 command 包里
package command

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"strconv"

	"github.com/golang-migrate/migrate/v4"
	_ "github.com/golang-migrate/migrate/v4/database/mysql"
	_ "github.com/golang-migrate/migrate/v4/database/postgres"
	_ "github.com/golang-migrate/migrate/v4/database/sqlite3"
	"github.com/golang-migrate/migrate/v4/source/iofs"
	"github.com/spf13/cobra"
	"github.com/yylego/go-migrate/internal/utils"
	"github.com/yylego/go-migrate/migrationstate"
)

// NewRootCmd builds the go-migrate command with its status, inc and dec subcommands
// NewRootCmd 构建 go-migrate 命令，带 status、inc、dec 三个子命令
func NewRootCmd() *cobra.Command {
	root := &cobra.Command{
		Use:           "go-migrate",
		Short:         "Run SQL migrations",
		SilenceUsage:  true,
		SilenceErrors: true,
	}
	var scripts, databaseURL string
	var check bool
	root.PersistentFlags().StringVar(&scripts, "path", "scripts", "path to the SQL migration scripts")
	root.PersistentFlags().StringVar(&databaseURL, "database", "", "target database URL (required)")

	run := func(cmd *cobra.Command, _ []string) error {
		if databaseURL == "" {
			return errors.New("pass --database with the target database URL")
		}

		files, err := iofs.New(os.DirFS(scripts), ".")
		if err != nil {
			return fmt.Errorf("open migration scripts at %q: %w", scripts, err)
		}
		migration, err := migrate.NewWithSourceInstance("iofs", files, databaseURL)
		if err != nil {
			// A url.Error prints the complete URL, password included, so pass on just the cause inside it
			// url.Error 会把整条地址连同密码打印出来，所以只取里面的原因
			if parseFault, ok := errors.AsType[*url.Error](err); ok {
				err = fmt.Errorf("parse the --database URL: %w; percent-encode the password, such as %%25 in place of %%", parseFault.Err)
			}
			return errors.Join(err, files.Close())
		}

		switch cmd.Name() {
		case "inc":
			err = runMigration(cmd, migration, scripts, 1)
		case "dec":
			err = runMigration(cmd, migration, scripts, -1)
		case "status":
			err = showStatus(cmd.OutOrStdout(), migration, scripts, check)
		}
		sourceCause, databaseCause := migration.Close()
		return errors.Join(err, sourceCause, databaseCause)
	}

	statusCmd := &cobra.Command{
		Use:   "status",
		Short: "Show migration version and pending scripts",
		Args:  cobra.NoArgs,
		RunE:  run,
	}
	statusCmd.Flags().BoolVar(&check, "check", false, "exit with a non-zero code when the last migration did not finish, when the scripts do not match the database version, and when migrations are pending")

	root.AddCommand(
		statusCmd,
		&cobra.Command{
			Use:   "inc",
			Short: "Run the next migration",
			Args:  cobra.NoArgs,
			RunE:  run,
		},
		&cobra.Command{
			Use:   "dec",
			Short: "Revert one migration",
			Args:  cobra.NoArgs,
			RunE:  run,
		},
	)
	return root
}

func showStatus(out io.Writer, migration *migrate.Migrate, scripts string, check bool) error {
	status, err := migrationstate.GetStatus(nil, migration, scripts, nil)
	if err != nil {
		return err
	}
	version := "none"
	if status.HasMigrated {
		version = strconv.FormatUint(uint64(status.DatabaseVersion), 10)
	}
	if status.IsUnfinished {
		version += " (DIRTY)"
	}
	if status.IsScriptMissing {
		version += " (no script matches this version, check the scripts path)"
	}
	pending := fmt.Sprintf("%d %v", status.PendingCount, status.PendingVersions)
	if status.ScriptCount == 0 {
		pending = fmt.Sprintf("unknown, no scripts found at %q", scripts)
	}
	if _, err := fmt.Fprintf(out, "Database version: %s\nPending migrations: %s\n", version, pending); err != nil {
		return err
	}
	if check {
		return status.Check()
	}
	return nil
}

func runMigration(cmd *cobra.Command, migration *migrate.Migrate, scripts string, step int) error {
	ctx := cmd.Context()
	if err := ctx.Err(); err != nil {
		return err
	}
	entries, err := os.ReadDir(scripts)
	if err != nil {
		return fmt.Errorf("read migration scripts: %w", err)
	}
	if err := utils.CheckStep(migration, entries, step); err != nil {
		return err
	}
	stop := context.AfterFunc(ctx, func() { migration.GracefulStop <- true })
	defer stop()

	stepCause := migration.Steps(step)
	if ctxCause := ctx.Err(); ctxCause != nil {
		return errors.Join(stepCause, ctxCause)
	}
	return utils.ReportStep(cmd, migration, entries, stepCause)
}
