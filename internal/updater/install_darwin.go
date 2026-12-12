//go:build darwin

package updater

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
)

func isExeDirWritable() bool {
	return true
}

// CleanupOldBinaries is a no-op on macOS; the detached update script cleans up staging files.
func CleanupOldBinaries() {}

func installPlatform(ctx context.Context, assetPath, assetName string) (bool, error) {
	if !strings.HasSuffix(strings.ToLower(assetName), ".dmg") {
		return false, fmt.Errorf("不支持的 macOS 更新包格式：%s", assetName)
	}

	exePath, err := os.Executable()
	if err != nil {
		return false, fmt.Errorf("定位当前程序路径失败：%w", err)
	}
	if resolved, rErr := filepath.EvalSymlinks(exePath); rErr == nil && resolved != "" {
		exePath = resolved
	}

	appBundle := findAppBundle(exePath)
	if appBundle == "" || !isDirWritable(filepath.Dir(appBundle)) || !isDirWritable(appBundle) {
		if err := exec.Command("/usr/bin/open", assetPath).Start(); err != nil {
			return false, fmt.Errorf("打开更新磁盘映像失败：%w", err)
		}
		return false, nil
	}

	tmpMount, err := os.MkdirTemp("", "nelan-dmg-*")
	if err != nil {
		return false, fmt.Errorf("创建临时挂载点失败：%w", err)
	}
	defer func() {
		_ = os.RemoveAll(tmpMount)
	}()

	attachCmd := exec.CommandContext(ctx, "/usr/bin/hdiutil", "attach", "-nobrowse", "-readonly", "-mountpoint", tmpMount, assetPath)
	if out, err := attachCmd.CombinedOutput(); err != nil {
		return false, fmt.Errorf("挂载更新镜像失败：%w (%s)", err, strings.TrimSpace(string(out)))
	}

	detached := false
	detach := func() {
		if detached {
			return
		}
		detached = true
		_ = exec.Command("/usr/bin/hdiutil", "detach", "-force", tmpMount).Run()
	}
	defer detach()

	srcApp, err := findAppInDir(tmpMount)
	if err != nil {
		return false, err
	}

	stagingDir, err := os.MkdirTemp(filepath.Dir(appBundle), ".nelan-update-*")
	if err != nil {
		return false, fmt.Errorf("创建更新暂存目录失败：%w", err)
	}
	stagedApp := filepath.Join(stagingDir, filepath.Base(appBundle))

	dittoCmd := exec.CommandContext(ctx, "/usr/bin/ditto", srcApp, stagedApp)
	if out, err := dittoCmd.CombinedOutput(); err != nil {
		_ = os.RemoveAll(stagingDir)
		return false, fmt.Errorf("复制新版应用失败：%w (%s)", err, strings.TrimSpace(string(out)))
	}

	detach()

	if err := spawnDarwinRelaunch(os.Getpid(), appBundle, stagedApp, stagingDir); err != nil {
		_ = os.RemoveAll(stagingDir)
		return false, fmt.Errorf("启动更新安装脚本失败：%w", err)
	}
	return true, nil
}

func findAppBundle(exePath string) string {
	dir := filepath.Dir(exePath)
	if filepath.Base(dir) != "MacOS" {
		return ""
	}
	contentsDir := filepath.Dir(dir)
	if filepath.Base(contentsDir) != "Contents" {
		return ""
	}
	bundleDir := filepath.Dir(contentsDir)
	if !strings.HasSuffix(bundleDir, ".app") {
		return ""
	}
	return bundleDir
}

func isDirWritable(dir string) bool {
	f, err := os.CreateTemp(dir, ".nelan-write-check-*")
	if err != nil {
		return false
	}
	name := f.Name()
	_ = f.Close()
	_ = os.Remove(name)
	return true
}

func findAppInDir(dir string) (string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", fmt.Errorf("读取更新镜像内容失败：%w", err)
	}
	for _, entry := range entries {
		if entry.IsDir() && strings.HasSuffix(entry.Name(), ".app") {
			return filepath.Join(dir, entry.Name()), nil
		}
	}
	return "", fmt.Errorf("更新镜像中未找到 .app 应用包")
}

func spawnDarwinRelaunch(pid int, targetApp, stagedApp, stagingDir string) error {
	const script = `
pid="$1"
target="$2"
staged="$3"
staging="$4"
backup="${target}.old-${pid}"
while kill -0 "$pid" 2>/dev/null; do
  sleep 0.2
done
if mv "$target" "$backup" && mv "$staged" "$target"; then
  rm -rf "$backup" "$staging"
  /usr/bin/open "$target"
else
  if [ -e "$backup" ] && [ ! -e "$target" ]; then
    mv "$backup" "$target"
  fi
  rm -rf "$staging"
fi
`
	cmd := exec.Command("/bin/sh", "-c", script, "nelan-updater", strconv.Itoa(pid), targetApp, stagedApp, stagingDir)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	return cmd.Start()
}
