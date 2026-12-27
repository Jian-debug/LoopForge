package repo

import (
	"testing"

	"agentflow/internal/domain"
)

func TestAutoSyncBefore057(t *testing.T) {
	s, err := OpenTest()
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	for _, id := range []string{"old", "off"} {
		if err := s.PutProject(domain.Project{ID: id, Name: id, OwnerID: 10}); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.DB.Model(&projectRow{}).Where("id = ?", "old").Update("payload", []byte(`{"id":"old","name":"old"}`)).Error; err != nil {
		t.Fatal(err)
	}
	if err := s.DB.Model(&syncConfigRow{}).Where("id = ?", mysqlSyncConfigID).Update("payload", []byte(`{"autoSyncEnabled":true,"playbookSeedRev":7}`)).Error; err != nil {
		t.Fatal(err)
	}
	if err := s.PutSyncConfig(domain.SyncConfig{LastSyncStatus: "success"}); err != nil {
		t.Fatal(err)
	}
	raw, _ := payloadOne[map[string]any](s.DB, "sync_config", mysqlSyncConfigID)
	if raw["autoSyncEnabled"] != true || raw["playbookSeedRev"] != float64(7) {
		t.Errorf("lost legacy settings: %v", raw)
	}
	enabled := map[string]bool{}
	for _, p := range s.Projects() {
		enabled[p.ID] = p.AutoSyncEnabled
	}
	p, ok := s.Project("old")
	if !ok || !p.AutoSyncEnabled || !enabled["old"] || enabled["off"] {
		t.Fatalf("unexpected settings: %v", enabled)
	}
	p.AutoSyncEnabled = false
	if err := s.PutProject(p); err != nil {
		t.Fatal(err)
	}
	if p, _ := s.Project("old"); p.AutoSyncEnabled {
		t.Fatal("explicit opt-out lost")
	}
}
