package util

import (
	"github.com/pborman/uuid"
)

func CreateUUID() string {
	// 生成随机UUID
	newuuid := uuid.NewRandom()
	// 格式化UUID为字符串
	uuidStr := newuuid.String()
	return uuidStr
}
