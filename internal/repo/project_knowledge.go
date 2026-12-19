package repo

import (
	"errors"

	"agentflow/internal/domain"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func (r *KnowledgeRepo) ProjectKnowledge(project string) (domain.ProjectKnowledge, error) {
	var k domain.ProjectKnowledge
	err := r.DB.Where("project_id = ?", project).Take(&k).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return domain.ProjectKnowledge{}, nil
	}
	return k, err
}

func (r *KnowledgeRepo) PutProjectKnowledge(k domain.ProjectKnowledge) error {
	return r.DB.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "project_id"}}, UpdateAll: true}).Create(&k).Error
}

func (r *KnowledgeRepo) DisableProjectKnowledge(project string, actor int64) error {
	return r.DB.Model(&domain.ProjectKnowledge{}).Where("project_id = ?", project).Updates(map[string]any{"enabled": false, "updated_by": actor, "secret_enc": ""}).Error
}
