package sceneport

import (
	"archive/zip"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

type zipEntry struct{ path, body string }

func testEntries(t *testing.T) []zipEntry {
	t.Helper()
	entries := []zipEntry{
		{"manifest.json", `{"kind":"insight-display","version":2,"viewer":"1.1","revision":1,"sceneId":"line","sceneName":"Line","models":["pump"],"specs":["meter"],"components":["flowline","model"]}`},
		{"meta.json", `{"id":"line","name":"Line","revision":1,"twinCount":2}`},
		{"scene.json", boundScene(t, "pump")},
		{"models/pump/meta.json", `{"id":"pump","revision":1,"source":"import","glb":"model.glb"}`},
		{"dataspecs/meter/spec.json", specJSON},
		{"models/pump/model.glb", triangle(t)},
	}
	updateFileList(t, entries)
	return entries
}

func updateFileList(t *testing.T, entries []zipEntry) {
	t.Helper()
	var mf Manifest
	if err := json.Unmarshal([]byte(entries[0].body), &mf); err != nil {
		t.Fatal(err)
	}
	mf.Files = nil
	for _, e := range entries[1:] {
		mf.Files = append(mf.Files, FileInfo{Path: e.path, Size: int64(len(e.body)), SHA256: fmt.Sprintf("%x", sha256.Sum256([]byte(e.body)))})
	}
	b, err := json.Marshal(mf)
	if err != nil {
		t.Fatal(err)
	}
	entries[0].body = string(b)
}

func packEntries(t *testing.T, entries []zipEntry) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "test.iscene")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	for _, e := range entries {
		w, err := zw.Create(e.path)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = w.Write([]byte(e.body)); err != nil {
			t.Fatal(err)
		}
	}
	if err = zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err = f.Close(); err != nil {
		t.Fatal(err)
	}
	return path
}

