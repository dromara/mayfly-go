package api

import (
	"sync"
)

type deletePermissionRegistry struct {
	codes map[uint64]map[string]bool
}

func (r *deletePermissionRegistry) SaveCodes(userId uint64, codes []string) {
	if r.codes[userId] == nil {
		r.codes[userId] = make(map[string]bool)
	}
	for _, code := range codes {
		r.codes[userId][code] = true
	}
}

func (r *deletePermissionRegistry) HasCode(userId uint64, code string) bool {
	return r.codes[userId][code]
}

func (r *deletePermissionRegistry) Remove(userId uint64) {
	delete(r.codes, userId)
}

var installDeletePermissionHandlerOnce sync.Once
