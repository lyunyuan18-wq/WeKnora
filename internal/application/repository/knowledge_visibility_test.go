package repository

import (
	"context"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestKnowledgeVisibilityScopeIsCreateOnly(t *testing.T) {
	conn, _, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close() })
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: conn}), &gorm.Config{
		DisableAutomaticPing:   true,
		DryRun:                 true,
		SkipDefaultTransaction: true,
	})
	require.NoError(t, err)

	var insertSQL, updateSQL string
	require.NoError(t, db.Callback().Create().After("gorm:create").Register("test_capture_insert", func(tx *gorm.DB) {
		insertSQL = tx.Statement.SQL.String()
	}))
	require.NoError(t, db.Callback().Update().After("gorm:update").Register("test_capture_update", func(tx *gorm.DB) {
		updateSQL = tx.Statement.SQL.String()
	}))

	ctx := context.Background()
	repo := NewKnowledgeRepository(db)
	scope := types.KnowledgeVisibilitySales
	doc := &types.Knowledge{
		ID: "doc", TenantID: 42, KnowledgeBaseID: "pilot-kb", Title: "Sample", VisibilityScope: &scope,
	}
	require.NoError(t, repo.CreateKnowledge(ctx, doc))
	require.Contains(t, insertSQL, `"visibility_scope"`)

	newScope := types.KnowledgeVisibilityGeneral
	doc.Title = "Edited sample"
	doc.CustomMetadata = types.JSON(`{"visibility_scope": "general"}`)
	doc.VisibilityScope = &newScope
	require.NoError(t, repo.UpdateKnowledge(ctx, doc))
	require.Contains(t, updateSQL, `"custom_metadata"`)
	require.NotContains(t, updateSQL, `"visibility_scope"`)

	updateSQL = ""
	require.NoError(t, repo.UpdateKnowledgeColumns(ctx, doc.ID, map[string]interface{}{
		"parse_status":     types.ParseStatusPending,
		"visibility_scope": newScope,
	}))
	require.Contains(t, updateSQL, `"parse_status"`)
	require.NotContains(t, updateSQL, `"visibility_scope"`)
}
