package biz

import (
	"archive/zip"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"sun-panel/global"
	"sun-panel/lib/cache"
	"sun-panel/lib/cmn/systemSetting"
	"sun-panel/lib/iniConfig"
	"sun-panel/models"

	"go.uber.org/zap"
)

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func setupBackupTest(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	conf := filepath.Join(dir, "conf.ini")
	must(t, os.WriteFile(conf, []byte(fmt.Sprintf("[base]\nsource_path=%s/uploads\ncustom_style_path=%s/custom\n", dir, dir)), 0600))
	global.Logger = zap.NewNop().Sugar()
	global.Config = iniConfig.NewIniConfig(conf)
	global.UserToken = cache.NewGoCache[models.User](time.Hour, 0)
	global.CUserToken = cache.NewGoCache[string](time.Hour, 0)
	global.SystemSetting = &systemSetting.SystemSettingCache{Cache: cache.NewGoCache[interface{}](time.Hour, 0)}

	db, err := openSqlite(filepath.Join(dir, "live.db"))
	must(t, err)
	t.Cleanup(func() { closeDatabase(db) })
	global.Db, models.Db = db, db
	must(t, db.Create(&models.User{Username: "admin", Status: 1, Role: 1}).Error)
	must(t, writeTestFile(filepath.Join(dir, "uploads", "2025", "a.png"), "image"))
	must(t, writeTestFile(filepath.Join(dir, "custom", "index.css"), "old"))
	return dir
}

func writeTestFile(file, content string) error {
	if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
		return err
	}
	return os.WriteFile(file, []byte(content), 0600)
}

func TestBackupRoundTrip(t *testing.T) {
	dir := setupBackupTest(t)
	// 超过一个批次，并包含软删除的记录
	icons := []models.ItemIcon{}
	for i := 0; i < backupBatchSize*2+5; i++ {
		icons = append(icons, models.ItemIcon{Title: fmt.Sprintf("图标%d", i), UserId: 1})
	}
	must(t, global.Db.Create(&icons).Error)
	must(t, global.Db.Delete(&icons[3]).Error)
	created := icons[0].CreatedAt
	must(t, global.Db.Create(&models.File{Src: "/2025/a.png", UserId: 1, IsPublic: true}).Error)

	must(t, global.Db.Create(&models.UserConfig{UserId: 1, PanelJson: `{"a":1}`}).Error)

	file := filepath.Join(dir, "backup.zip")
	must(t, Backup.Create(file))

	must(t, global.Db.Unscoped().Where("1=1").Delete(&models.ItemIcon{}).Error)
	must(t, global.Db.Create(&models.User{Username: "later", Status: 1, Role: 2}).Error)
	must(t, os.Remove(filepath.Join(dir, "uploads", "2025", "a.png")))
	must(t, writeTestFile(filepath.Join(dir, "uploads", "keep.png"), "keep"))
	must(t, writeTestFile(filepath.Join(dir, "custom", "index.css"), "new"))
	global.CUserToken.SetDefault("session", "token")

	snapshot, err := Backup.Restore(file)
	must(t, err)

	var active, all, users, public int64
	global.Db.Model(&models.ItemIcon{}).Count(&active)
	global.Db.Unscoped().Model(&models.ItemIcon{}).Count(&all)
	global.Db.Model(&models.User{}).Count(&users)
	global.Db.Model(&models.File{}).Where("is_public=?", true).Count(&public)
	if active != int64(len(icons)-1) || all != int64(len(icons)) || users != 1 || public != 1 {
		t.Fatalf("active=%d all=%d users=%d public=%d", active, all, users, public)
	}
	first := models.ItemIcon{}
	must(t, global.Db.First(&first, icons[0].ID).Error)
	if first.Title != "图标0" || !first.CreatedAt.Equal(created) {
		t.Fatalf("unexpected row: %q %v, want %v", first.Title, first.CreatedAt, created)
	}
	config := models.UserConfig{}
	must(t, global.Db.First(&config, "user_id=?", 1).Error)
	if config.PanelJson != `{"a":1}` {
		t.Errorf("panel config = %q", config.PanelJson)
	}
	for name, want := range map[string]string{"uploads/2025/a.png": "image", "uploads/keep.png": "keep", "custom/index.css": "old"} {
		if got, _ := os.ReadFile(filepath.Join(dir, name)); string(got) != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
	if _, ok := global.CUserToken.Get("session"); ok {
		t.Error("sessions should be invalidated")
	}

	// 快照保存的是恢复之前的数据
	old, err := openSqlite(snapshot)
	must(t, err)
	defer closeDatabase(old)
	old.Model(&models.User{}).Count(&users)
	if users != 2 {
		t.Errorf("snapshot users = %d, want 2", users)
	}
}

func TestRestoreRejectsInvalidFiles(t *testing.T) {
	dir := setupBackupTest(t)
	manifest := `{"app":"sun-panel-backup","formatVersion":1}`
	cases := map[string]map[string]string{
		"no manifest":   {"database.db": ""},
		"other app":     {"manifest.json": `{"app":"x"}`, "database.db": ""},
		"newer format":  {"manifest.json": `{"app":"sun-panel-backup","formatVersion":99}`, "database.db": ""},
		"no database":   {"manifest.json": manifest},
		"no admin":      {"manifest.json": manifest, "database.db": ""},
		"bad database":  {"manifest.json": manifest, "database.db": "this is definitely not a sqlite database file"},
		"zip slip":      {"manifest.json": manifest, "database.db": "", "uploads/../../evil": "x"},
		"unknown entry": {"manifest.json": manifest, "database.db": "", "conf.ini": "x"},
	}
	for name, entries := range cases {
		t.Run(name, func(t *testing.T) {
			file := filepath.Join(t.TempDir(), "bad.zip")
			out, err := os.Create(file)
			must(t, err)
			zw := zip.NewWriter(out)
			for entry, content := range entries {
				w, err := zw.Create(entry)
				must(t, err)
				_, err = w.Write([]byte(content))
				must(t, err)
			}
			must(t, zw.Close())
			must(t, out.Close())
			if _, err := Backup.Restore(file); !errors.Is(err, ErrBackupInvalidFile) {
				t.Fatalf("err = %v, want ErrBackupInvalidFile", err)
			}
		})
	}
	var users int64
	global.Db.Model(&models.User{}).Count(&users)
	if users != 1 {
		t.Fatal("live data must not change")
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(dir), "evil")); err == nil {
		t.Fatal("zip slip")
	}
}
