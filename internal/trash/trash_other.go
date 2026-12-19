//go:build !windows && (!darwin || !cgo)

package trash

import "errors"

func Move(string) (string, error) {
	return "", errors.New("此构建无法使用系统回收。")
}
