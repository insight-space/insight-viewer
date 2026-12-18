package config

import (
	"os"
	"path/filepath"
	"strings"
)

// Config 应用配置（studio/config.yaml）
type Config struct {
	// DataRoot 数据根目录（models/ 与 scenes/ 的父目录）；
	// 空则自动向上查找工作区共享 data/ 目录
	DataRoot string
}

// Load 查找并解析 config.yaml：依次从可执行文件目录、当前工作目录向上查找，
// 未找到时返回零值配置
func Load() Config {
	for _, base := range searchBases() {
		p := findUp(base, "config.yaml")
		if p == "" {
			continue
		}
		var cfg Config
		cfg.DataRoot = yamlValue(readFile(p), "dataRoot")
		if cfg.DataRoot != "" && !filepath.IsAbs(cfg.DataRoot) {
			// 相对路径以 config.yaml 所在目录为基准
			cfg.DataRoot = filepath.Join(filepath.Dir(p), cfg.DataRoot)
		}
		return cfg
	}
	return Config{}
}

// ResolveDataRoot 确定 dataRoot：显式路径优先；
// 否则从可执行文件目录、当前工作目录向上查找名为 insight-data 且含 models/scenes 子目录的目录；
// 找不到则在可执行文件旁建 ./insight-data
func ResolveDataRoot(explicit string) (string, error) {
	if explicit != "" {
		return filepath.Clean(explicit), nil
	}
	for _, base := range searchBases() {
		if d := findDataDir(base); d != "" {
			return d, nil
		}
	}
	fallback := "insight-data"
	if exe, err := os.Executable(); err == nil {
		fallback = filepath.Join(filepath.Dir(exe), "insight-data")
	}
	for _, sub := range []string{"models", "scenes"} {
		if err := os.MkdirAll(filepath.Join(fallback, sub), 0o755); err != nil {
			return "", err
		}
	}
	return fallback, nil
}

// SavePath 确定写回路径：优先 Load 命中的 config.yaml；否则建在可执行文件旁（兜底当前目录）。
func SavePath() string {
	for _, base := range searchBases() {
		if p := findUp(base, "config.yaml"); p != "" {
			return p
		}
	}
	if exe, err := os.Executable(); err == nil {
		return filepath.Join(filepath.Dir(exe), "config.yaml")
	}
	return "config.yaml"
}

// SaveDataRoot 将 dataRoot 写回 SavePath() 处的 config.yaml（原始配置值，空 = 自动定位）。
func SaveDataRoot(dataRoot string) error {
	return WriteDataRoot(SavePath(), dataRoot)
}

// WriteDataRoot 将顶层 dataRoot 键写入指定 config.yaml：命中则行级替换、保留其余行与注释；
// 未命中或文件不存在时在末尾追加。
func WriteDataRoot(path, dataRoot string) error {
	value := "'" + strings.ReplaceAll(dataRoot, "'", "''") + "'"
	var lines []string
	if b, err := os.ReadFile(path); err == nil {
		lines = strings.Split(strings.TrimSuffix(string(b), "\n"), "\n")
	} else if !os.IsNotExist(err) {
		return err
	}
	out := make([]string, 0, len(lines)+1)
	found := false
	for _, line := range lines {
		if !found && !isIndented(line) {
			if key, ok := topKeyOf(line); ok && key == "dataRoot" {
				out = append(out, "dataRoot: "+value)
				found = true
				continue
			}
		}
		out = append(out, line)
	}
	if !found {
		out = append(out, "dataRoot: "+value)
	}
	return os.WriteFile(path, []byte(strings.Join(out, "\n")+"\n"), 0o644)
}

// isIndented 行首是否为空白（非顶层行）。
func isIndented(line string) bool {
	return strings.HasPrefix(line, " ") || strings.HasPrefix(line, "\t")
}

// topKeyOf 解析非缩进行：返回顶层键名（注释/空行/列表行 ok=false）。
func topKeyOf(line string) (key string, ok bool) {
	trimmed := strings.TrimSpace(line)
	if trimmed == "" || strings.HasPrefix(trimmed, "#") {
		return "", false
	}
	key, _, found := strings.Cut(trimmed, ":")
	if !found || key == "" || strings.ContainsAny(key, " \t") {
		return "", false
	}
	return key, true
}

func searchBases() []string {
	var bases []string
	if exe, err := os.Executable(); err == nil {
		bases = append(bases, filepath.Dir(exe))
	}
	if wd, err := os.Getwd(); err == nil {
		bases = append(bases, wd)
	}
	return bases
}

// findUp 从 base 向上逐级查找名为 name 的文件
func findUp(base, name string) string {
	dir := base
	for {
		p := filepath.Join(dir, name)
		if fi, err := os.Stat(p); err == nil && !fi.IsDir() {
			return p
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return ""
		}
		dir = parent
	}
}

// findDataDir 从 base 向上逐级查找名为 insight-data 且含 models/scenes 子目录的目录
func findDataDir(base string) string {
	dir := base
	for {
		cand := filepath.Join(dir, "insight-data")
		if hasSubdir(cand, "models") && hasSubdir(cand, "scenes") {
			return cand
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return ""
		}
		dir = parent
	}
}

func hasSubdir(dir, sub string) bool {
	fi, err := os.Stat(filepath.Join(dir, sub))
	return err == nil && fi.IsDir()
}

func readFile(p string) string {
	b, err := os.ReadFile(p)
	if err != nil {
		return ""
	}
	return string(b)
}

// yamlValue 取顶层简单键值（仅覆盖本应用 config.yaml 的平面结构，足够用）
func yamlValue(content, key string) string {
	for _, line := range strings.Split(content, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, ":")
		if !ok || strings.TrimSpace(k) != key {
			continue
		}
		return parseScalar(v)
	}
	return ""
}

// parseScalar 识别引号外的注释，保留路径内的 # 和转义单引号。
func parseScalar(val string) string {
	val = strings.TrimSpace(val)
	if len(val) == 0 {
		return ""
	}
	quote := val[0]
	if quote != '\'' && quote != '"' {
		for i, c := range val {
			if c == '#' && (i == 0 || val[i-1] == ' ' || val[i-1] == '\t') {
				return strings.TrimSpace(val[:i])
			}
		}
		return val
	}
	for i := 1; i < len(val); i++ {
		if val[i] != quote {
			continue
		}
		if quote == '"' {
			return val[1:i]
		}
		if i+1 < len(val) && val[i+1] == '\'' {
			i++
			continue
		}
		return strings.ReplaceAll(val[1:i], "''", "'")
	}
	return val
}
