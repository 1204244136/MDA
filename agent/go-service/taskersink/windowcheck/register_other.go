//go:build !windows

package windowcheck

// Register 在非 Windows 平台无需检查 ScreenDC 窗口。
func Register() {}
