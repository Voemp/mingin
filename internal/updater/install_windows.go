//go:build windows

package updater

import (
	"archive/zip"
	"context"
	"encoding/base64"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"unicode/utf16"

	"golang.org/x/sys/windows"
)

func resolvedExecutablePath() (string, error) {
	exePath, err := os.Executable()
	if err != nil {
		return "", err
	}
	if resolved, err := filepath.EvalSymlinks(exePath); err == nil && resolved != "" {
		return resolved, nil
	}
	return exePath, nil
}

func isExeDirWritable() bool {
	exePath, err := resolvedExecutablePath()
	if err != nil {
		return false
	}
	f, err := os.CreateTemp(filepath.Dir(exePath), ".nelan-write-check-*")
	if err != nil {
		return false
	}
	name := f.Name()
	_ = f.Close()
	_ = os.Remove(name)
	return true
}

// CleanupOldBinaries removes leftover .old-<pid> executable backups from previous
// in-place Windows updates.
func CleanupOldBinaries() {
	exePath, err := resolvedExecutablePath()
	if err != nil {
		return
	}
	dir := filepath.Dir(exePath)
	prefix := "." + filepath.Base(exePath) + ".old-"
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, entry := range entries {
		if !entry.IsDir() && strings.HasPrefix(entry.Name(), prefix) {
			_ = os.Remove(filepath.Join(dir, entry.Name()))
		}
	}
}

func installPlatform(_ context.Context, assetPath, assetName string) (bool, error) {
	lower := strings.ToLower(assetName)
	switch {
	case strings.HasSuffix(lower, ".zip"):
		return installWindowsZip(assetPath)
	case strings.HasSuffix(lower, ".exe"):
		return installWindowsSetup(assetPath)
	default:
		return false, fmt.Errorf("不支持的 Windows 更新包格式：%s", assetName)
	}
}

func installWindowsSetup(assetPath string) (bool, error) {
	cmd := exec.Command(assetPath)
	cmd.SysProcAttr = &syscall.SysProcAttr{
		CreationFlags: windows.CREATE_NEW_PROCESS_GROUP | windows.DETACHED_PROCESS,
	}
	if err := cmd.Start(); err != nil {
		return false, fmt.Errorf("启动安装程序失败：%w", err)
	}
	return true, nil
}

func installWindowsZip(zipPath string) (bool, error) {
	exePath, err := resolvedExecutablePath()
	if err != nil {
		return false, fmt.Errorf("定位当前程序路径失败：%w", err)
	}
	exeDir := filepath.Dir(exePath)
	exeBase := filepath.Base(exePath)
	pidStr := strconv.Itoa(os.Getpid())

	newPath := filepath.Join(exeDir, "."+exeBase+".new-"+pidStr)
	backupPath := filepath.Join(exeDir, "."+exeBase+".old-"+pidStr)
	_ = os.Remove(newPath)

	if err := extractExeFromZip(zipPath, exeBase, newPath); err != nil {
		_ = os.Remove(newPath)
		return false, err
	}

	if err := os.Rename(exePath, backupPath); err != nil {
		_ = os.Remove(newPath)
		return false, fmt.Errorf("备份当前程序失败：%w", err)
	}
	if err := os.Rename(newPath, exePath); err != nil {
		_ = os.Rename(backupPath, exePath)
		_ = os.Remove(newPath)
		return false, fmt.Errorf("替换程序文件失败：%w", err)
	}

	if err := spawnWindowsRelaunch(os.Getpid(), exePath); err != nil {
		_ = os.Rename(exePath, newPath)
		_ = os.Rename(backupPath, exePath)
		_ = os.Remove(newPath)
		return false, fmt.Errorf("启动更新重启脚本失败：%w", err)
	}
	return true, nil
}

func extractExeFromZip(zipPath, exeBase, dstPath string) error {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return fmt.Errorf("打开更新压缩包失败：%w", err)
	}
	defer zr.Close()

	var matched *zip.File
	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		cleaned := path.Clean(strings.ReplaceAll(f.Name, "\\", "/"))
		if cleaned == "." || strings.HasPrefix(cleaned, "/") || strings.HasPrefix(cleaned, "../") || strings.Contains(cleaned, "/../") {
			continue
		}
		base := path.Base(cleaned)
		if strings.EqualFold(base, "nelan.exe") || strings.EqualFold(base, exeBase) {
			matched = f
			break
		}
	}
	if matched == nil {
		return fmt.Errorf("更新压缩包中未找到 %s", exeBase)
	}

	rc, err := matched.Open()
	if err != nil {
		return fmt.Errorf("读取更新压缩包条目失败：%w", err)
	}
	defer rc.Close()

	out, err := os.OpenFile(dstPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return fmt.Errorf("创建新版本可执行文件失败：%w", err)
	}

	const maxExeBytes = 512 << 20
	n, copyErr := io.Copy(out, io.LimitReader(rc, maxExeBytes+1))
	if copyErr != nil {
		_ = out.Close()
		return fmt.Errorf("解压更新文件失败：%w", copyErr)
	}
	if n > maxExeBytes {
		_ = out.Close()
		return fmt.Errorf("更新文件体积超出安全上限")
	}
	if err := out.Sync(); err != nil {
		_ = out.Close()
		return fmt.Errorf("写入新版本可执行文件失败：%w", err)
	}
	if err := out.Close(); err != nil {
		return fmt.Errorf("关闭新版本可执行文件失败：%w", err)
	}
	return nil
}

func spawnWindowsRelaunch(pid int, exePath string) error {
	escaped := strings.ReplaceAll(exePath, "'", "''")
	script := fmt.Sprintf(
		"Wait-Process -Id %d -ErrorAction SilentlyContinue; Start-Sleep -Milliseconds 300; Start-Process -FilePath '%s'",
		pid, escaped,
	)
	encoded := encodePowerShellUTF16LE(script)

	cmd := exec.Command("powershell.exe",
		"-NoProfile",
		"-NonInteractive",
		"-WindowStyle", "Hidden",
		"-EncodedCommand", encoded,
	)
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: windows.CREATE_NEW_PROCESS_GROUP | windows.CREATE_NO_WINDOW,
	}
	return cmd.Start()
}

func encodePowerShellUTF16LE(s string) string {
	u16 := utf16.Encode([]rune(s))
	buf := make([]byte, len(u16)*2)
	for i, v := range u16 {
		buf[i*2] = byte(v)
		buf[i*2+1] = byte(v >> 8)
	}
	return base64.StdEncoding.EncodeToString(buf)
}
