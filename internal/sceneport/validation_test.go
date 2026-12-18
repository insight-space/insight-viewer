package sceneport

import (
	"archive/zip"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestDisplayRejectsUnsafeOrInconsistentEntries(t *testing.T) {
	for _, tc := range []struct {
		name, detail string
		index        int
		old, next    string
	}{
		{"old format", "版本", 0, `"version":2`, `"version":1`},
		{"unsupported viewer", "Viewer", 0, "1.1", "9.9"},
		{"unknown component", "custom", 0, "flowline", "custom"},
		{"component mismatch", "组件", 0, "flowline", "flowsurface"},
		{"illegal ID", "ID", 0, `"line"`, `"../abc"`},
		{"invalid model", "model.glb", 5, "glTF", "xxxx"},
		{"injected prompt", "meta.json", 3, `"id":`, `"prompt":"private","id":`},
		{"wrong anchor", "meta.json", 3, `"id":`, `"anchors":[{}],"id":`},
		{"secret in spec", "spec.json", 4, `"type":"log-replay"`, `"type":"log-replay","password":"private"`},
		{"obsolete spec", "1.0", 4, "1.0", "3.0"},
		{"undeclared field", "flow", 4, "flow", "invalid"},
		{"editing data", "scene.json", 2, `"id":"pump1"`, `"id":"pump1","locked":true`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := testEntries(t)
			e[tc.index].body = strings.Replace(e[tc.index].body, tc.old, tc.next, 1)
			updateFileList(t, e)
			assertRejected(t, t.TempDir(), packEntries(t, e), tc.detail)
		})
	}
	for _, name := range []string{"models/pump/model.sculta", "models/pump/api.key", "logs/sample.csv", "../settings", "models/pump/alt:stream", "/outside"} {
		e := append(testEntries(t), zipEntry{name, "secret"})
		updateFileList(t, e)
		assertRejected(t, t.TempDir(), packEntries(t, e), name)
	}
}

func TestDisplayLimits(t *testing.T) {
	if err := checkSpace(t.TempDir(), 101, func(string) (uint64, error) { return 100, nil }); err == nil || !strings.Contains(err.Error(), "空间不足") {
		t.Fatalf("未报告空间不足: %v", err)
	}
	for _, name := range []string{"manifest.json", "scene.json", "models/m/model.glb"} {
		entry := &zip.File{FileHeader: zip.FileHeader{Name: name, UncompressedSize64: uint64(fileLimit(name)) + 1}}
		if _, _, _, err := preflight(&zip.Reader{File: []*zip.File{entry}}); err == nil || !strings.Contains(err.Error(), "超限") {
			t.Fatalf("未拒绝 %s: %v", name, err)
		}
	}
	if _, _, _, err := preflight(&zip.Reader{File: make([]*zip.File, maxFiles+1)}); err == nil || !strings.Contains(err.Error(), "数量") {
		t.Fatalf("未限制文件数: %v", err)
	}
	var many []*zip.File
	for i := range maxTotal/maxGLB + 1 {
		many = append(many, &zip.File{FileHeader: zip.FileHeader{Name: fmt.Sprintf("models/%d/model.glb", i), UncompressedSize64: maxGLB}})
	}
	if _, _, _, err := preflight(&zip.Reader{File: many}); err == nil || !strings.Contains(err.Error(), "总大小") {
		t.Fatalf("未限制总量: %v", err)
	}
}

func TestActivationFailurePreservesInstalledProject(t *testing.T) {
	root, stage := t.TempDir(), t.TempDir()
	if _, err := NewService(root).Import(packEntries(t, testEntries(t))); err != nil {
		t.Fatal(err)
	}
	writeExportFile(t, root, "现场设置.json", "private")
	before := installedFiles(t, root)
	writeExportFile(t, stage, "models/new/model.glb", triangle(t))
	writeExportFile(t, stage, "scenes/line/scene.2.json", "new scene")
	// 暂存的激活文件丢失，此时新增资产和新场景均已移动。
	err := publish(root, stage, []string{"models/new", "scenes/line/scene.2.json"}, "scenes/line/meta.json")
	if err == nil || !strings.Contains(err.Error(), "激活") || !reflect.DeepEqual(before, installedFiles(t, root)) {
		t.Fatalf("未完整回滚: %v", err)
	}
}

func TestInstalledReceipt(t *testing.T) {
	root := t.TempDir()
	path := packEntries(t, testEntries(t))
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if _, err = NewService(root).Import(path); err != nil {
			t.Fatal(err)
		}
		receipt, err := os.ReadFile(filepath.Join(root, "scenes", "line", "delivery.1.json"))
		if err != nil || !strings.Contains(string(receipt), fmt.Sprintf("%x", sha256.Sum256(data))) || !strings.Contains(string(receipt), "dataspecs/meter/spec.json") || strings.Contains(string(receipt), filepath.Dir(path)) {
			t.Fatalf("缺少包摘要和文件清单或泄露路径: %v", err)
		}
	}
}
