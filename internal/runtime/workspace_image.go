package runtime

import (
	"bytes"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"os"
	"path/filepath"
	"strings"
)

const WorkspaceImageLimit = 8 << 20

func WorkspaceImageMIME(name string) string {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".png":
		return "image/png"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	}
	return ""
}

func ValidateWorkspaceImage(name string, data []byte) error {
	if len(data) > WorkspaceImageLimit {
		return fmt.Errorf("图片超过 8 MiB")
	}
	_, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || WorkspaceImageMIME(name) != "image/"+format {
		return fmt.Errorf("文件内容与图片格式不匹配")
	}
	return nil
}

// ReadWorkspaceImage reads a raster image after the workspace handler has
// authorized its path. Anchor the open and reject symlinks, as for managed files.
func ReadWorkspaceImage(workspace, rel string) ([]byte, error) {
	if WorkspaceImageMIME(rel) == "" {
		return nil, fmt.Errorf("仅支持 PNG 和 JPEG 图片")
	}
	root, path, err := openWorkspacePath(workspace, filepath.Join(workspace, filepath.FromSlash(rel)))
	if err != nil {
		return nil, err
	}
	defer root.Close()
	info, err := root.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > WorkspaceImageLimit {
		return nil, fmt.Errorf("需要不超过 8 MiB 的图片文件")
	}
	file, err := root.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	opened, err := file.Stat()
	if err != nil {
		return nil, err
	}
	if !os.SameFile(info, opened) {
		return nil, fmt.Errorf("文件在读取时发生变化")
	}
	data, err := io.ReadAll(io.LimitReader(file, WorkspaceImageLimit+1))
	if err != nil {
		return nil, err
	}
	if err := ValidateWorkspaceImage(rel, data); err != nil {
		return nil, err
	}
	return data, nil
}
