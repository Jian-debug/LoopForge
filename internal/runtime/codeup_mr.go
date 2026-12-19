package runtime

import (
	"context"
	"fmt"
	"io"
	"time"

	"agentflow/internal/codeup"
	"agentflow/internal/domain"
	"agentflow/internal/gitegress"
)

// LOOP commands use the run's credential relay. Interactive workspaces must
// instead go through the approval-aware workbench_codeup_mr tool.
func runCodeupMR(args []string, out io.Writer) error {
	if len(args) < 4 || len(args) > 5 {
		return fmt.Errorf("usage: agentflow-helper codeup-mr org/group/repo source target title [description]")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	reply, err := requestGitCredential(ctx, "https", domain.CodeupHost, "codeup-mr")
	if err != nil {
		return err
	}
	if !reply.RunCodeup {
		return fmt.Errorf("仅配置 Codeup 凭据的 LOOP 可使用此命令，对话请调用 workbench_codeup_mr")
	}
	cred := domain.GitHTTPCredentialSecret{GitHTTPCredential: domain.GitHTTPCredential{Host: domain.CodeupHost, Platform: reply.Platform}, Token: reply.Password}
	client, err := codeup.New(gitegress.Client(nil), cred, args[0])
	if err != nil {
		return err
	}
	var description string
	if len(args) == 5 {
		description = args[4]
	}
	mr, err := client.Ensure(ctx, args[1], args[2], args[3], description)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(out, mr.URL)
	return err
}
