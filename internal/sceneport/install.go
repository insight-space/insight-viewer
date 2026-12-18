package sceneport

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"insight/viewer/internal/scene"
)

// 同一进程中提交串行化，避免两个导入或导入与保存交错检查、提交。
func install(root, stage string, dirs []packageDir) error {
	unlock := scene.LockWrites()
	defer unlock()
	var pending []string
	var activate string
	for i, dir := range dirs {
		dest := filepath.Join(root, dir.rel)
		if _, err := directoryExists(filepath.Dir(dest)); err != nil {
			return err
		}
		exists, err := directoryExists(dest)
		if err != nil {
			return err
		}
		if !exists {
			pending = append(pending, dir.rel)
			continue
		}

		if i == len(dirs)-1 {
			// 既有项目的 meta.json 是唯一激活点。旧修订始终保留。
			id := filepath.Base(dir.rel)
			rel := filepath.ToSlash(dir.rel) + "/meta.json"
			current, err := readLocal(root, rel, maxJSON)
			if err != nil {
				return err
			}
			old, err := sceneMeta(current, id)
			if err != nil {
				return err
			}
			next, err := readLocal(stage, rel, maxJSON)
			if err != nil {
				return err
			}
			meta, err := sceneMeta(next, id)
			if err != nil {
				return err
			}
			if meta.Revision < old.Revision {
				return fmt.Errorf("修订 %d 低于已激活修订 %d", meta.Revision, old.Revision)
			}
			if meta.Revision > old.Revision {
				// 断电后下一修订可能已就位。只复用逐字节相同的副本。
				doc := dir.files[0]
				path := filepath.Join(dir.rel, doc.Path)
				if _, err := os.Lstat(filepath.Join(root, path)); errors.Is(err, os.ErrNotExist) {
					pending = append(pending, path)
				} else if err := checkInstalled(root, dir.rel, doc); err != nil {
					return err
				}
				receipt := filepath.Join(dir.rel, receiptName(meta.Revision))
				if _, err := os.Lstat(filepath.Join(root, receipt)); errors.Is(err, os.ErrNotExist) {
					pending = append(pending, receipt)
				} else {
					want, err := readLocal(stage, filepath.ToSlash(receipt), maxJSON)
					if err != nil {
						return err
					}
					existing, err := readLocal(root, filepath.ToSlash(receipt), maxJSON)
					if err != nil {
						return err
					}
					if !bytes.Equal(existing, want) {
						return fmt.Errorf("目标交付记录冲突: %s", receipt)
					}
				}
				activate = filepath.FromSlash(rel)
				continue
			}
		}
		for _, f := range dir.files {
			if err := checkInstalled(root, dir.rel, f); err != nil {
				return err
			}
		}
	}
	return publish(root, stage, pending, activate)
}

// 只移动本次新增的文件或目录。重命名失败时按逆序撤销，已有文件不参与回滚。
func publish(root, stage string, pending []string, activate string) (err error) {
	var created, moved []string
	defer func() {
		if err == nil {
			return
		}
		for i := len(moved) - 1; i >= 0; i-- {
			rel := moved[i]
			err = errors.Join(err, os.Rename(filepath.Join(root, rel), filepath.Join(stage, rel)))
		}
		for i := len(created) - 1; i >= 0; i-- {
			err = errors.Join(err, os.Remove(created[i]))
		}
	}()
	for _, rel := range pending {
		dest := filepath.Join(root, rel)
		parent := filepath.Dir(dest)
		if e := os.Mkdir(parent, 0755); e == nil {
			created = append(created, parent)
		} else if !errors.Is(e, os.ErrExist) {
			return e
		}
		if e := os.Rename(filepath.Join(stage, rel), dest); e != nil {
			return fmt.Errorf("安装 %s 失败: %w", rel, e)
		}
		moved = append(moved, rel)
	}
	if activate != "" {
		if err = os.Rename(filepath.Join(stage, activate), filepath.Join(root, activate)); err != nil {
			return fmt.Errorf("激活 %s 失败: %w", activate, err)
		}
	}
	return nil
}
