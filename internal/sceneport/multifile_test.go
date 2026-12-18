package sceneport

import (
	"archive/zip"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func triangle(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile("testdata/triangle.glb")
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

const specJSON = `{"version":"1.0","id":"meter","revision":1,"name":"Meter","source":{"type":"log-replay"},"fields":[{"key":"flow","label":"流量","type":"number"}]}`

func boundScene(t *testing.T, ids ...string) string {
	doc := strings.Replace(packageScene(t, ids...), `"twins":`, `"specs":[{"id":"meter","revision":1,"fields":["flow"]}],"twins":`, 1)
	return strings.Replace(doc, `}},{"id":`, `},"bindings":[{"spec":"meter","role":"station","when":{"field":"flow","op":"gt","value":8}}]},{"id":`, 1)
}

func TestDisplayDependencies(t *testing.T) {
	src, dst := t.TempDir(), t.TempDir()
	doc := strings.Replace(boundScene(t, "pump"), `"assets":[`, `"assets":[{"id":"private","revision":1},`, 1)
	doc = strings.Replace(doc, `"specs":[`, `"specs":[{"id":"private","revision":1,"fields":[]},`, 1)
	writeExportFile(t, src, "scenes/a/meta.json", `{"id":"a","name":"A","revision":1,"token":"private"}`)
	writeExportFile(t, src, "scenes/a/scene.1.json", doc)
	writeExportFile(t, src, "models/pump/meta.json", `{"id":"pump","source":"template","prompt":"private","description":"private","glb":"D:/private"}`)
	writeExportFile(t, src, "models/pump/model.glb", triangle(t))
	for _, name := range []string{"model.sculta", "model.png", "config.yaml", "prompt.txt"} {
		writeExportFile(t, src, "models/pump/"+name, "private")
	}
	dest := filepath.Join(t.TempDir(), "a.iscene")
	for _, bad := range []string{"", strings.Replace(specJSON, "flow", "no-such", 1), strings.Replace(specJSON, "number", "string", 1), strings.Replace(specJSON, `"revision":1`, `"revision":2`, 1)} {
		if bad != "" {
			writeExportFile(t, src, "dataspecs/meter/spec.json", bad)
		}
		if _, err := NewService(src).Export("a", dest); err == nil || !strings.Contains(err.Error(), "meter") || !strings.Contains(err.Error(), "pump1") {
			t.Fatalf("未定位规范依赖 %q: %v", bad, err)
		}
	}
	raw := strings.Replace(specJSON, `"type":"log-replay"`, `"type":"log-replay","note":"private","token":"private"`, 1)
	raw = strings.Replace(raw, `"fields":[`, `"description":"private","fields":[{"key":"private","type":"string"},`, 1)
	writeExportFile(t, src, "dataspecs/meter/spec.json", raw)
	if _, err := NewService(src).Export("a", dest); err != nil {
		t.Fatal(err)
	}
	z, err := zip.OpenReader(dest)
	if err != nil {
		t.Fatal(err)
	}
	defer z.Close()
	if len(z.File) != 6 {
		t.Fatalf("%d entries", len(z.File))
	}
	for _, f := range z.File {
		b, err := fs.ReadFile(&z.Reader, f.Name)
		if err != nil || strings.Contains(string(b), "private") {
			t.Fatalf("非展示内容 %s: %v", f.Name, err)
		}
	}
	for range 2 {
		if _, err := NewService(dst).Import(dest); err != nil {
			t.Fatal(err)
		}
	}
	files := installedFiles(t, dst)
	if files["dataspecs/meter/spec.json"] != specJSON || files["models/pump/model.glb"] != triangle(t) || !strings.Contains(files["scenes/a/scene.1.json"], `"value":8`) {
		t.Fatal("展示依赖未完整安装")
	}
}

func TestDisplayRevisionSwitch(t *testing.T) {
	root := t.TempDir()
	entries := testEntries(t)
	if _, err := NewService(root).Import(packEntries(t, entries)); err != nil {
		t.Fatal(err)
	}
	before := installedFiles(t, root)
	entries[2].body = strings.Replace(entries[2].body, `"value":8`, `"value":9`, 1)
	updateFileList(t, entries)
	assertRejected(t, root, packEntries(t, entries), "scene.1.json")
	for i := 0; i <= 2; i++ {
		entries[i].body = strings.Replace(entries[i].body, `"revision":1`, `"revision":2`, 1)
	}
	updateFileList(t, entries)
	path := packEntries(t, entries)
	for range 2 {
		if _, err := NewService(root).Import(path); err != nil {
			t.Fatal(err)
		}
	}
	files := installedFiles(t, root)
	if files["scenes/line/scene.1.json"] != before["scenes/line/scene.1.json"] || files["scenes/line/scene.2.json"] != entries[2].body || files["scenes/line/meta.json"] != entries[1].body {
		t.Fatal("修订未独立保存并激活")
	}
	assertRejected(t, root, packEntries(t, testEntries(t)), "修订")
}
