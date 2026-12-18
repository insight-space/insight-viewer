package sceneport

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"insight/viewer/internal/scene"
)

func TestReplaySpecSurvivesDisplayWhitelist(t *testing.T) {
	const rel = "dataspecs/pump-state/spec.json"
	root := filepath.Join("..", "logreplay", "testdata")
	decl := scene.SceneSpec{ID: "pump-state", Revision: 1, Fields: []string{"time", "deviceId", "state", "flow"}}
	spec, _, err := readSpec(root, rel, decl)
	if err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(spec)
	if err != nil || !strings.Contains(string(b), `"businessKey":"deviceId"`) || strings.Count(string(b), `"required":true`) != 4 {
		t.Fatalf("展示包丢失时间、业务键或必填约定 %s %v", b, err)
	}
	decl.Fields = decl.Fields[1:]
	if _, _, err := readSpec(root, rel, decl); err == nil {
		t.Fatal("缺少时间列却发布成功")
	}
}

func TestDisplayCannotDropRequiredFields(t *testing.T) {
	decl := scene.SceneSpec{ID: "logistics-query", Revision: 1, Fields: []string{"time", "queryNo", "status"}}
	if _, _, err := readSpec(filepath.Join("..", "logreplay", "testdata"), "dataspecs/logistics-query/spec.json", decl); err == nil || !strings.Contains(err.Error(), "channel") {
		t.Fatalf("须指出被省略的必填列，实际 %v", err)
	}
}
