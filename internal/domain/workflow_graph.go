package domain

import (
	"fmt"
	"strings"
)

// ValidateWorkflowDAG checks node identities and dependency edges. Failure
// routes are separate from the execution graph and may return to an ancestor.
func ValidateWorkflowDAG(wf WorkflowDefinition) error {
	indegree := make(map[string]int, len(wf.Nodes))
	for _, node := range wf.Nodes {
		if node.ID == "" {
			return fmt.Errorf("node id is required")
		}
		if _, exists := indegree[node.ID]; exists {
			return fmt.Errorf("duplicate node %s", node.ID)
		}
		if node.CodeupMergeTarget != "" {
			if err := validateCodeupMerge(wf, node); err != nil {
				return err
			}
		}
		indegree[node.ID] = 0
	}

	outgoing := make(map[string][]string)
	for _, edge := range wf.Edges {
		_, hasSource := indegree[edge.Source]
		_, hasTarget := indegree[edge.Target]
		if !hasSource || !hasTarget {
			return fmt.Errorf("edge references missing node")
		}
		indegree[edge.Target]++
		outgoing[edge.Source] = append(outgoing[edge.Source], edge.Target)
	}

	queue := make([]string, 0, len(wf.Nodes))
	for id, count := range indegree {
		if count == 0 {
			queue = append(queue, id)
		}
	}
	for i := 0; i < len(queue); i++ {
		for _, target := range outgoing[queue[i]] {
			indegree[target]--
			if indegree[target] == 0 {
				queue = append(queue, target)
			}
		}
	}
	if len(queue) != len(wf.Nodes) {
		return fmt.Errorf("workflow must be a DAG; use rejectTo for controlled rework")
	}
	return nil
}

func validateCodeupMerge(wf WorkflowDefinition, merge WorkflowNode) error {
	if !merge.CodeupTrustProtection {
		return fmt.Errorf("云效不支持指定双端 SHA，请明确确认合并期间信任管理员保持分支保护，否则仅启用审查")
	}
	if merge.Type != "script" || merge.RunOnWorkspaceRebuild || !ValidNewWorkBranchName(merge.CodeupMergeTarget) || wf.ProjectID == "" || wf.Generic {
		return fmt.Errorf("Codeup 自动合并需要项目内的终点脚本和有效目标分支，不能用于工作区重建")
	}
	roles := map[string]string{"intake": "script", "verify": "agent", "quick": "script"}
	outgoing := map[string]bool{}
	for _, edge := range wf.Edges {
		if edge.When != "success" || edge.Condition != nil {
			return fmt.Errorf("Codeup 自动合并不支持可跳过的依赖")
		}
		outgoing[edge.Source] = true
	}
	for _, n := range wf.Nodes {
		if n.ID != merge.ID && !outgoing[n.ID] || n.JoinRule != "" && n.JoinRule != "all_success" {
			return fmt.Errorf("Codeup 自动合并要求所有步骤成功并汇入唯一终点")
		}
		if n.ID == "quick" && (strings.TrimSpace(n.CodeupQuickCheck) == "" || n.ExecutionScope != "repositories" || n.ScriptLanguage != "shell" || n.RunOnWorkspaceRebuild) {
			return fmt.Errorf("请为 quick 逐仓库 Shell 脚本配置项目测试命令")
		}
		if n.Type == roles[n.ID] && n.Type != "" {
			delete(roles, n.ID)
		}
	}
	required := map[[2]string]bool{{"intake", "verify"}: true, {"intake", "quick"}: true, {"verify", merge.ID}: true, {"quick", merge.ID}: true}
	for _, edge := range wf.Edges {
		if edge.Source == merge.ID {
			return fmt.Errorf("Codeup 自动合并只能用于终点脚本")
		}
		delete(required, [2]string{edge.Source, edge.Target})
	}
	if len(roles) > 0 || len(required) > 0 {
		return fmt.Errorf("Codeup 自动合并需要 intake 脚本并行连接 verify 审查角色和 quick 快检脚本，两者成功后连接合并脚本")
	}
	return nil
}
