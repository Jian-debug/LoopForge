package managedcli

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

// WindowsNPMDSH resolves only the bin declared by the user's global DSH npm
// package. It never invokes cmd.exe or resolves scripts from the task workspace.
func WindowsNPMDSH(binary string) (node, entry string, ok bool) {
	if runtime.GOOS != "windows" || (!strings.EqualFold(binary, "dsh") && (!filepath.IsAbs(binary) || !strings.EqualFold(filepath.Ext(binary), ".js"))) {
		return "", "", false
	}
	node, err := exec.LookPath("node.exe")
	if err != nil || !filepath.IsAbs(node) {
		return "", "", false
	}
	dirs := filepath.SplitList(os.Getenv("PATH"))
	if app := os.Getenv("APPDATA"); filepath.IsAbs(app) {
		dirs = append(dirs, filepath.Join(app, "npm"))
	}
	for _, dir := range dirs {
		if !filepath.IsAbs(dir) {
			continue
		}
		root := filepath.Join(dir, "node_modules", "@deepseek-ai", "dsh")
		data, err := os.ReadFile(filepath.Join(root, "package.json"))
		if err != nil {
			continue
		}
		var pkg struct {
			Name string
			Bin  map[string]string
		}
		if json.Unmarshal(data, &pkg) != nil || pkg.Name != "@deepseek-ai/dsh" {
			continue
		}
		path := filepath.FromSlash(pkg.Bin["dsh"])
		if !filepath.IsLocal(path) || !strings.EqualFold(filepath.Ext(path), ".js") {
			continue
		}
		entry = filepath.Join(root, path)
		if !strings.EqualFold(binary, "dsh") && !strings.EqualFold(filepath.Clean(binary), entry) {
			continue
		}
		if st, err := os.Stat(entry); err == nil && st.Mode().IsRegular() {
			return node, entry, true
		}
	}
	return "", "", false
}
