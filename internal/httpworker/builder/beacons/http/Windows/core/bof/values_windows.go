//go:build windows

package bof

import "sync"

var (
	valueMu sync.Mutex
	values  = make(map[string]uintptr)
)

func addValue(keyPtr, value uintptr) uintptr {
	key := cString(keyPtr, 1024)
	valueMu.Lock()
	values[key] = value
	valueMu.Unlock()
	return 0
}

func getValue(keyPtr uintptr) uintptr {
	key := cString(keyPtr, 1024)
	valueMu.Lock()
	defer valueMu.Unlock()
	return values[key]
}

func removeValue(keyPtr uintptr) uintptr {
	key := cString(keyPtr, 1024)
	valueMu.Lock()
	delete(values, key)
	valueMu.Unlock()
	return 0
}
