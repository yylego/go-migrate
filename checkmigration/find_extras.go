package checkmigration

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"gorm.io/gorm"
)

// ExtraKind tells what an Extra is
// ExtraKind 说明 Extra 是哪一种
type ExtraKind string

const (
	ExtraColumn     ExtraKind = "column"
	ExtraIndex      ExtraKind = "index"
	ExtraConstraint ExtraKind = "constraint"
)

// Extra is one thing that a table in the database has and the models do not
// Extra 是数据库的表里有、模型里没有的一样东西
type Extra struct {
	Table string
	Kind  ExtraKind
	Name  string
}

// String gives the text that status prints, such as "users: column age"
// String 返回 status 打印的文字，如 "users: column age"
func (e *Extra) String() string {
	return fmt.Sprintf("%s: %s %s", e.Table, e.Kind, e.Name)
}

// knownNames holds the names that the models declare on one table
// knownNames 保存模型在一张表上声明的各种名字
type knownNames struct {
	columns     map[string]bool
	indexes     map[string]bool
	constraints map[string]bool
	uniques     map[string]bool // Columns with the unique tag // 带 unique 标签的列
}

// foundIndex is one index in the database, the PRIMARY one left out
// foundIndex 是数据库里的一个索引，不含主键
type foundIndex struct {
	IndexName    string
	UniqueColumn string // Set when it makes one single column unique // 只让单独一列唯一时，是那一列的名字
}

// FindExtras lists the columns, indexes and constraints that the database has and the models do not
// AutoMigrate finds what the models need and the database lacks, this one covers the opposite direction
// It just reads, and it leaves the decision to the person: hand-written scripts often add a CHECK that the models do not mention
// Tables outside the given models are skipped. On SQLite, CHECK, FOREIGN KEY and UNIQUE constraints are skipped, since it keeps them in the CREATE TABLE text
// Models that share one table count as one, so a struct with some of the columns does not turn the rest into extras
//
// FindExtras 列出数据库里有、模型里没有的列、索引、约束
// AutoMigrate 找的是模型需要、数据库缺少的，这里找的是反过来的
// 只读取，不处理，留给人判断：手写脚本常会加上模型里没提到的 CHECK
// 没有对应模型的表不看。SQLite 的 CHECK、外键、UNIQUE 约束也不看，它们只写在建表语句的文字里
// 几个模型共用一张表时合起来算，只带部分列的模型不会让其余的列变成多出来的
func FindExtras(db *gorm.DB, objects []any) ([]*Extra, error) {
	session, capture, err := newProbeSession(db, &gorm.Session{
		NewDB: true,
	})
	if err != nil {
		return nil, fmt.Errorf("find extras: %w", err)
	}
	// The reads need a session that executes, also when the supplied one is in DryRun mode
	// 读取要真的执行，传入的会话处在 DryRun 模式时也一样
	session.DryRun = false

	tables, err := collectKnownNames(session, objects)
	if err != nil {
		return nil, fmt.Errorf("find extras: %w", err)
	}
	var extras []*Extra
	for _, table := range slices.Sorted(maps.Keys(tables)) {
		results, err := findTableExtras(session, table, tables[table])
		if err != nil {
			return nil, fmt.Errorf("find extras of table %s: %w", table, err)
		}
		// HasTable gives false when its read fails, that must not pass as a missing table
		// HasTable 读取失败时也返回 false，不能当成没有这张表
		if capture.probeFault != nil {
			return nil, fmt.Errorf("find extras of table %s: %w", table, capture.probeFault)
		}
		extras = append(extras, results...)
	}
	return extras, nil
}

// collectKnownNames gathers the names in the models, keyed on the table
// collectKnownNames 收集模型里的名字，按表归类
func collectKnownNames(db *gorm.DB, objects []any) (map[string]*knownNames, error) {
	tables := make(map[string]*knownNames)
	foreignKeys := make(map[string][]string)
	for _, object := range objects {
		stmt := &gorm.Statement{
			DB: db,
		}
		if err := stmt.Parse(object); err != nil {
			return nil, fmt.Errorf("parse model %T: %w", object, err)
		}
		known, exist := tables[stmt.Schema.Table]
		if !exist {
			known = &knownNames{
				columns:     make(map[string]bool),
				indexes:     make(map[string]bool),
				constraints: make(map[string]bool),
				uniques:     make(map[string]bool),
			}
			tables[stmt.Schema.Table] = known
		}
		for name, field := range stmt.Schema.FieldsByDBName {
			known.columns[name] = true
			if field.Unique {
				known.uniques[name] = true
			}
		}
		for _, index := range stmt.Schema.ParseIndexes() {
			known.indexes[index.Name] = true
		}
		for name := range stmt.Schema.ParseUniqueConstraints() {
			known.indexes[name] = true
		}
		for name := range stmt.Schema.ParseCheckConstraints() {
			known.constraints[name] = true
		}
		// The constraint of a one-to-many relationship sits on the table at the opposite end
		// 一对多关系的外键在对方那张表上
		for _, relationship := range stmt.Schema.Relationships.Relations {
			if constraint := relationship.ParseConstraint(); constraint != nil {
				foreignKeys[constraint.Schema.Table] = append(foreignKeys[constraint.Schema.Table], constraint.Name)
			}
		}
	}
	for table, names := range foreignKeys {
		if known, exist := tables[table]; exist {
			for _, name := range names {
				known.constraints[name] = true
			}
		}
	}
	return tables, nil
}

