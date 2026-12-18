package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 命中顶层 dataRoot 键时行级替换，注释与无关行保留。
func TestWriteDataRootReplace(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config.yaml")
	initial := "# 头注释\ndataRoot: \"old\"\n# 其他说明\n"
	if err := os.WriteFile(p, []byte(initial), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := WriteDataRoot(p, `D:\lib`); err != nil {
		t.Fatalf("WriteDataRoot 失败: %v", err)
	}
	b, _ := os.ReadFile(p)
	content := string(b)
	if yamlValue(content, "dataRoot") != `D:\lib` {
		t.Errorf("dataRoot 读回错误: %q\n%s", yamlValue(content, "dataRoot"), content)
	}
	if !strings.Contains(content, "# 头注释") || !strings.Contains(content, "# 其他说明") {
		t.Errorf("注释丢失:\n%s", content)
	}
	if strings.Count(content, "dataRoot:") != 1 {
		t.Errorf("应只有一个 dataRoot 键:\n%s", content)
	}
}

// 全注释文件（仓库模板现状）：键追加到末尾且不误改注释行。
func TestWriteDataRootAppend(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config.yaml")
	initial := "# Insight Studio 配置\n# dataRoot: 数据根目录。\n#   留空则自动查找。\n"
	if err := os.WriteFile(p, []byte(initial), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := WriteDataRoot(p, ""); err != nil {
		t.Fatalf("WriteDataRoot 失败: %v", err)
	}
	b, _ := os.ReadFile(p)
	content := string(b)
	if yamlValue(content, "dataRoot") != "" {
		t.Errorf("空值读回应仍为自动定位:\n%s", content)
	}
	if !strings.Contains(content, "# dataRoot: 数据根目录。") {
		t.Errorf("注释被改动:\n%s", content)
	}
}

// 文件不存在时新建；含特殊字符（反斜杠、单引号）时正确编码并往返。
func TestWriteDataRootNewFile(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config.yaml")
	if err := WriteDataRoot(p, `D:\a'b`); err != nil {
		t.Fatalf("WriteDataRoot 失败: %v", err)
	}
	b, _ := os.ReadFile(p)
	if got := yamlValue(string(b), "dataRoot"); got != `D:\a'b` {
		t.Errorf("特殊字符读回错误: %q", got)
	}
	if !strings.HasSuffix(string(b), "\n") {
		t.Error("文件应以换行结尾")
	}
}

// 空值写回后再覆盖为显式路径，两次往返一致。
func TestWriteDataRootOverwrite(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config.yaml")
	if err := WriteDataRoot(p, ""); err != nil {
		t.Fatal(err)
	}
	if err := WriteDataRoot(p, `D:\new`); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(p)
	if got := yamlValue(string(b), "dataRoot"); got != `D:\new` {
		t.Errorf("二次写入错误: %q", got)
	}
	if strings.Count(string(b), "dataRoot: '") != 1 {
		t.Errorf("应替换而非追加:\n%s", string(b))
	}
}

func TestDataRootWithHash(t *testing.T) {
	for _, line := range []string{"dataRoot: 泵站#1 # 路径", "dataRoot: '泵站#1' # 路径", `dataRoot: "泵站#1" # 路径`} {
		if got := yamlValue(line, "dataRoot"); got != "泵站#1" {
			t.Fatalf("%q 读取为 %q", line, got)
		}
	}
	path := filepath.Join(t.TempDir(), "config.yaml")
	root := filepath.Join(t.TempDir(), "泵站 #1 '项目'")
	if err := WriteDataRoot(path, root); err != nil {
		t.Fatal(err)
	}
	if got := yamlValue(readFile(path), "dataRoot"); got != root {
		t.Fatalf("重启后读取 %q，期望 %q", got, root)
	}
}
