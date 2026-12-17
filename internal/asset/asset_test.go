package asset

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestLoadGLB(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "models", "m1")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("建目录失败: %v", err)
	}
	glb := []byte("\x67\x6c\x54\x46-fake-glb-bytes-0123456789")
	if err := os.WriteFile(filepath.Join(dir, "model.glb"), glb, 0o644); err != nil {
		t.Fatalf("写 model.glb 失败: %v", err)
	}

	svc := NewService(root)
	got, err := svc.LoadGLB("m1")
	if err != nil {
		t.Fatalf("LoadGLB 失败: %v", err)
	}
	if !bytes.Equal(got, glb) {
		t.Fatalf("LoadGLB 字节不一致: %d bytes vs %d bytes", len(got), len(glb))
	}
}

func TestLoadErrors(t *testing.T) {
	svc := NewService(t.TempDir())
	if _, err := svc.LoadGLB("no-such"); err == nil {
		t.Fatalf("加载不存在的模型应报错")
	}
	for _, bad := range []string{"../m1", "a/b", `a\b`, "", ".."} {
		if _, err := svc.LoadGLB(bad); err == nil {
			t.Fatalf("LoadGLB 非法 id %q 应报错", bad)
		}
	}
}
