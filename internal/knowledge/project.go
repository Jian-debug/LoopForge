package knowledge

import (
	"context"
	"crypto/rand"
	"errors"
	"strings"

	"agentflow/internal/domain"
)

type projectStore interface {
	Project(string) (domain.Project, bool)
	ProjectKnowledge(string) (domain.ProjectKnowledge, error)
	PutProjectKnowledge(domain.ProjectKnowledge) error
}

// A project's WeKnora key is sealed separately from personal connectors.
// Keep the scope fixed even when callers supply their own document or KB IDs.
type ProjectInput struct {
	Endpoint string `json:"endpoint"`
	Token    string `json:"token"`
	SourceID string `json:"sourceId"`
	// Optional migration from an explicitly selected, user-owned single-KB key.
	ConnectorID string `json:"connectorId,omitempty"`
}

func projectSecretID(k domain.ProjectKnowledge) string {
	return "project/" + k.ProjectID + "/" + k.ID
}

func (s *Service) ConfigureProject(ctx context.Context, project string, actor int64, in ProjectInput, save bool) (domain.ProjectKnowledge, error) {
	var zero domain.ProjectKnowledge
	store, ok := s.store.(projectStore)
	if !ok {
		return zero, ErrConnectorNotFound
	}
	p, found := store.Project(project)
	if !found || p.ID != project || !p.CanManageKnowledge(actor) {
		return zero, errors.New("仅项目负责人或维护者可配置知识库")
	}
	f, ok := s.registry.Factory(domain.ConnectorTypeWeKnora)
	if !ok {
		return zero, ErrConnectorNotFound
	}
	if in.ConnectorID != "" {
		// Use the saved endpoint exclusively. Never forward a stored key to a
		// client-provided address, even when preflighting the binding.
		old, found := s.store.GetKnowledgeConnector(actor, in.ConnectorID)
		if !found || !old.Enabled || old.Type != domain.ConnectorTypeWeKnora || in.Token != "" || in.Endpoint != "" || in.SourceID == "" || len(old.Config.DefaultSources) != 1 || old.Config.DefaultSources[0] != in.SourceID {
			return zero, errors.New("请选择本人仅关联目标专库的 WeKnora 连接器")
		}
		secret, err := OpenSecret(actor, old.ID, old.SecretEnc)
		if err != nil {
			return zero, errors.New("原连接器密钥不可用")
		}
		in.Token = secret.Token
		in.Endpoint = old.Endpoint
	}
	endpoint, cfg, secret, err := f.ValidateAndNormalize(in.Endpoint, domain.KnowledgeConnectorConfig{}, domain.KnowledgeConnectorSecret{Token: in.Token}, false)
	if err != nil {
		return zero, err
	}
	conn, err := f.New(ConnectorSpec{ID: "project-check", Endpoint: endpoint, Type: domain.ConnectorTypeWeKnora, Config: cfg, Secret: secret})
	if err != nil {
		return zero, err
	}
	sources, err := conn.ListSources(ctx)
	if err != nil {
		return zero, errors.New("无法读取 WeKnora，请检查地址和项目检索密钥")
	}
	if len(sources) != 1 || sources[0].ID == "" || (in.SourceID != "" && sources[0].ID != strings.TrimSpace(in.SourceID)) {
		return zero, errors.New("请使用仅授权目标知识库的专用检索密钥")
	}
	k := domain.ProjectKnowledge{ID: "pkb-" + rand.Text(), ProjectID: project, Endpoint: endpoint, Name: sources[0].Name, SourceID: sources[0].ID, Enabled: true, UpdatedBy: actor, UpdatedAt: s.now().UTC()}
	if !save {
		return k, nil
	}
	k.SecretEnc, err = SealSecret(0, projectSecretID(k), secret)
	if err != nil {
		return zero, err
	}
	if p, found = store.Project(project); !found || !p.CanManageKnowledge(actor) {
		return zero, ErrConnectorNotFound
	}
	if err := store.PutProjectKnowledge(k); err != nil {
		return zero, errors.New("保存项目知识库失败")
	}
	return k, nil
}

