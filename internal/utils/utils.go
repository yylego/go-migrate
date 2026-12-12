// Package utils handles the results of golang-migrate commands
//
// utils: 处理 golang-migrate 命令的执行结果
package utils

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strconv"
	"strings"

	"github.com/golang-migrate/migrate/v4"
	"github.com/golang-migrate/migrate/v4/source"
	"github.com/spf13/cobra"
	"github.com/yylego/zaplog"
)

// CheckStep rejects a step with no script, since golang-migrate would change the version and leave the tables unchanged
// CheckStep 拒绝缺少脚本的迁移：golang-migrate 遇到这种情况会改版本号，表却没有动
func CheckStep(migration *migrate.Migrate, entries []fs.DirEntry, step int) error {
	version, unfinished, err := migration.Version()
	hasVersion := !errors.Is(err, migrate.ErrNilVersion)
	if err != nil && hasVersion {
		return err
	}
	if unfinished {
		// golang-migrate refuses to move in this state, and ReportStep explains what to do
		// 这种状态下 golang-migrate 不会往下走，该怎么处理由 ReportStep 说明
		return nil
	}
	scripts := source.NewMigrations()
	for _, file := range entries {
		if file.IsDir() {
			continue
		}
		script, err := source.DefaultParse(file.Name())
		if err != nil {
			continue
		}
		scripts.Append(script)
	}

	if step < 0 {
		if !hasVersion {
			return nil
		}
		if _, ok := scripts.Down(version); !ok {
			return fmt.Errorf("missing down script at version %d", version)
		}
		return nil
	}

	next, ok := scripts.First()
	if !ok {
		return errors.New("no migration scripts found, check the scripts path")
	}
	if hasVersion {
		// golang-migrate gives os.ErrNotExist both when the scripts of the current version are gone and when no step is left
		// Find the first case here, so it is not taken as "no step available"
		// 当前版本的脚本缺失、往上已经没有脚本，golang-migrate 都返回 os.ErrNotExist
		// 前一种在这里先查出来，免得被当成"没有下一步"
		_, hasUp := scripts.Up(version)
		_, hasDown := scripts.Down(version)
		if !hasUp && !hasDown {
			return fmt.Errorf("no script matches database version %d, check the scripts path", version)
		}
		if next, ok = scripts.Next(version); !ok {
			return nil
		}
	}
	if _, ok := scripts.Up(next); !ok {
		return fmt.Errorf("missing up script at version %d", next)
	}
	return nil
}

// ReportStep logs the result of one migration step and the remaining script counts.
// ReportStep 打日志说明单步迁移的结果，以及两个方向剩余的脚本数量。
func ReportStep(cmd *cobra.Command, migration *migrate.Migrate, entries []fs.DirEntry, stepCause error) error {
	prefix := strings.ToUpper(cmd.Name())
	if stepCause != nil {
		if errors.Is(stepCause, os.ErrNotExist) || errors.Is(stepCause, migrate.ErrNoChange) {
			zaplog.SUG.Infof("%s: no step available in this direction.", prefix)
			return nil
		}
		// golang-migrate says "Fix and force version" here, but no force command exists in this project, so the message states what to do
		// The recorded version is the one the step was heading to, and -1 stands for "no script applied"
		// golang-migrate 在这里只说 "Fix and force version"，而这里没有 force 命令，所以把该怎么做写清楚
		// 记录里的版本是那一步要去的版本，-1 表示一个脚本都没有执行
		if unfinished, ok := errors.AsType[migrate.ErrDirty](stepCause); ok {
			target := "none"
			if unfinished.Version >= 0 {
				target = strconv.Itoa(unfinished.Version)
			}
			return fmt.Errorf("%s: not started, since the last step (heading to version %s) did not finish: check which of its statements took effect, finish the step in the database (undoing it works too), then record the resulting version with dirty = false in the migration records table (schema_migrations unless renamed)", prefix, target)
		}
		return fmt.Errorf("%s: this step failed, run status to see where the database stands: %w", prefix, stepCause)
	}

	version, _, err := migration.Version()
	hasVersion := !errors.Is(err, migrate.ErrNilVersion)
	if err != nil && hasVersion {
		return fmt.Errorf("%s: migrated one step, then reading the resulting version failed: %w", prefix, err)
	}
	versionText := "none"
	if hasVersion {
		versionText = strconv.FormatUint(uint64(version), 10)
	}
	forward, rollback := countSteps(entries, version, hasVersion)
	// The closing "Good luck with the next step." is deliberate. Without it the output just states the facts and reads thin;
	// with it the output carries a good wish, and it reminds the person who reads it that a next step is waiting.
	// 结尾的 "Good luck with the next step." 是有意加的：没有这句时，输出只陈述事实，显得单薄；
	// 加上它，输出多了一句美好的祝愿，也提醒读到这一行的人，后面还有下一步要做
	zaplog.SUG.Infof("%s: Migrated one step. Database version: %s. Forward scripts left: %d. Rollback scripts left: %d. Good luck with the next step.", prefix, versionText, forward, rollback)
	return nil
}

func countSteps(entries []fs.DirEntry, version uint, hasVersion bool) (forward, rollback int) {
	for _, file := range entries {
		if file.IsDir() {
			continue
		}
		script, err := source.DefaultParse(file.Name())
		if err != nil {
			continue
		}
		switch {
		case script.Direction == source.Up && (!hasVersion || script.Version > version):
			forward++
		case script.Direction == source.Down && hasVersion && script.Version <= version:
			rollback++
		}
	}
	return forward, rollback
}
