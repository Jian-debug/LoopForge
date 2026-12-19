package httpapi

import (
	"context"
	"encoding/json"
	"net/http"

	"agentflow/internal/domain"
	"agentflow/internal/knowledge"
	"github.com/gin-gonic/gin"
)

func (h *knowledgeHandlers) projectKnowledge(c *gin.Context) {
	uid, ok := h.ownerUserID(c)
	if !ok {
		return
	}
	p, found := h.repo.Project(c.Param("id"))
	if !found || p.ArchivedAt != nil || !p.HasMember(uid) {
		c.JSON(403, gin.H{"error": "需要项目成员权限"})
		return
	}
	manage := p.CanManageKnowledge(uid)
	if c.Request.Method == http.MethodGet {
		k, err := h.repo.ProjectKnowledge(p.ID)
		if err != nil {
			c.JSON(500, gin.H{"error": "项目知识库读取失败"})
			return
		}
		c.JSON(200, gin.H{"knowledge": k, "canManage": manage})
		return
	}
	if !manage {
		c.JSON(403, gin.H{"error": "仅项目负责人或维护者可管理知识库"})
		return
	}
	var body struct {
		knowledge.ProjectInput
		Disable bool `json:"disable"`
	}
	if c.ShouldBindJSON(&body) != nil {
		c.JSON(400, gin.H{"error": "配置格式错误"})
		return
	}
	if body.Disable && c.Request.Method == http.MethodPut {
		if err := h.repo.DisableProjectKnowledge(p.ID, uid); err != nil {
			c.JSON(500, gin.H{"error": "停用失败"})
			return
		}
		c.JSON(200, gin.H{"enabled": false})
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), knowledge.CallTimeout)
	defer cancel()
	k, err := h.service().ConfigureProject(ctx, p.ID, uid, body.ProjectInput, c.Request.Method == http.MethodPut)
	if err != nil {
		c.JSON(400, gin.H{"error": err.Error()})
		return
	}
	c.JSON(200, k)
}

func (h *knowledgeHandlers) projectQuery(c *gin.Context) {
	uid, ok := h.ownerUserID(c)
	if !ok {
		return
	}
	ref, ok := h.service().ProjectRef(c.Param("id"), uid)
	if !ok {
		c.JSON(403, gin.H{"error": "项目知识库未启用或无访问权限"})
		return
	}
	var body struct {
		Tool      string         `json:"tool"`
		Arguments map[string]any `json:"arguments"`
	}
	if c.ShouldBindJSON(&body) != nil {
		c.JSON(400, gin.H{"error": "查询格式错误"})
		return
	}
	switch body.Tool {
	case knowledge.WeKnoraToolSearchKnowledge, knowledge.WeKnoraToolListDocuments, knowledge.WeKnoraToolReadDocument, knowledge.WeKnoraToolListKnowledgeBases:
	default:
		c.JSON(400, gin.H{"error": "仅支持知识库只读查询"})
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), knowledge.CallTimeout)
	defer cancel()
	ctx = knowledge.WithUsageCaller(ctx, domain.KnowledgeUsageCaller{ProjectID: ref.ProjectID})
	read, text, err := h.executor().ExecuteReferenceTool(ctx, uid, ref, body.Tool, body.Arguments, domain.KnowledgeCallOriginProjectQuery)
	if err != nil {
		c.JSON(400, gin.H{"error": "项目资料读取失败，请检查查询范围和连接状态"})
		return
	}
	if !json.Valid([]byte(text)) {
		c.JSON(502, gin.H{"error": "项目资料返回格式异常"})
		return
	}
	c.JSON(200, gin.H{"read": read, "data": json.RawMessage(text)})
}
