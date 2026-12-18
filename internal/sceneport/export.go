package sceneport

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// PackagePath 返回实际写入路径，供原生保存对话框反馈。
func PackagePath(dest string) string {
	if !strings.EqualFold(filepath.Ext(dest), Ext) {
		return dest + Ext
	}
	return dest
}

// Export 在目标目录写临时包，ZIP 和输出文件都成功关闭后才替换旧包。
func (s *Service) Export(sceneID, destPath string) (int, error) {
	if !validID(sceneID) {
		return 0, fmt.Errorf("非法场景 ID %q", sceneID)
	}
	destPath = PackagePath(destPath)
	dir := filepath.Dir(destPath)
	outDir, err := os.Stat(dir)
	if err != nil {
		return 0, err
	}
	tmp, err := os.CreateTemp(dir, ".iscene-*.tmp")
	if err != nil {
		return 0, err
	}
	n, err := s.writePackage(sceneID, outDir, tmp)
	if err == nil {
		err = verifyPackage(tmp.Name(), dir, nil)
	}
	if err == nil {
		err = os.Rename(tmp.Name(), destPath)
	}
	if err != nil {
		return 0, errors.Join(err, os.Remove(tmp.Name()))
	}
	return n, nil
}

func (s *Service) writePackage(sceneID string, outDir os.FileInfo, out io.WriteCloser) (n int, err error) {
	zw := zip.NewWriter(out)
	defer func() {
		// ZIP 的中央目录在 Close 时写入，此时仍可能触发磁盘写入错误。
		err = errors.Join(err, zw.Close(), out.Close())
		if err != nil {
			n = 0
		}
	}()

	var files []FileInfo
	var total int64
	mf, err := dependencies(s.dataRoot, sceneID, outDir, func(name string, data []byte) error {
		total += int64(len(data))
		if len(files)+2 > maxFiles || total > maxTotal || int64(len(data)) > fileLimit(name) {
			return fmt.Errorf("展示包文件数量或容量超限: %s", name)
		}
		entry, err := zw.Create(name)
		if err != nil {
			return err
		}
		info, err := copyAndHash(name, entry, bytes.NewReader(data))
		if err != nil {
			return err
		}
		files = append(files, info)
		return nil
	})
	if err != nil {
		return 0, err
	}
	mf.Files = files
	entry, err := zw.Create("manifest.json")
	if err != nil {
		return 0, err
	}
	return len(mf.Models), json.NewEncoder(entry).Encode(mf)
}
