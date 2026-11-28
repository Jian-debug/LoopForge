package runtime

import (
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const generatedImageLimit = 8 << 20

// GeneratedImage carries one file per control response to stay within the socket frame limit.
type GeneratedImage struct {
	Name string `json:"name"`
	Data []byte `json:"data"`
}

func generatedImageType(name string) string {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".png":
		return "image/png"
	case ".gif":
		return "image/gif"
	case ".webp":
		return "image/webp"
	}
	return ""
}

func (img GeneratedImage) MIME() string {
	if !filepath.IsLocal(img.Name) || filepath.Base(img.Name) != img.Name || strings.ContainsAny(img.Name, "/\\") || len(img.Data) == 0 || len(img.Data) > generatedImageLimit {
		return ""
	}
	want := generatedImageType(img.Name)
	if want != http.DetectContentType(img.Data) {
		return ""
	}
	return want
}

// Walk from the trusted machine root. Pin each directory before descending so
// a renamed workspace or a symlink cannot redirect a read into a sibling run.
func NextGeneratedImage(base, workspace, after string, since, until time.Time) GeneratedImage {
	if !filepath.IsLocal(workspace) {
		return GeneratedImage{}
	}
	root, err := os.OpenRoot(base)
	if err != nil {
		return GeneratedImage{}
	}
	defer func() { root.Close() }()
	for _, part := range strings.Split(filepath.Join(workspace, "generated-images"), string(filepath.Separator)) {
		info, err := root.Lstat(part)
		if err != nil || !info.IsDir() {
			return GeneratedImage{}
		}
		child, err := root.OpenRoot(part)
		if err != nil {
			return GeneratedImage{}
		}
		root.Close()
		root = child
		opened, err := root.Stat(".")
		if err != nil || !os.SameFile(info, opened) {
			return GeneratedImage{}
		}
	}
	entries, err := fs.ReadDir(root.FS(), ".")
	if err != nil {
		return GeneratedImage{}
	}
	for _, entry := range entries {
		if entry.Name() <= after || !entry.Type().IsRegular() || generatedImageType(entry.Name()) == "" {
			continue
		}
		info, err := entry.Info()
		if err != nil || !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > generatedImageLimit {
			continue
		}
		if (!since.IsZero() && info.ModTime().Before(since.Add(-3*time.Second))) || (!until.IsZero() && info.ModTime().After(until)) {
			continue
		}
		f, err := root.Open(entry.Name())
		if err != nil {
			continue
		}
		st, err := f.Stat()
		if err != nil || !os.SameFile(info, st) {
			f.Close()
			continue
		}
		data, err := io.ReadAll(io.LimitReader(f, generatedImageLimit+1))
		f.Close()
		img := GeneratedImage{Name: entry.Name(), Data: data}
		if err == nil && img.MIME() != "" {
			return img
		}
	}
	return GeneratedImage{}
}
