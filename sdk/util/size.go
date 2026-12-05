package util

import (
	"fmt"
	"math"
)

func FormatFileSize(size int64) string {
	const unit = 1024
	if size < unit {
		return fmt.Sprintf("%d B", size)
	}
	exp := int(math.Floor(math.Log(float64(size)) / math.Log(float64(unit))))
	div := int64(math.Pow(float64(unit), float64(exp)))
	fileSizeFloat := float64(size) / float64(div)
	fileSize := math.Round(fileSizeFloat*100) / 100
	unitStr := " KMGTPE"[exp]
	return fmt.Sprintf("%.2f %cB", fileSize, unitStr)
}
