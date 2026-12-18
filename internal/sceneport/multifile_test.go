package sceneport

import (
	"os"
	"path/filepath"
	"testing"
)

func TestImportMultiFileAsset(t *testing.T) {
	src, dst := t.TempDir(), t.TempDir()
	write := func(root, rel, data string) {
		t.Helper()
		p := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(src, "scenes/a/meta.json", `{"id":"a","name":"A","revision":1}`)
	write(src, "scenes/a/scene.1.json", packageScene(t, "m"))
	files := map[string]string{
		"meta.json":    `{"id":"m"}`,
		"model.glb":    "glb",
		"model.png":    "png",
		"model.sculta": "script",
	}
	for name, data := range files {
		write(src, "models/m/"+name, data)
	}
	path := filepath.Join(t.TempDir(), "a.iscene")
	if _, err := NewService(src).Export("a", path); err != nil {
		t.Fatal(err)
	}
	target := NewService(dst)
	for pass := 1; pass <= 2; pass++ {
		if _, err := target.Import(path); err != nil {
			t.Fatal(err)
		}
		for name, want := range files {
			got, err := os.ReadFile(filepath.Join(dst, "models", "m", name))
			if err != nil || string(got) != want {
				t.Errorf("pass %d: %s got %q, want %q, err=%v", pass, name, got, want, err)
			}
		}
		if t.Failed() {
			return
		}
	}
}
