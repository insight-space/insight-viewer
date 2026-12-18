package sceneport

import (
	"encoding/binary"
	"strings"
	"testing"
)

// 保持容器长度和场景可读，仅替换一处 JSON。摘要和 CRC 都会随测试包重算。
func editGLB(t *testing.T, from, to string) string {
	t.Helper()
	b := []byte(triangle(t))
	le := binary.LittleEndian
	end := 20 + int(le.Uint32(b[12:]))
	raw := strings.Replace(string(b[20:end]), from, to, 1)
	if raw == string(b[20:end]) {
		t.Fatal("未修改夹具")
	}
	for len(raw)%4 != 0 {
		raw += " "
	}
	out := append([]byte(nil), b[:20]...)
	out = append(out, raw...)
	out = append(out, b[end:]...)
	le.PutUint32(out[8:], uint32(len(out)))
	le.PutUint32(out[12:], uint32(len(raw)))
	return string(out)
}

func TestDisplayGLB(t *testing.T) {
	for _, tc := range []struct{ name, from, to string }{
		{"external", `"byteLength":36`, `"byteLength":36,"uri":"outside.bin"`},
		{"external image", `"scene":0`, `"scene":0,"images":[{"uri":"outside.png"}]`},
		{"broken material", `"attributes":`, `"material":0,"attributes":`},
		{"missing texture", `"scene":0`, `"scene":0,"materials":[{"emissiveTexture":{"index":0}}]`},
		{"cycle", `"mesh":0`, `"mesh":0,"children":[0]`},
		{"unsupported extension", `"scene":0`, `"scene":0,"extensionsRequired":["unsupported"]`},
		{"oversized accessor", `"count":3`, `"count":2000000000`},
		{"source path", `"mesh":0`, `"mesh":0,"name":"D:/private/part"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			entries := testEntries(t)
			entries[5].body = editGLB(t, tc.from, tc.to)
			updateFileList(t, entries)
			assertRejected(t, t.TempDir(), packEntries(t, entries), "model.glb")
		})
	}
	input := editGLB(t, `"mesh":0`, `"mesh":0,"extras":{"prompt":"private","sculta":{"script":"private","watertight":true}}`)
	output, err := displayGLB([]byte(input))
	if err != nil || strings.Contains(string(output), "private") || !strings.Contains(string(output), `"watertight":true`) {
		t.Fatalf("GLB 制作信息清理或实例标记有误: %v", err)
	}
}
