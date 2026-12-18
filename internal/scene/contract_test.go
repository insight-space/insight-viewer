package scene

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func readDoc(t *testing.T, data string) (SceneDoc, error) {
	t.Helper()
	root := t.TempDir()
	dir := filepath.Join(root, "scenes", "test")
	var header struct {
		Revision int `json:"revision"`
	}
	_ = json.Unmarshal([]byte(data), &header)
	rev := max(header.Revision, 1)
	meta, err := json.Marshal(SceneMeta{ID: "test", Revision: rev})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for file, content := range map[string]string{"meta.json": string(meta), RevisionFile(rev): data} {
		if err := os.WriteFile(filepath.Join(dir, file), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	got, err := NewService(root).Get("test")
	return got.Doc, err
}

// 使用同一份公开夹具。单仓检出时仍运行下方独立契约测试。
func TestPumpStationFixture(t *testing.T) {
	path := filepath.Join("..", "..", "..", "insight-data", "fixtures", "pump-station", "scene.json")
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		t.Skip("跨仓测试需要相邻的 insight-data/fixtures/pump-station")
	}
	if err != nil {
		t.Fatal(err)
	}
	doc, err := readDoc(t, string(data))
	if err != nil {
		t.Fatal(err)
	}
	checkJSON(t, doc, string(data))
}

func checkJSON(t *testing.T, doc SceneDoc, data string) {
	t.Helper()
	b, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	var got, want any
	if json.Unmarshal(b, &got) != nil || json.Unmarshal([]byte(data), &want) != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("读写后文档变化: %s", b)
	}
}

func TestAnchoredLabel(t *testing.T) {
	label := `"label":{"anchorId":"out","text":"循环泵 01","offset":[-1,2,0]},`
	data := strings.Replace(connected, `"id":"a"`, label+`"id":"a"`, 1)
	data = strings.Replace(data, `"points":`, `"orthogonal":true,"points":`, 1)
	doc, err := readDoc(t, data)
	if err != nil {
		t.Fatal(err)
	}
	checkJSON(t, doc, data)
	for _, tc := range []struct{ from, to, issue string }{
		{`"anchorId":"out","text"`, `"anchorId":"gone","text"`, "gone"},
		{`"循环泵 01"`, `"   "`, "text"},
		{`,"offset":[-1,2,0]`, "", "offset"},
		{`"id":"line"`, label + `"id":"line"`, "label"},
	} {
		if _, err := readDoc(t, strings.Replace(data, tc.from, tc.to, 1)); err == nil || !strings.Contains(err.Error(), tc.issue) {
			t.Errorf("期望 %q, 得到 %v", tc.issue, err)
		}
	}
}

// 管在设备前面，两个设备共享同一修订，且显示名可重复。
const connected = `{
  "version":"1.1","project":"test","revision":2,"unit":"m",
  "assets":[{"id":"m","revision":1,"anchors":[{"id":"out","position":[0,1,0],"direction":[1,0,0]}]}],
  "specs":[{"id":"s","revision":3,"fields":["running"]}],
  "twins":[
    {"id":"line","name":"L","component":"flowline","type":"flowline",
     "transform":{"p":[0,0,0],"r":[0,0,0],"s":[1,1,1]},
     "start":{"twinId":"a","anchorId":"out"},"end":{"twinId":"b","anchorId":"out"},
     "line":{"points":[[0,1,0],[1,1,0]],"width":0.1,"speed":1,"period":1,"color":"#ffffff"}},
    {"id":"a","name":"P","component":"model","type":"pump","assetId":"m",
     "transform":{"p":[0,0,0],"r":[0,0,0],"s":[1,1,1]},
     "bindings":[{"spec":"s","role":"station","when":{"field":"running","op":"eq","value":false}}]},
    {"id":"b","name":"P","component":"model","type":"pump","assetId":"m",
     "transform":{"p":[1,0,0],"r":[0,0,0],"s":[1,1,1]}}
  ]}`

func TestForwardReferences(t *testing.T) {
	doc, err := readDoc(t, connected)
	if err != nil {
		t.Fatal(err)
	}
	checkJSON(t, doc, connected)
}

func TestReadSharedStudioScene(t *testing.T) {
	data := strings.Replace(connected, `"twins":`, `"views":[{"name":"评审","camera":{"position":[1,2,3],"target":[0,0,0],"fov":45}}],"layers":[{"name":"泵组","hidden":true,"locked":true}],"twins":`, 1)
	data = strings.Replace(data, `"id":"a"`, `"id":"a","group":"一组","layer":"泵组"`, 1)
	data = strings.Replace(data, `"end":{"twinId":"b","anchorId":"out"}`, `"pending":["end"]`, 1)
	doc, err := readDoc(t, data)
	if err != nil {
		t.Fatal(err)
	}
	checkJSON(t, doc, strings.Replace(connected, `,"end":{"twinId":"b","anchorId":"out"}`, "", 1))
	for _, key := range []string{`"hidden":true`, `"group":"一组"`} {
		if _, err := readDoc(t, strings.Replace(data, key, `"unknown":true`, 1)); err == nil {
			t.Fatalf("不应放宽未知字段检查: %s", key)
		}
	}
}

