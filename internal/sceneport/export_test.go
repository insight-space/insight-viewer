package sceneport

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

const exportMeta = `{"id":"a","name":"A","revision":1}`

func writeExportFile(t *testing.T, root, name, data string) {
	t.Helper()
	path := filepath.Join(root, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestExportRequiresModelGLB(t *testing.T) {
	for _, tc := range []struct{ name, file string }{
		{"missing directory", ""},
		{"missing glb", "meta.json"},
		{"empty glb", "model.glb"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root, out := t.TempDir(), t.TempDir()
			writeExportFile(t, root, "scenes/a/meta.json", exportMeta)
			writeExportFile(t, root, "scenes/a/scene.1.json", packageScene(t, "asset1", "asset1"))
			if tc.file != "" {
				writeExportFile(t, root, "models/asset1/"+tc.file, "")
			}
			n, err := NewService(root).Export("a", filepath.Join(out, "a.iscene"))
			if n != 0 || err == nil || !strings.Contains(err.Error(), "pump1") || !strings.Contains(err.Error(), "asset1") {
				t.Errorf("Export = (%d, %v), want failure naming pump1 and asset1", n, err)
			}
			if files, err := os.ReadDir(out); err != nil || len(files) != 0 {
				t.Errorf("unexpected output after failure: %v, %v", files, err)
			}
		})
	}
}

func TestFlowRejectsExplicitModel(t *testing.T) {
	root := t.TempDir()
	writeExportFile(t, root, "scenes/a/meta.json", exportMeta)
	doc := strings.Replace(packageScene(t), `"id":"line1"`, `"id":"line1","assetId":"pump"`, 1)
	writeExportFile(t, root, "scenes/a/scene.1.json", doc)
	writeExportFile(t, root, "models/pump/meta.json", `{"id":"pump","source":"import"}`)
	writeExportFile(t, root, "models/pump/model.glb", triangle(t))
	n, err := NewService(root).Export("a", filepath.Join(t.TempDir(), "flow.iscene"))
	if n != 0 || err == nil || !strings.Contains(err.Error(), "line1") || !strings.Contains(err.Error(), "pump") {
		t.Fatalf("流动组件不应携带模型引用，得到 %d, %v", n, err)
	}
}

func TestExportManifest(t *testing.T) {
	root, out := t.TempDir(), t.TempDir()
	want := map[string]string{
		"meta.json":               exportMeta,
		"scene.json":              packageScene(t, "asset1", "asset1"),
		"models/asset1/model.glb": triangle(t),
		"models/asset1/meta.json": `{"id":"asset1","revision":1,"source":"import","glb":"model.glb"}`,
	}
	for name, data := range want {
		if name == "scene.json" {
			name = "scene.1.json"
		}
		if !strings.HasPrefix(name, "models/") {
			name = "scenes/a/" + name
		}
		writeExportFile(t, root, name, data)
	}
	writeExportFile(t, root, "models/asset1/model.sculta", "script")
	want["meta.json"] = `{"id":"a","name":"A","revision":1,"twinCount":3}`
	writeExportFile(t, root, "models/asset1/nested/ignored", "nested")
	writeExportFile(t, out, "a.iscene", "old")
	n, err := NewService(root).Export("a", filepath.Join(out, "a"))
	if err != nil || n != 1 {
		t.Fatalf("Export = (%d, %v)", n, err)
	}
	zr, err := zip.OpenReader(filepath.Join(out, "a.iscene"))
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	var mf Manifest
	got := map[string]string{}
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(rc)
		if err = errors.Join(err, rc.Close()); err != nil {
			t.Fatal(err)
		}
		if f.Name == "manifest.json" {
			if err := json.Unmarshal(data, &mf); err != nil {
				t.Fatal(err)
			}
		} else {
			got[f.Name] = string(data)
		}
	}
	if len(zr.File) != len(want)+1 || !reflect.DeepEqual(got, want) {
		t.Fatalf("unexpected payload: %v", got)
	}
	if mf.Version != 2 || mf.Kind != "insight-display" || mf.Revision != 1 || mf.Viewer != "1.1" || mf.SceneID != "a" || mf.SceneName != "A" ||
		len(mf.Models) != 1 || mf.Models[0] != "asset1" || len(mf.Files) != len(got) {
		t.Fatalf("unexpected manifest: %+v", mf)
	}
	for _, f := range mf.Files {
		data, ok := got[f.Path]
		if !ok || f.Size != int64(len(data)) || f.SHA256 != fmt.Sprintf("%x", sha256.Sum256([]byte(data))) {
			t.Errorf("unexpected file info: %+v", f)
		}
		delete(got, f.Path)
	}
}

func TestExportKeepsOldPackage(t *testing.T) {
	root, out := t.TempDir(), t.TempDir()
	writeExportFile(t, root, "scenes/a/meta.json", exportMeta)
	writeExportFile(t, root, "scenes/a/scene.1.json", packageScene(t, "asset1", "asset1"))
	modelDir := filepath.Join(root, "models", "asset1")
	writeExportFile(t, modelDir, "meta.json", `{"id":"asset1","source":"import"}`)
	writeExportFile(t, modelDir, "model.glb", triangle(t))
	check := func(dir string) {
		t.Helper()
		writeExportFile(t, dir, "a.iscene", "old")
		path := filepath.Join(dir, "a.iscene")
		if _, err := NewService(root).Export("a", path); err == nil {
			t.Fatal("expected export to fail")
		}
		if data, err := os.ReadFile(path); err != nil || string(data) != "old" {
			t.Errorf("previous package changed: %q, %v", data, err)
		}
	}
	check(modelDir) // 不能把临时文件或旧包自身打包
	writeExportFile(t, modelDir, "model.glb", "")
	check(out)
}

type failingOutput struct {
	writeErr, closeErr error
	closed             bool
}

func (o *failingOutput) Write(p []byte) (int, error) {
	// 仅在 zip.Writer.Close 写入中央目录结束记录时触发失败。
	if o.writeErr != nil && bytes.Contains(p, []byte("PK\x05\x06")) {
		return 0, o.writeErr
	}
	return len(p), nil
}

func (o *failingOutput) Close() error {
	o.closed = true
	return o.closeErr
}

func TestExportCloseErrors(t *testing.T) {
	root := t.TempDir()
	writeExportFile(t, root, "scenes/a/meta.json", exportMeta)
	writeExportFile(t, root, "scenes/a/scene.1.json", packageScene(t, "asset1", "asset1"))
	writeExportFile(t, root, "models/asset1/meta.json", `{"id":"asset1","source":"import"}`)
	writeExportFile(t, root, "models/asset1/model.glb", triangle(t))
	dir, err := os.Stat(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	failure := errors.New("disk full")
	for name, out := range map[string]*failingOutput{
		"zip": {writeErr: failure}, "file": {closeErr: failure},
	} {
		t.Run(name, func(t *testing.T) {
			n, err := NewService(root).writePackage("a", dir, out)
			if n != 0 || !errors.Is(err, failure) || !out.closed {
				t.Errorf("writePackage = (%d, %v), closed=%v", n, err, out.closed)
			}
		})
	}
}
