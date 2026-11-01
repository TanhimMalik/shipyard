//go:build integration

package deployments

import (
	"errors"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/stdlib"
	"shipyard/apps/api/migrations"
)

func TestEventMigrationLabelsExistingStateAndProtectsHistory(t *testing.T) {
	pool, config := newDeploymentStoreTestDatabase(t)
	db := stdlib.OpenDB(*config.ConnConfig.Copy())
	t.Cleanup(func() { _ = db.Close() })
	provider, err := migrations.NewProvider(db)
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	if _, err := provider.DownTo(ctx, 7); err != nil {
		t.Fatalf("empty event schema cannot downgrade: %v", err)
	}
	project := createDeploymentTestProject(t, ctx, pool, "pre-events")
	store := NewStore(pool)
	before, err := store.Create(ctx, project.ID)
	if err != nil {
		t.Fatal(err)
	}
	if results, err := provider.UpTo(ctx, 8); err != nil || len(results) != 1 {
		t.Fatalf("event upgrade count=%d error=%v", len(results), err)
	}
	events, err := store.ListEvents(ctx, before.ID, 0, 100)
	if err != nil || len(events) != 1 || events[0].Kind != "STATE_SNAPSHOT" || string(events[0].Metadata) != `{"status": "QUEUED"}` {
		t.Fatalf("event migration invented historical progress: %+v %v", events, err)
	}
	after, err := store.Get(ctx, before.ID)
	if err != nil {
		t.Fatal(err)
	}
	assertDeploymentEqual(t, after, before)
	if results, err := provider.UpTo(ctx, 8); err != nil || len(results) != 0 {
		t.Fatalf("event rerun count=%d error=%v", len(results), err)
	}
	if _, err := provider.DownTo(ctx, 7); err == nil {
		t.Fatal("downgrade discarded event history")
	} else {
		var pgError *pgconn.PgError
		if !errors.As(err, &pgError) || pgError.Code != "55000" {
			t.Fatalf("wrong refused downgrade error: %v", err)
		}
	}
	if version, err := provider.GetDBVersion(ctx); err != nil || version != 8 {
		t.Fatalf("refused downgrade changed version: %d %v", version, err)
	}
	for _, metadata := range []string{`[]`, `null`, `{"large":"` + strings.Repeat("x", 4096) + `"}`} {
		if _, err := pool.Exec(ctx, `INSERT INTO deployment_events (deployment_id,kind,message,metadata)
			VALUES ($1,'TEST_METADATA','Invalid metadata.',$2::jsonb)`, before.ID, metadata); err == nil {
			t.Fatalf("event schema accepted invalid metadata: %s", metadata[:min(len(metadata), 30)])
		} else {
			var pgError *pgconn.PgError
			if !errors.As(err, &pgError) || pgError.Code != "23514" {
				t.Fatalf("wrong metadata constraint error: %v", err)
			}
		}
	}
}
