package main

import (
	"fmt"
	"strconv"
	"strings"
)

// negCtlOverlayJSON 生成 go test -overlay 用的 JSON：原文件绝对路径 → 改后副本绝对路径。
func negCtlOverlayJSON(absOrig, absCopy string) string {
	return `{"Replace":{` + strconv.Quote(absOrig) + `:` + strconv.Quote(absCopy) + `}}`
}

// negCtlApplyReplace 把 src 里的 find 替换成 replace；find 必须恰好出现 1 次，否则报错（不许静默）。
func negCtlApplyReplace(src, find, replace string) (string, error) {
	if find == "" {
		return "", fmt.Errorf("find 不能为空")
	}
	n := strings.Count(src, find)
	if n != 1 {
		return "", fmt.Errorf("find 在文件里出现 %d 次（必须恰好 1 次）", n)
	}
	return strings.Replace(src, find, replace, 1), nil
}

