package tools

import "strings"

func FilePathDirForWin(path string) string {
	if path == "" {
		return ""
	}
	s_path := strings.Split(path, "\\")
	s_path = s_path[:len(s_path)-1]
	newpath := ""
	n := 0
	for _, i := range s_path {
		if n < len(s_path)-1 {
			newpath = newpath + i + "\\"
		} else {
			newpath = newpath + i
		}
		n++
	}
	return newpath
}
