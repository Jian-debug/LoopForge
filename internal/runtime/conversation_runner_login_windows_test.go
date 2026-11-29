package runtime

import (
	"os"
	"path/filepath"
	"testing"
)

func TestAntigravityWindowsLoginProfile(t *testing.T) {
	host := t.TempDir()
	t.Setenv("USERPROFILE", host)
	t.Setenv("SSH_CONNECTION", "fixture")
	login, _ := runnerLoginSpec(AgentCLIAntigravity)
	source := filepath.Join(host, login.dir, login.file)
	if err := os.MkdirAll(filepath.Dir(source), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(source, []byte(agyOriginalLogin), 0600); err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	for _, docker := range []bool{false, true} {
		cleanup, env, err := prepareConversationRunnerLogin(root, login, true, docker)
		if err != nil {
			t.Fatal(err)
		}
		privateHome := filepath.Join(root, "home")
		if docker {
			if _, ok := env["USERPROFILE"]; ok {
				t.Fatal("Docker received a Windows profile")
			}
		} else if env["USERPROFILE"] != privateHome || env["HOME"] != privateHome {
			t.Fatal("native agy must resolve both home variables to its staged login")
		}
		copyPath := filepath.Join(privateHome, login.dir, login.file)
		if got, err := os.ReadFile(copyPath); err != nil || string(got) != agyOriginalLogin {
			t.Fatal("login missing from the private home")
		}
		if err := cleanup(); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(copyPath); !os.IsNotExist(err) {
			t.Fatal("staged login survived cleanup")
		}
	}
}