func TestInvalidReferences(t *testing.T) {
	for _, tc := range []struct{ name, from, to, location, issue string }{
		{"version", `"1.1"`, `"9.0"`, "version", "9.0"},
		{"obsolete version", `"1.1"`, `"1.0"`, "version", "1.1"},
		{"revision", `"revision":2`, `"revision":0`, "revision", "0"},
		{"unit", `"unit":"m"`, `"unit":"cm"`, "unit", "cm"},
		{"empty ID", `"id":"b"`, `"id":" "`, "twins[2]", "id"},
		{"duplicate twin", `"id":"b"`, `"id":"a"`, "twins[2]", "重复"},
		{"duplicate asset", `"assets":[`, `"assets":[{"id":"M","revision":2},`, "assets[1]", "重复"},
		{"duplicate anchor", `"anchors":[`, `"anchors":[{"id":"out","position":[0,0,0],"direction":[1,0,0]},`, "anchors[1]", "重复"},
		{"duplicate spec", `"specs":[`, `"specs":[{"id":"s","revision":1,"fields":["x"]},`, "specs[1]", "重复"},
		{"asset revision", `"revision":1`, `"revision":-1`, "assets[0]", "revision"},
		{"asset", `"assetId":"m"`, `"assetId":"ghost"`, "twins[1]", "ghost"},
		{"missing asset", `"assetId":"m"`, `"assetId":""`, "twins[1]", "assetId"},
		{"component", `"component":"model"`, `"component":"other"`, "twins[1]", "other"},
		{"flow mismatch", `"component":"flowline"`, `"component":"flowpipe"`, "twins[0]", "flowpipe"},
		{"missing end twin", `"twinId":"b"`, `"twinId":"missing"`, "end", "missing"},
		{"anchor", `"anchorId":"out"`, `"anchorId":"absent"`, "start", "absent"},
		{"spec", `"spec":"s"`, `"spec":"unknown"`, "bindings[0]", "unknown"},
		{"field", `"field":"running"`, `"field":"unknown"`, "when.field", "unknown"},
		{"direction", `"direction":[1,0,0]`, `"direction":[0,0,0]`, "anchors[0]", "direction"},
		{"camera", `"unit":"m"`, `"unit":"m","camera":{"position":[1,2,3],"target":[0,0,0],"fov":190}`, "camera", "fov"},
		{"vector", `"position":[0,1,0]`, `"position":[0,1]`, "Vec3", "3"},
		{"missing position", `"position":[0,1,0],`, "", "anchors[0]", "position"},
		{"missing target", `"unit":"m"`, `"unit":"m","camera":{"position":[4,2,1],"fov":45}`, "camera", "target"},
		{"missing fields", `"fields":["running"]`, `"fields":null`, "specs[0]", "fields"},
		{"null version", `"1.1"`, `null`, "version", "1.1"},
		{"model type", `"type":"pump"`, `"type":""`, "twins[1]", "type"},
		{"flow as endpoint", `"twinId":"a"`, `"twinId":"line"`, "start", "line"},
		{"duplicate field", `["running"]`, `["running","running"]`, "fields[1]", "重复"},
		{"unknown role", `"role":"station"`, `"role":"invalid"`, "role", "invalid"},
		{"unknown operator", `"op":"eq"`, `"op":"error"`, "when.op", "error"},
		{"missing value", `"value":false`, `"value":null`, "bindings[0]", "when.value"},
		{"zero scale", `"s":[1,1,1]`, `"s":[1,0,1]`, "twins[0]", "transform.s"},
		{"multiple paths", `"line":{`, `"pipe":{},"line":{`, "twins[0]", "flowline"},
		{"camera at target", `"unit":"m"`, `"unit":"m","camera":{"position":[1,2,3],"target":[1,2,3],"fov":45}`, "camera", "target"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data := strings.Replace(connected, tc.from, tc.to, 1)
			if data == connected {
				t.Fatal("用例未替换")
			}
			if _, err := readDoc(t, data); err == nil || !strings.Contains(err.Error(), tc.location) || !strings.Contains(err.Error(), tc.issue) {
				t.Fatalf("应定位 %s / %s，得到 %v", tc.location, tc.issue, err)
			}
		})
	}
}

func TestRejectObsoleteScene(t *testing.T) {
	for _, data := range []string{
		`{"version":"1.0","twins":[{"id":"pump","asset":"m"}]}`,
		`{"twins":[]}`,
	} {
		if _, err := readDoc(t, data); err == nil || !strings.Contains(err.Error(), "version") || !strings.Contains(err.Error(), "1.1") {
			t.Errorf("应拒绝旧文档并提示当前版本: %v", err)
		}
	}
	for _, replacement := range []string{`"asset":"m"`, `"assetId":"m","asset":"m"`} {
		data := strings.Replace(connected, `"assetId":"m"`, replacement, 1)
		var doc SceneDoc
		if err := json.Unmarshal([]byte(data), &doc); err == nil || !strings.Contains(err.Error(), "asset") {
			t.Errorf("解码时应拒绝废弃字段 asset: %v", err)
		}
	}
}
