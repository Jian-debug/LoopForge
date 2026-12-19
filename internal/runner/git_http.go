package runner

import (
	"context"
	"errors"
	"net/http"
	"net/url"

	"agentflow/internal/domain"
	"agentflow/internal/gitwork"
	"agentflow/internal/runtime"
)

func invocationGitCredentials(inv *domain.RunnerInvocation) runtime.RunCredentials {
	if inv == nil {
		return runtime.RunCredentials{}
	}
	return runtime.RunCredentials{GitHTTPCredentials: inv.GitHTTPCredentials, GitUserName: inv.GitUserName, GitUserEmail: inv.GitUserEmail}
}

func (d *Daemon) taskGitCredentials(task domain.RunnerTask) runtime.RunCredentials {
	credentials := invocationGitCredentials(task.Invocation)
	if task.Invocation != nil && task.Invocation.PlatformCodeupMR {
		credentials.CodeupMR = func(ctx context.Context, input domain.CodeupMRRequest) (string, error) {
			input.Attempt = task.Attempt
			var result struct{ URL string }
			if err := d.client.do(ctx, http.MethodPost, "/runners/tasks/"+url.PathEscape(task.ID)+"/codeup-mr", input, &result); err != nil {
				return "", err
			}
			project, _, _, ok := domain.ParseDeliveryMRURL(result.URL)
			if !ok || project != domain.MRProjectCodeup+input.Path {
				return "", errors.New("平台返回的 Codeup 合并请求与仓库不一致")
			}
			return result.URL, nil
		}
	}
	return credentials
}

func invocationGitHTTPContext(ctx context.Context, inv *domain.RunnerInvocation) context.Context {
	if inv == nil {
		return ctx
	}
	hosts := map[string]gitwork.HTTPCredential{}
	for host, credential := range inv.GitHTTPCredentials {
		hosts[host] = gitwork.HTTPCredential{Username: credential.GitUsername(), Token: credential.Token}
	}
	return gitwork.WithHTTPCredentials(ctx, hosts)
}
