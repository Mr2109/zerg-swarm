package cocoon

// app_test.go — 应用登记面（<cocoonRoot>/apps/<app_id>/app.json）的读写判据。

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestAppIDValidTable(t *testing.T) {
	cases := []struct {
		id   string
		want bool
	}{
		{"a", true},
		{"app-1", true},
		{"zerg-swarm2", true},
		{"1", true},
		{"", false},
		{"-lead", false},
		{"trail-", false},
		{"Upper", false},
		{"with_underscore", false},
		{"../escape", false},
		{"a/b", false},
		{"a b", false},
	}
	for _, c := range cases {
		if got := ValidAppID(c.id); got != c.want {
			t.Errorf("ValidAppID(%q) = %v, want %v", c.id, got, c.want)
		}
	}
}

func TestAppSaveLoadRoundTrip(t *testing.T) {
	root := t.TempDir()
	in := &App{
		AppID:        "zerg-swarm",
		Title:        "虫族主控",
		Repo:         "github.com/Mr2109/zerg-swarm",
		Branch:       "main",
		Current:      AppVersion{Commit: "abc1234", Version: "2.5.9"},
		InUseBy:      []Entry{{CocoonID: "cocoon-1", Commit: "abc1234", Version: "2.5.9"}},
		KeepVersions: 3,
	}
	if err := SaveApp(root, in); err != nil {
		t.Fatalf("SaveApp: %v", err)
	}
	// 真源必须是 app.json（不是 events.jsonl）。
	if _, err := os.Stat(AppPath(root, "zerg-swarm")); err != nil {
		t.Fatalf("app.json 未落盘: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "apps", "zerg-swarm", "events.jsonl")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("登记面不许造 events.jsonl（stat err=%v）", err)
	}

	got, err := LoadApp(root, "zerg-swarm")
	if err != nil {
		t.Fatalf("LoadApp: %v", err)
	}
	if !reflect.DeepEqual(*got, *in) {
		t.Errorf("回读不等：\n got %+v\nwant %+v", *got, *in)
	}
}

func TestAppLoadMissingReturnsNotFound(t *testing.T) {
	root := t.TempDir()
	if _, err := LoadApp(root, "no-such-app"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("LoadApp 缺件应回 ErrNotFound，实得 %v", err)
	}
}

func TestSaveAppRejectsBadAppID(t *testing.T) {
	root := t.TempDir()
	for _, bad := range []string{"", "Upper", "../escape", "-lead", "a/b"} {
		err := SaveApp(root, &App{AppID: bad})
		if err == nil {
			t.Errorf("SaveApp(app_id=%q) 应拒，实得 nil", bad)
		}
	}
	// 被拒的件一个字节都不该落盘。
	entries, err := os.ReadDir(filepath.Join(root, "apps"))
	if err == nil && len(entries) != 0 {
		t.Errorf("非法 app_id 竟落了盘：%d 项", len(entries))
	}
}

func TestListAppsSkipsInvalidDirs(t *testing.T) {
	root := t.TempDir()
	for _, id := range []string{"app-b", "app-a"} {
		if err := SaveApp(root, &App{AppID: id, Title: id}); err != nil {
			t.Fatalf("SaveApp(%s): %v", id, err)
		}
	}
	// 非法目录名（大写 / 带下划线）与缺 app.json 的目录都不许进结果。
	appsDir := filepath.Join(root, "apps")
	for _, bad := range []string{"BAD_DIR", "has_underscore"} {
		if err := os.MkdirAll(filepath.Join(appsDir, bad), dirPerm); err != nil {
			t.Fatalf("mkdir %s: %v", bad, err)
		}
	}
	if err := os.MkdirAll(filepath.Join(appsDir, "no-json"), dirPerm); err != nil {
		t.Fatalf("mkdir no-json: %v", err)
	}

	apps, err := ListApps(root)
	if err != nil {
		t.Fatalf("ListApps: %v", err)
	}
	if len(apps) != 2 {
		t.Fatalf("ListApps 应只回 2 个合法应用，实得 %d：%+v", len(apps), apps)
	}
	// 排序返回。
	if apps[0].AppID != "app-a" || apps[1].AppID != "app-b" {
		t.Errorf("ListApps 未按 app_id 排序：%s, %s", apps[0].AppID, apps[1].AppID)
	}
}

func TestListAppsEmptyRoot(t *testing.T) {
	apps, err := ListApps(t.TempDir())
	if err != nil {
		t.Fatalf("ListApps 空根应回 (nil, nil)，实得 err=%v", err)
	}
	if len(apps) != 0 {
		t.Errorf("空根应回 0 项，实得 %d", len(apps))
	}
}