func findTableExtras(db *gorm.DB, table string, known *knownNames) ([]*Extra, error) {
	if !db.Migrator().HasTable(table) {
		// The forward check reports the missing table
		// 缺少整张表由正向检查报告
		return nil, nil
	}
	var extras []*Extra
	columnTypes, err := db.Migrator().ColumnTypes(table)
	if err != nil {
		return nil, err
	}
	for _, columnType := range columnTypes {
		if !known.columns[columnType.Name()] {
			extras = append(extras, &Extra{
				Table: table,
				Kind:  ExtraColumn,
				Name:  columnType.Name(),
			})
		}
	}
	indexes, constraints, err := readIndexesAndConstraints(db, table)
	if err != nil {
		return nil, err
	}
	for _, index := range indexes {
		// MySQL backs a FOREIGN KEY constraint with an index of the same name, that one is reported as the constraint
		// MySQL 会给外键配一个同名索引，这种只按约束报告
		if known.indexes[index.IndexName] || known.uniques[index.UniqueColumn] || slices.Contains(constraints, index.IndexName) {
			continue
		}
		extras = append(extras, &Extra{
			Table: table,
			Kind:  ExtraIndex,
			Name:  index.IndexName,
		})
	}
	for _, name := range constraints {
		if !known.constraints[name] {
			extras = append(extras, &Extra{
				Table: table,
				Kind:  ExtraConstraint,
				Name:  name,
			})
		}
	}
	return extras, nil
}

// readIndexesAndConstraints reads the system tables. GetIndexes of the GORM drivers does not fit here:
// the PostgreSQL one leaves out indexes that back a constraint and those on expressions, the SQLite one prints its SQL each time
//
// readIndexesAndConstraints 直接读系统表。这里不用 GORM 驱动的 GetIndexes：
// PostgreSQL 的漏掉约束自带的索引和表达式索引，SQLite 的每次都会打印 SQL
func readIndexesAndConstraints(db *gorm.DB, table string) ([]*foundIndex, []string, error) {
	namespace, tableName, qualified := strings.Cut(table, ".")
	if !qualified {
		namespace, tableName = "", table
	}
	var indexes []*foundIndex
	var constraints []string
	var indexSQL, constraintSQL string
	switch name := db.Name(); name {
	case "postgres":
		indexSQL = `SELECT ci.relname AS index_name,
	CASE WHEN i.indisunique AND i.indnkeyatts = 1 AND i.indpred IS NULL THEN COALESCE(a.attname, '') ELSE '' END AS unique_column
FROM pg_index i
	JOIN pg_class ct ON ct.oid = i.indrelid
	JOIN pg_namespace n ON n.oid = ct.relnamespace
	JOIN pg_class ci ON ci.oid = i.indexrelid
	LEFT JOIN pg_attribute a ON a.attrelid = ct.oid AND a.attnum = i.indkey[0]
WHERE NOT i.indisprimary AND n.nspname = COALESCE(NULLIF(?, ''), CURRENT_SCHEMA()) AND ct.relname = ?
ORDER BY ci.relname`
		constraintSQL = `SELECT con.conname
FROM pg_constraint con
	JOIN pg_class ct ON ct.oid = con.conrelid
	JOIN pg_namespace n ON n.oid = ct.relnamespace
WHERE con.contype IN ('c', 'f') AND n.nspname = COALESCE(NULLIF(?, ''), CURRENT_SCHEMA()) AND ct.relname = ?
ORDER BY con.conname`
	case "mysql":
		indexSQL = `SELECT INDEX_NAME AS index_name,
	CASE WHEN MAX(NON_UNIQUE) = 0 AND COUNT(*) = 1 THEN COALESCE(MAX(COLUMN_NAME), '') ELSE '' END AS unique_column
FROM information_schema.STATISTICS
WHERE INDEX_NAME <> 'PRIMARY' AND TABLE_SCHEMA = COALESCE(NULLIF(?, ''), DATABASE()) AND TABLE_NAME = ?
GROUP BY INDEX_NAME
ORDER BY INDEX_NAME`
		constraintSQL = `SELECT CONSTRAINT_NAME
FROM information_schema.TABLE_CONSTRAINTS
WHERE CONSTRAINT_TYPE IN ('CHECK', 'FOREIGN KEY') AND TABLE_SCHEMA = COALESCE(NULLIF(?, ''), DATABASE()) AND TABLE_NAME = ?
ORDER BY CONSTRAINT_NAME`
	case "sqlite":
		// Origin c means CREATE INDEX made it, the others come from PRIMARY and UNIQUE in the CREATE TABLE text
		// origin 为 c 的由 CREATE INDEX 建出，其余来自建表语句里的主键和 UNIQUE
		if err := db.Raw("SELECT name AS index_name FROM pragma_index_list(?) WHERE origin = 'c' ORDER BY name", table).Scan(&indexes).Error; err != nil {
			return nil, nil, err
		}
		return indexes, nil, nil
	default:
		return nil, nil, fmt.Errorf("database %q is not supported, FindExtras takes postgres, mysql and sqlite", name)
	}
	if err := db.Raw(indexSQL, namespace, tableName).Scan(&indexes).Error; err != nil {
		return nil, nil, err
	}
	if err := db.Raw(constraintSQL, namespace, tableName).Scan(&constraints).Error; err != nil {
		return nil, nil, err
	}
	return indexes, constraints, nil
}
