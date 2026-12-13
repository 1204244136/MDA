//go:build !windows

package launchgamepc

import "errors"

// Run 仅供 Windows 客户端在连接游戏前调用。
func Run(_ []string) error {
	return errors.New("LaunchGamePC requires Windows")
}