// ProjectRef never trusts the project ID alone. The speaker or responsible
// user must be an explicit current member, even for an open project.
func (s *Service) ProjectRef(project string, actor int64) (domain.KnowledgeRef, bool) {
	k, ok := s.projectBinding(project, actor)
	if !ok {
		return domain.KnowledgeRef{}, false
	}
	return k.Reference(), true
}

func (s *Service) projectBinding(project string, actor int64) (domain.ProjectKnowledge, bool) {
	store, ok := s.store.(projectStore)
	if !ok || project == "" || actor <= 0 {
		return domain.ProjectKnowledge{}, false
	}
	k, err := store.ProjectKnowledge(project)
	if err != nil || !k.Enabled || k.ProjectID != project {
		return domain.ProjectKnowledge{}, false
	}
	p, found := store.Project(project)
	return k, found && p.ArchivedAt == nil && p.ID == project && p.HasMember(actor)
}

func (s *Service) projectForRef(actor int64, ref domain.KnowledgeRef) (domain.ProjectKnowledge, bool) {
	k, ok := s.projectBinding(ref.ProjectID, actor)
	return k, ok && k.ID == ref.ConnectorID && ref.Mode == "allowlist" && len(ref.Sources) == 1 && ref.Sources[0] == k.SourceID
}

func projectMeta(k domain.ProjectKnowledge) domain.KnowledgeConnector {
	return domain.KnowledgeConnector{ID: k.ID, Name: k.Name, Type: domain.ConnectorTypeWeKnora, Enabled: true, Endpoint: k.Endpoint, UpdatedAt: k.UpdatedAt, Config: domain.KnowledgeConnectorConfig{DefaultSources: []string{k.SourceID}}}
}

func (s *Service) ReferenceMeta(actor int64, ref domain.KnowledgeRef) (domain.KnowledgeConnector, bool) {
	if ref.ProjectID == "" {
		return s.GetConnector(actor, ref.ConnectorID)
	}
	k, ok := s.projectForRef(actor, ref)
	if !ok {
		return domain.KnowledgeConnector{}, false
	}
	return projectMeta(k), true
}

func (s *Service) resolveReference(actor int64, ref domain.KnowledgeRef) (domain.KnowledgeConnector, Connector, error) {
	if ref.ProjectID == "" {
		return s.ResolveEnabledConnector(actor, ref.ConnectorID)
	}
	k, ok := s.projectForRef(actor, ref)
	if !ok {
		return domain.KnowledgeConnector{}, nil, ErrConnectorNotFound
	}
	secret, err := OpenSecret(0, projectSecretID(k), k.SecretEnc)
	if err != nil {
		return domain.KnowledgeConnector{}, nil, err
	}
	meta := projectMeta(k)
	f, ok := s.registry.Factory(meta.Type)
	if !ok {
		return domain.KnowledgeConnector{}, nil, ErrConnectorNotFound
	}
	conn, err := f.New(ConnectorSpec{ID: meta.ID, Name: meta.Name, Type: meta.Type, Endpoint: meta.Endpoint, Config: meta.Config, Secret: secret, UpdatedAt: meta.UpdatedAt})
	return meta, conn, err
}

// AttachProject keeps explicitly selected personal sources, but removes the
// legacy single-KB binding when it points to this same WeKnora source.
func (s *Service) AttachProject(actor int64, ref domain.KnowledgeRef, personal []domain.KnowledgeRef) []domain.KnowledgeRef {
	k, ok := s.projectForRef(actor, ref)
	if !ok {
		return nil
	}
	out := []domain.KnowledgeRef{ref}
	for _, r := range personal {
		if r.ProjectID != "" || r.ConnectorID == ref.ConnectorID {
			continue
		}
		if r.Mode == "allowlist" && len(r.Sources) == 1 && r.Sources[0] == k.SourceID {
			if c, found := s.GetConnector(actor, r.ConnectorID); found && c.Type == domain.ConnectorTypeWeKnora && sameConnectorEndpoint(c.Endpoint, k.Endpoint) {
				continue
			}
		}
		out = append(out, r)
	}
	return out
}
