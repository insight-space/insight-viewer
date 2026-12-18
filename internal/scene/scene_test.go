package scene

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

// writeScene 在临时 dataRoot 下伪造场景目录（meta.json + scene.json，2 个 twin）
func writeScene(t *testing.T, root, id, name string) {
	t.Helper()
	dir := filepath.Join(root, "scenes", id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("建目录失败: %v", err)
	}
	meta := fmt.Sprintf(`{"id":%q,"revision":1,"name":%q,"twinCount":2,"createdAt":"2026-12-16 19:21:38","updatedAt":"2026-12-16 21:12:32"}`, id, name)
	if err := os.WriteFile(filepath.Join(dir, "meta.json"), []byte(meta), 0o644); err != nil {
		t.Fatalf("写 meta.json 失败: %v", err)
	}
	doc := `{
  "version": "1.1", "revision": 1, "unit": "m",
  "assets": [{"id":"m1","revision":1}],
  "specs": [{"id":"logistics-query","revision":1,"fields":["channel"]}],
  "project": "` + name + `",
  "twins": [
    {
      "id": "t1", "component": "model", "type": "tank", "name": "储罐 1", "assetId": "m1",
      "transform": {"p": [1.5, 0, -2], "r": [0, 90, 0], "s": [1, 1, 1]},
      "bindings": [{"spec": "logistics-query", "role": "route-origin", "when": {"field": "channel", "op": "eq", "value": "XUNFENG"}}]
    },
    {
      "id": "pipe-1", "component": "flowpipe", "type": "flowpipe", "name": "进料管道",
      "transform": {"p": [0, 0.5, 0], "r": [0, 0, 45], "s": [1, 1, 1]},
      "pipe": {"points": [[0,0,0],[2,0,0],[2,1,0]], "radius": 0.12, "speed": 1.5, "color": "#33ccff", "period": 1.2, "autoreverse": true, "beginPercent": 0.25}
    }
  ]
}`
	if err := os.WriteFile(filepath.Join(dir, RevisionFile(1)), []byte(doc), 0o644); err != nil {
		t.Fatalf("写 scene.json 失败: %v", err)
	}
}

func TestListAndGet(t *testing.T) {
	root := t.TempDir()
	writeScene(t, root, "s1", "场景一")
	writeScene(t, root, "s2", "场景二")

	svc := NewService(root)
	metas := svc.List()
	if len(metas) != 2 {
		t.Fatalf("List 应返回 2 个场景，实际 %d", len(metas))
	}
	byName := map[string]SceneMeta{}
	for _, m := range metas {
		byName[m.Name] = m
	}
	if byName["场景一"].TwinCount != 2 || byName["场景一"].ID != "s1" {
		t.Fatalf("List 元数据不一致: %+v", byName["场景一"])
	}

	detail, err := svc.Get("s1")
	if err != nil {
		t.Fatalf("Get 失败: %v", err)
	}
	if detail.Meta.Name != "场景一" || detail.Doc.Project != "场景一" {
		t.Fatalf("Get meta/project 不一致: %+v", detail.Meta)
	}
	if len(detail.Doc.Twins) != 2 {
		t.Fatalf("Get twins 数量不一致: %d", len(detail.Doc.Twins))
	}
	if detail.Doc.Twins[0].ID != "t1" || detail.Doc.Twins[0].AssetID != "m1" {
		t.Fatalf("模型 twin 还原不一致: %+v", detail.Doc.Twins[0])
	}
	if len(detail.Doc.Twins[0].Bindings) != 1 || detail.Doc.Twins[0].Bindings[0].Role != "route-origin" {
		t.Fatalf("绑定还原不一致: %+v", detail.Doc.Twins[0].Bindings)
	}
	if p := detail.Doc.Twins[1].Pipe; p == nil || p.Radius != 0.12 || !p.Autoreverse || len(p.Points) != 3 {
		t.Fatalf("管道 twin 还原不一致: %+v", detail.Doc.Twins[1].Pipe)
	}
}

func TestGetErrors(t *testing.T) {
	svc := NewService(t.TempDir())
	if _, err := svc.Get("no-such"); err == nil {
		t.Fatalf("Get 不存在的场景应报错")
	}
	for _, bad := range []string{"../x", "a/b", `a\b`, "", ".."} {
		if _, err := svc.Get(bad); err == nil {
			t.Fatalf("Get 非法 id %q 应报错", bad)
		}
	}
	if got := svc.List(); len(got) != 0 {
		t.Fatalf("空数据根 List 应为空，实际 %d", len(got))
	}
}
