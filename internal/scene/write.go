package scene

import "sync"

var writes sync.Mutex

// LockWrites 串行化场景保存、删除和展示包的最终提交。读取仍由 meta.json 选择修订。
func LockWrites() func() {
	writes.Lock()
	return writes.Unlock
}
