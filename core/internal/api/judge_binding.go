package api

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
)

// ArtifactFingerprint 产物指纹 = sha256(task_id | input_sha | 文件字节)。
//
// 为什么绑任务输入：同一份产物在别的任务下不能当证据（"自造产物再自证" 的第一道门）。
func ArtifactFingerprint(taskID, inputSHA, path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	h := sha256.New()
	fmt.Fprintf(h, "%s|%s|", taskID, inputSHA)
	h.Write(data)
	return hex.EncodeToString(h.Sum(nil)), nil
}

// ArtifactBound 产物能否作为本任务的断言目标：文件存在且指纹对得上。
func ArtifactBound(taskID, inputSHA, path, want string) bool {
	got, err := ArtifactFingerprint(taskID, inputSHA, path)
	return err == nil && got == want
}

