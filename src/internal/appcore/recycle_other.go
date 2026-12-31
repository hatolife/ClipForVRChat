//go:build !windows

package appcore

import "fmt"

func moveToRecycleBin(_ string, _ func() bool) error {
	return fmt.Errorf("Photo原本のごみ箱への移動はWindows専用です")
}
