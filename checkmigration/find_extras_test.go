package checkmigration_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yylego/go-migrate/checkmigration"
)

type extraArticle struct {
	ID    uint   `gorm:"primaryKey"`
	Title string `gorm:"index:idx_extra_articles_title"`
	Slug  string `gorm:"unique"`
}

func (*extraArticle) TableName() string { return "extra_articles" }

// extraArticleRank is a second model on the same table, it knows one more column
// extraArticleRank 是同一张表的另一个模型，多认识一列
type extraArticleRank struct {
	ID   uint `gorm:"primaryKey"`
	Rank int
}

func (*extraArticleRank) TableName() string { return "extra_articles" }

// TestFailedReads reads on a canceled context, both directions give the error instead of "nothing found"
// TestFailedReads 用已取消的 context 读库，两个方向都返回错误，不当成什么都没查到
func TestFailedReads(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	db := caseDB.WithContext(ctx)

	extras, err := checkmigration.FindExtras(db, []any{&extraArticle{}})
	require.ErrorIs(t, err, context.Canceled)
	require.Nil(t, extras)

	sqls, err := checkmigration.CheckMigrate(db, []any{&extraArticle{}})
	require.ErrorIs(t, err, context.Canceled)
	require.Nil(t, sqls)
}

func TestFindExtras(t *testing.T) {
	db := caseDB
	t.Cleanup(func() {
		require.NoError(t, db.Migrator().DropTable(&extraArticle{}))
	})

	// The table does not exist yet, that is up to the forward check
	// 表还没有建出来，这种情况归正向检查管
	extras, err := checkmigration.FindExtras(db, []any{&extraArticle{}})
	require.NoError(t, err)
	require.Empty(t, extras)

	require.NoError(t, db.AutoMigrate(&extraArticle{}))
	extras, err = checkmigration.FindExtras(db, []any{&extraArticle{}})
	require.NoError(t, err)
	require.Empty(t, extras)

	require.NoError(t, db.Exec("ALTER TABLE extra_articles ADD COLUMN rank INTEGER").Error)
	require.NoError(t, db.Exec("CREATE INDEX idx_extra_articles_rank ON extra_articles (rank)").Error)
	extras, err = checkmigration.FindExtras(db, []any{&extraArticle{}})
	require.NoError(t, err)
	require.Equal(t, []*checkmigration.Extra{
		{
			Table: "extra_articles",
			Kind:  checkmigration.ExtraColumn,
			Name:  "rank",
		},
		{
			Table: "extra_articles",
			Kind:  checkmigration.ExtraIndex,
			Name:  "idx_extra_articles_rank",
		},
	}, extras)
	require.Equal(t, "extra_articles: column rank", extras[0].String())

	extras, err = checkmigration.FindExtras(db, []any{&extraArticle{}, &extraArticleRank{}})
	require.NoError(t, err)
	require.Len(t, extras, 1)
	require.Equal(t, "extra_articles: index idx_extra_articles_rank", extras[0].String())
}
