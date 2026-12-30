//go:build !windows

package wsl

import "fmt"

func UpdateThreadModel(distro, threadID, provider, model, reasoningEffort string) error {
	return fmt.Errorf("当前平台不支持 WSL 会话更新")
}
