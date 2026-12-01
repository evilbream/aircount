package pg

import (
	"poltergeist/internal/config"
	"poltergeist/internal/system"
	"testing"
)

func TestClient(t *testing.T) {
	system.LoadLocalEnv()
	cfg := config.LoadPostgres()
	pool, err := Open(t.Context(), cfg.DSN)
	if err != nil {
		t.Errorf("failed to load")
	}

	if pool == nil {
		t.Errorf("failed")
	}
}
