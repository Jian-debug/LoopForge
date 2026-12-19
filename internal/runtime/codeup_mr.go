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
	input := domain.CodeupMRRequest{Path: args[0], Source: args[1], Target: args[2], Title: args[3]}
	if len(args) == 5 {
		input.Description = args[4]
	}
	reply, err := requestGitRelay(ctx, map[string]any{
		"protocol": "https", "host": domain.CodeupHost, "caller": "codeup-mr", "codeupMR": input,
	})
	if err != nil {
		return err
	}
	if !reply.RunCodeup {
		return fmt.Errorf("仅配置 Codeup 凭据的 LOOP 可使用此命令，对话请调用 workbench_codeup_mr")
	}
	if reply.CodeupMRURL != "" {
		_, err = fmt.Fprintln(out, reply.CodeupMRURL)
		return err
	}
	// In-process LOOPs and older platforms use the local Codeup client.
	cred := domain.GitHTTPCredentialSecret{GitHTTPCredential: domain.GitHTTPCredential{Host: domain.CodeupHost, Platform: reply.Platform}, Token: reply.Password}
	client, err := codeup.New(gitegress.Client(nil), cred, args[0])
	if err != nil {
		return err
	}
	mr, err := client.Ensure(ctx, input.Source, input.Target, input.Title, input.Description)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(out, mr.URL)
	return err
}
