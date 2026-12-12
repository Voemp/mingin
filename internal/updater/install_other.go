//go:build !windows && !darwin

package updater

import (
	"context"
	"fmt"
	"runtime"
)

func isExeDirWritable() bool {
	return false
}

// CleanupOldBinaries is a no-op on platforms other than Windows.
func CleanupOldBinaries() {}

func installPlatform(_ context.Context, _, _ string) (bool, error) {
	return false, fmt.Errorf("当前平台 %s/%s 暂不支持应用内自动安装更新", runtime.GOOS, runtime.GOARCH)
}
