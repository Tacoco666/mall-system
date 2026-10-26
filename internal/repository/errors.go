package repository

import (
	"errors"

	"gorm.io/gorm"
)

// 这两个是 repository 层对外的「哨兵错误」。
//
// 为什么要多这一层？因为 service 不应该 import gorm。
// 如果 service 里写 `if errors.Is(err, gorm.ErrRecordNotFound)`，
// 那明天换 SQLite、后天换 MongoDB，业务代码全得改。
// 让 repository 负责「把 ORM 的错误翻译成业务能理解的错误」，
// 这条边界能让上层对存储实现完全无感。
var (
	ErrNotFound  = errors.New("记录不存在")
	ErrDuplicate = errors.New("唯一键冲突")
)

// translate 统一把 GORM 的错误翻译成本层错误。每个方法 return 之前都要过一遍。
func translate(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, gorm.ErrRecordNotFound):
		return ErrNotFound
	case errors.Is(err, gorm.ErrDuplicatedKey):
		return ErrDuplicate
	default:
		return err
	}
}