func installedFiles(t *testing.T, root string) map[string]string {
	t.Helper()
	result := map[string]string{}
	err := filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		if d.IsDir() {
			result[filepath.ToSlash(rel)+"/"] = ""
			return nil
		}
		data, err := os.ReadFile(p)
		result[filepath.ToSlash(rel)] = string(data)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func assertRejected(t *testing.T, root, path, detail string) {
	t.Helper()
	before := installedFiles(t, root)
	id, err := NewService(root).Import(path)
	if err == nil || id != "" || !strings.Contains(err.Error(), detail) {
		t.Errorf("期望拒绝并定位 %q，得到 id=%q err=%v", detail, id, err)
	}
	if err != nil && strings.Contains(err.Error(), "目标") && strings.Contains(err.Error(), root) {
		t.Errorf("目标冲突应显示相对路径，得到 %v", err)
	}
	if after := installedFiles(t, root); !reflect.DeepEqual(after, before) {
		t.Errorf("失败后目录或内容变化: 前=%v 后=%v", before, after)
	}
}

func TestReverseImport(t *testing.T) {
	entries := testEntries(t)
	slices.Reverse(entries)
	path := packEntries(t, entries)
	root := t.TempDir()
	for pass := 1; pass <= 2; pass++ {
		id, err := NewService(root).Import(path)
		if err != nil || id != "line" {
			t.Fatalf("第 %d 次导入 id=%s err=%v", pass, id, err)
		}
		files := installedFiles(t, root)
		for _, e := range entries {
			dest := e.path
			if dest == "scene.json" {
				dest = "scene.1.json"
			}
			if dest == "manifest.json" {
				continue
			}
			if !strings.HasPrefix(dest, "models/") && !strings.HasPrefix(dest, "dataspecs/") {
				dest = "scenes/line/" + dest
			}
			if files[dest] != e.body {
				t.Errorf("第 %d 次导入 %s 内容不符", pass, dest)
			}
		}
	}
}

func TestImportTargetConflict(t *testing.T) {
	path := packEntries(t, testEntries(t))
	for _, tc := range []struct {
		file, data string
		missing    bool
	}{
		{"models/pump/model.glb", "", true},
		{"dataspecs/meter/spec.json", "", true},
		{"models/pump/model.glb", "xyz", false}, // 同长度也应检测内容
		{"models/pump/meta.json", `{"id":"x"}`, false},
		{"scenes/line/scene.1.json", `{"twins":[]}`, false},
		{"scenes/line/meta.json", "", true},
	} {
		t.Run(tc.file+tc.data, func(t *testing.T) {
			root := t.TempDir()
			if _, err := NewService(root).Import(path); err != nil {
				t.Fatal(err)
			}
			file := filepath.Join(root, tc.file)
			if tc.missing {
				if err := os.Remove(file); err != nil {
					t.Fatal(err)
				}
			} else if err := os.WriteFile(file, []byte(tc.data), 0644); err != nil {
				t.Fatal(err)
			}
			assertRejected(t, root, path, filepath.Base(tc.file))
		})
	}
}

func TestImportInvalidArchive(t *testing.T) {
	for _, tc := range []struct {
		name, detail string
		change       func([]zipEntry) []zipEntry
	}{
		{"missing GLB", "model.glb", func(e []zipEntry) []zipEntry { return e[:5] }},
		{"empty GLB", "model.glb", func(e []zipEntry) []zipEntry { e[5].body = ""; updateFileList(t, e); return e }},
		{"missing meta", "meta.json", func(e []zipEntry) []zipEntry { return slices.Delete(e, 1, 2) }},
		{"missing scene", "scene.json", func(e []zipEntry) []zipEntry { return slices.Delete(e, 2, 3) }},
		{"duplicate", "model.glb", func(e []zipEntry) []zipEntry { return append(e, e[5]) }},
		{"duplicate manifest", "manifest.json", func(e []zipEntry) []zipEntry { return append(e, e[0]) }},
		{"case alias", "MODEL.GLB", func(e []zipEntry) []zipEntry { return append(e, zipEntry{"models/pump/MODEL.GLB", "conflict"}) }},
		{"undeclared model", "other", func(e []zipEntry) []zipEntry { return append(e, zipEntry{"models/other/model.glb", "extra"}) }},
		{"undeclared dependency", "pump1", func(e []zipEntry) []zipEntry { e[2].body = boundScene(t, "other"); updateFileList(t, e); return e }},
		{"wrong revision", "修订", func(e []zipEntry) []zipEntry {
			e[1].body = `{"id":"line","name":"Line","revision":2}`
			updateFileList(t, e)
			return e
		}},
		{"obsolete version", "1.0", func(e []zipEntry) []zipEntry {
			e[2].body = `{"version":"1.0","twins":[]}`
			updateFileList(t, e)
			return e
		}},
		{"wrong meta", "meta.json", func(e []zipEntry) []zipEntry { e[1].body = `{"id":"other"}`; updateFileList(t, e); return e }},
		{"unsafe path", "..", func(e []zipEntry) []zipEntry { return append(e, zipEntry{"models/pump/../file", "x"}) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			assertRejected(t, t.TempDir(), packEntries(t, tc.change(testEntries(t))), tc.detail)
		})
	}
}

func TestImportChecksFileList(t *testing.T) {
	entries := testEntries(t)
	var manifest map[string]any
	if err := json.Unmarshal([]byte(entries[0].body), &manifest); err != nil {
		t.Fatal(err)
	}
	delete(manifest, "files")
	data, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	entries[0].body = string(data)
	assertRejected(t, t.TempDir(), packEntries(t, entries), "清单")
	for _, files := range []any{[]any{}, nil} {
		manifest["files"] = files
		data, err := json.Marshal(manifest)
		if err != nil {
			t.Fatal(err)
		}
		entries[0].body = string(data)
		assertRejected(t, t.TempDir(), packEntries(t, entries), "清单")
	}
}

func TestImportVerifiedPayload(t *testing.T) {
	// 同长度篡改并重建 ZIP 的 CRC，只有清单摘要能暴露这类变动。
	entries := testEntries(t)
	var mf Manifest
	if err := json.Unmarshal([]byte(entries[0].body), &mf); err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	good := slices.Clone(entries)
	slices.Reverse(good)
	if _, err := NewService(root).Import(packEntries(t, good)); err != nil {
		t.Fatal(err)
	}
	bad := slices.Clone(entries)
	bad[5].body = "BAD" + bad[5].body[3:]
	tampered := packEntries(t, bad)
	assertRejected(t, t.TempDir(), tampered, "SHA-256")
	assertRejected(t, root, tampered, "model.glb")
	assertRejected(t, t.TempDir(), packEntries(t, slices.Delete(slices.Clone(entries), 4, 5)), "spec.json")
	assertRejected(t, t.TempDir(), packEntries(t, append(entries, zipEntry{"models/pump/extra.txt", "x"})), "extra.txt")
	mf.Files[0].Size++
	b, err := json.Marshal(mf)
	if err != nil {
		t.Fatal(err)
	}
	entries[0].body = string(b)
	assertRejected(t, t.TempDir(), packEntries(t, entries), "meta.json")
}

func TestImportChecksAllTargetsBeforeInstalling(t *testing.T) {
	root := t.TempDir()
	if _, err := NewService(root).Import(packEntries(t, testEntries(t))); err != nil {
		t.Fatal(err)
	}
	// 同一场景的新包先带入一个新模型，后面的已有模型冲突。不得发布新模型或覆盖旧场景。
	entries := testEntries(t)
	entries[0].body = strings.Replace(entries[0].body, `["pump"]`, `["tank","pump"]`, 1)
	entries[2].body = boundScene(t, "tank", "pump")
	entries[1].body = strings.Replace(entries[1].body, `"twinCount":2`, `"twinCount":3`, 1)
	entries[5].body = strings.Replace(triangle(t), `"max":[1`, `"max":[2`, 1)
	entries = append(entries, zipEntry{"models/tank/model.glb", triangle(t)}, zipEntry{"models/tank/meta.json", strings.Replace(entries[3].body, "pump", "tank", 1)})
	updateFileList(t, entries)
	assertRejected(t, root, packEntries(t, entries), "model.glb")
}

func TestInstallRollsBackNewDirectories(t *testing.T) {
	root, stage := t.TempDir(), t.TempDir()
	writeExportFile(t, root, "scenes/old/scene.json", "old scene")
	writeExportFile(t, root, "models/old/model.glb", "old model")
	writeExportFile(t, stage, "models/new/model.glb", "new model")
	before := installedFiles(t, root)
	// 场景暂存目录不可用，模拟首个模型已移动、场景发布时失败。
	err := install(root, stage, []packageDir{{rel: filepath.Join("models", "new")}, {rel: filepath.Join("scenes", "new")}})
	if err == nil {
		t.Fatal("期望安装失败")
	}
	if !reflect.DeepEqual(before, installedFiles(t, root)) {
		t.Fatal("安装失败后未恢复原目录")
	}
}

func TestSceneAssetReferences(t *testing.T) {
	doc := packageScene(t, "tank", "tank")
	_, parsed, err := publishedScene([]byte(doc), 1)
	got := modelRefs(parsed)
	if err != nil || len(got) != 1 || got[0].ID != "tank" {
		t.Fatalf("场景引用或去重失败: %+v, %v", got, err)
	}
	for _, id := range []string{"", "other", "../pump"} {
		bad := strings.Replace(doc, `"assetId":"tank"`, `"assetId":"`+id+`"`, 1)
		if _, _, err := publishedScene([]byte(bad), 1); err == nil || !strings.Contains(err.Error(), "pump1") {
			t.Errorf("应定位非法对象: %s, %v", bad, err)
		}
	}
}
