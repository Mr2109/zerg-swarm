package main

import (
	"net/url"
	"strconv"
	"strings"
)

func settleTaskDoneViaCore(id, evidenceLine string) (ok bool, code int, resp string, err error) {
	body := `{"evidence":` + strconv.Quote(evidenceLine) + `}`
	code, resp, err = postJSON(newClient(), "/api/tasks/"+url.PathEscape(id)+"/done", body)
	if err != nil {
		return false, code, resp, err
	}
	ok = code >= 200 && code < 300 && strings.Contains(resp, `"kind":"TaskDone"`)
	return ok, code, resp, nil
}
