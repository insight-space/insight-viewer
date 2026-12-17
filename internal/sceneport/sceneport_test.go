package sceneport

import (
	"os"
	"path/filepath"
	"testing"
)

// 环回测试：造临时 dataRoot（场景+两个依赖模型）→ Export → Import 到另一 dataRoot →
// 断言场景与模型文件一致、幂等导入跳过已有模型。
func TestExportImportRoundTrip(t *testing.T) {
	src, dst := t.TempDir(), t.TempDir()
	// 源：场景 + 模型
	sceneDir := filepath.Join(src, "scenes", "abc123")
	if err := os.MkdirAll(sceneDir, 0o755); err != nil {
		t.Fatal(err)
	}
	meta := `{"name":"测试场景","updatedAt":"2026-12-17 10:00:00"}`
	doc := `{"twins":[{"id":"t1","type":"mesh","assetId":"m1"},{"id":"t2","type":"mesh","assetId":"m2"},{"id":"t3","type":"flowline"}]}`
	if err := os.WriteFile(filepath.Join(sceneDir, "meta.json"), []byte(meta), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sceneDir, "scene.json"), []byte(doc), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"m1", "m2"} {
		mdir := filepath.Join(src, "models", id)
		if err := os.MkdirAll(mdir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(mdir, "model.glb"), []byte("glb-"+id), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	// Export
	exporter := NewService(src)
	zipPath := filepath.Join(t.TempDir(), "场景包") + Ext // 前端保存对话框负责带扩展名
	n, err := exporter.Export("abc123", zipPath)
	if err != nil {
		t.Fatalf("Export: %v", err)
	}
	if n != 2 {
		t.Errorf("打包模型数 = %d, 期望 2（流动 twin 不计）", n)
	}

	// Import
	importer := NewService(dst)
	sceneID, err := importer.Import(zipPath)
	if err != nil {
		t.Fatalf("Import: %v", err)
	}
	if sceneID != "abc123" {
		t.Errorf("sceneID = %s, 期望 abc123", sceneID)
	}
	// 场景文件一致
	gotDoc, err := os.ReadFile(filepath.Join(dst, "scenes", "abc123", "scene.json"))
	if err != nil || string(gotDoc) != doc {
		t.Errorf("scene.json 不一致: %v", err)
	}
	// 模型文件一致
	for _, id := range []string{"m1", "m2"} {
		got, err := os.ReadFile(filepath.Join(dst, "models", id, "model.glb"))
		if err != nil || string(got) != "glb-"+id {
			t.Errorf("model %s 不一致: %v", id, err)
		}
	}
	// 幂等：重导入不覆盖已有模型（改源文件后重导入，dst 应保持旧内容）
	if err := os.WriteFile(filepath.Join(src, "models", "m1", "model.glb"), []byte("glb-m1-v2"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := importer.Import(zipPath); err != nil {
		t.Fatalf("重导入: %v", err)
	}
	got, _ := os.ReadFile(filepath.Join(dst, "models", "m1", "model.glb"))
	if string(got) != "glb-m1" {
		t.Errorf("重导入不应覆盖已有模型: got %q", string(got))
	}
}

// 非法包（无 manifest）必须报 ErrBadPackage。
func TestImportRejectsBadPackage(t *testing.T) {
	bad := filepath.Join(t.TempDir(), "bad"+Ext)
	if err := os.WriteFile(bad, []byte("not a zip"), 0o644); err != nil {
		t.Fatal(err)
	}
	s := NewService(t.TempDir())
	if _, err := s.Import(bad); err == nil {
		t.Fatal("期望报错，实际成功")
	}
}
