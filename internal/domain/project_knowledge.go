package domain

import "time"

// ProjectKnowledge owns a single WeKnora scope. A replacement always gets a
// fresh ID, so a previously issued runner token cannot follow a scope change.
type ProjectKnowledge struct {
	ProjectID string    `json:"projectId" gorm:"primaryKey;size:191"`
	ID        string    `json:"id" gorm:"size:64;not null"`
	Name      string    `json:"name" gorm:"size:255;not null"`
	SourceID  string    `json:"sourceId" gorm:"size:191;not null"`
	Endpoint  string    `json:"-" gorm:"type:text;not null"`
	SecretEnc string    `json:"-" gorm:"type:text;not null"`
	Enabled   bool      `json:"enabled" gorm:"not null"`
	UpdatedBy int64     `json:"updatedBy"`
	UpdatedAt time.Time `json:"updatedAt"`
}

func (ProjectKnowledge) TableName() string { return "project_knowledge" }

func (k ProjectKnowledge) Reference() KnowledgeRef {
	return KnowledgeRef{ProjectID: k.ProjectID, ConnectorID: k.ID, Mode: "allowlist", Sources: []string{k.SourceID}}
}

func (p Project) CanManageKnowledge(actor int64) bool {
	return actor > 0 && p.ArchivedAt == nil && (actor == p.OwnerID || ProjectMemberRole(p, actor) == ProjectRoleMaintainer)
}
