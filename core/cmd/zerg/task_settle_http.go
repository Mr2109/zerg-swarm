package main

import (
	"net/url"
	"strconv"
	"strings"
)

func settleTaskDoneViaCore(id, evidenceLine, anchor string) (ok bool, code int, resp string, err error) {
	body := `{"evidence":` + strconv.Quote(evidenceLine)
	if anchor == "weak" {
		// ★ 必须拼在对象**里面**：`{"evidence":"…","anchor":"weak"}`。
		//   早前写成 `{"evidence":…}` + `,"anchor":…` ⇒ 拼到对象外，decoder 只读第一个值、静默忽略尾部，
		//   主控收到的 anchor 永远是空（实测 400 evidence_not_anchored 的真因）。
		body += `,"anchor":"weak"`
	}
	body += `}`
	code, resp, err = postJSON(newClient(), "/api/tasks/"+url.PathEscape(id)+"/done", body)
	if err != nil {
		return false, code, resp, err
	}
	ok = code >= 200 && code < 300 && strings.Contains(resp, `"kind":"TaskDone"`)
	return ok, code, resp, nil
}
