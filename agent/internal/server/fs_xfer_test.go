// fs_xfer_test.go —— T2：子端 /fs/put · /fs/get 文件块传输端点验收。
//
// 验收面：
//   - put 3 块 → get 回读，字节与 sha 全一致（roundtrip）
//   - offset<0 ⇒ 400 bad_offset
//   - 路径越界（/etc/passwd）⇒ 403 outside_roots
//
// 允许根用 ZERG_FS_XFER_ROOTS 指向测试临时目录隔离，✗ 不碰仓根或 ~/.zerg。
package server

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/Mr2109/zerg-swarm/agent/internal/backend"
)

// fsTestServer 返回一个 token="tok" 的子端服务器，并把允许根指向临时目录。
// 测试结束自动清理临时目录。
func fsTestServer(t *testing.T) *Server {
	t.Helper()
	// 临时根目录，隔离于真实仓根 / ~/.zerg。
	root := t.TempDir()
	t.Setenv("ZERG_FS_XFER_ROOTS", root)
	return NewServer(NewAgent("node-a", "tok", nil, backend.NewManager(nil, "node-a"), ""))
}

// doFSPut 向 handler 发一次 PUT（直接调 handler，与 callEggs 同风格）。
func doFSPut(s *Server, t *testing.T, reqPath string, body []byte) (int, []byte) {
	t.Helper()
	u := "/fs/put"
	if reqPath != "" {
		u = "/fs/put?" + reqPath
	}
	req := httptest.NewRequest(http.MethodPost, u, bytes.NewReader(body))
	req.Header.Set("X-Auth-Token", "tok")
	rec := httptest.NewRecorder()
	s.handleFSPut(rec, req)
	return rec.Code, rec.Body.Bytes()
}

// doFSGet 向 handler 发一次 GET。
func doFSGet(s *Server, t *testing.T, reqPath string) (int, []byte, string) {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/fs/get?"+reqPath, nil)
	req.Header.Set("X-Auth-Token", "tok")
	rec := httptest.NewRecorder()
	s.handleFSGET(rec, req)
	return rec.Code, rec.Body.Bytes(), rec.Header().Get("X-Chunk-SHA256")
}

// TestFSPutGetRoundtrip：put 3 个不重叠块 → get 回读，字节与 sha 全一致。
func TestFSPutGetRoundtrip(t *testing.T) {
	s := fsTestServer(t)
	root := os.Getenv("ZERG_FS_XFER_ROOTS")
	fileName := filepath.Join(root, "data.bin")
	// 请求路径用绝对路径（落在允许根内）。
	pathArg := fileName
	// 三块：长度 8 / 16 / 32，内容各不相同。
	blocks := [][]byte{
		bytes.Repeat([]byte{0x01}, 8),
		bytes.Repeat([]byte{0x02}, 16),
		bytes.Repeat([]byte{0x03}, 32),
	}
	offsets := []int64{0, 8, 24}

	for i, b := range blocks {
		code, body := doFSPut(s, t, "path="+pathArg+"&offset="+itoa(offsets[i])+"&len="+itoa(int64(len(b))), b)
		if code != http.StatusOK {
			t.Fatalf("put block %d 期望 200，实得 %d (%s)", i, code, body)
		}
	}

	// 逐块回读校验字节 + sha。
	for i, b := range blocks {
		code, got, sha := doFSGet(s, t, "path="+pathArg+"&offset="+itoa(offsets[i])+"&len="+itoa(int64(len(b))))
		if code != http.StatusOK {
			t.Fatalf("get block %d 期望 200，实得 %d", i, code)
		}
		if !bytes.Equal(got, b) {
			t.Fatalf("block %d 字节不符：期望 %v，实得 %v", i, b, got)
		}
		want := sha256Hex(b)
		if sha != want {
			t.Fatalf("block %d sha 不符：期望 %s，实得 %s", i, want, sha)
		}
	}

	// 整文件（0..56）回读应与三块拼接一致。
	whole := append(append(append([]byte{}, blocks[0]...), blocks[1]...), blocks[2]...)
	code, got, _ := doFSGet(s, t, "path="+pathArg+"&offset=0&len=56")
	if code != http.StatusOK {
		t.Fatalf("整文件回读期望 200，实得 %d", code)
	}
	if !bytes.Equal(got, whole) {
		t.Fatalf("整文件字节不符")
	}
}

// TestFSPutRejectsBadOffset：offset=-1 ⇒ 400。
func TestFSPutRejectsBadOffset(t *testing.T) {
	s := fsTestServer(t)
	code, body := doFSPut(s, t, "path=/tmp/x&offset=-1&len=4", []byte{0, 0, 0, 0})
	if code != http.StatusBadRequest {
		t.Fatalf("offset=-1 期望 400，实得 %d (%s)", code, body)
	}
}

// TestFSPutRejectsOutsideRoots：path=/etc/passwd ⇒ 403。
func TestFSPutRejectsOutsideRoots(t *testing.T) {
	s := fsTestServer(t)
	code, body := doFSPut(s, t, "path=/etc/passwd&offset=0&len=4", []byte{0, 0, 0, 0})
	if code != http.StatusForbidden {
		t.Fatalf("越界路径期望 403，实得 %d (%s)", code, body)
	}
}

// itoa 简易 int64→字符串（测试内用，避免导入 strconv 重复）。
func itoa(v int64) string {
	if v == 0 {
		return "0"
	}
	neg := v < 0
	if neg {
		v = -v
	}
	var buf [32]byte
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = byte('0' + v%10)
		v /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}

// sha256Hex 计算字节串的 sha256 hex。
func sha256Hex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}
