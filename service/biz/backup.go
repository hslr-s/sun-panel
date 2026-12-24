package biz

import (
	"archive/zip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sun-panel/global"
	"sun-panel/initialize/database"
	"sun-panel/lib/cmn"
	"sun-panel/models"
	"sync"
	"time"

	"gorm.io/gorm"
)

const (
	backupAppName       = "sun-panel-backup"
	backupFormatVersion = 1

	backupManifestName = "manifest.json"
	backupDatabaseName = "database.db"
	backupUploadsDir   = "uploads/"
	backupCustomDir    = "custom/"

	backupBatchSize = 100
)

var (
	ErrBackupBusy        = errors.New("another backup or restore task is running")
	ErrBackupInvalidFile = errors.New("invalid backup file")
)

type BackupManifest struct {
	App           string    `json:"app"`
	FormatVersion int       `json:"formatVersion"`
	AppVersion    string    `json:"appVersion"`
	CreatedAt     time.Time `json:"createdAt"`
}

// BackupType 整站备份与恢复。
// 数据库统一导出为 SQLite 文件，因此 MySQL 与 SQLite 的部署之间可以互相迁移。
type BackupType struct {
}

// 备份与恢复互斥
var backupMutex sync.Mutex

// Create 生成备份文件到 targetFile
func (b *BackupType) Create(targetFile string) (err error) {
	if !backupMutex.TryLock() {
		return ErrBackupBusy
	}
	defer backupMutex.Unlock()

	tempDir, err := os.MkdirTemp("", "sun-panel-backup-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tempDir)

	dbFile := filepath.Join(tempDir, backupDatabaseName)
	if err = b.dumpDatabase(dbFile); err != nil {
		return fmt.Errorf("dump database: %w", err)
	}

	out, err := os.OpenFile(targetFile, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	defer func() {
		if closeErr := out.Close(); err == nil {
			err = closeErr
		}
	}()

	zw := zip.NewWriter(out)
	manifest, err := json.MarshalIndent(BackupManifest{
		App:           backupAppName,
		FormatVersion: backupFormatVersion,
		AppVersion:    cmn.GetSysVersionInfo().Version,
		CreatedAt:     time.Now(),
	}, "", "  ")
	if err != nil {
		return err
	}
	w, err := zw.Create(backupManifestName)
	if err != nil {
		return err
	}
	if _, err = w.Write(manifest); err != nil {
		return err
	}
	if err = zipAddFile(zw, dbFile, backupDatabaseName); err != nil {
		return err
	}
	if err = zipAddDir(zw, b.uploadsPath(), backupUploadsDir); err != nil {
		return err
	}
	if err = zipAddDir(zw, GlobalSetting.GetCustomPath(), backupCustomDir); err != nil {
		return err
	}
	return zw.Close()
}

// Restore 从备份文件恢复。
// 数据库内容会被整体替换；上传文件与自定义文件为合并覆盖，不会删除现有的其他文件。
// 返回恢复前自动保存的数据库快照路径。
func (b *BackupType) Restore(sourceFile string) (snapshot string, err error) {
	if !backupMutex.TryLock() {
		return "", ErrBackupBusy
	}
	defer backupMutex.Unlock()

	zr, err := zip.OpenReader(sourceFile)
	if err != nil {
		return "", fmt.Errorf("%w: %v", ErrBackupInvalidFile, err)
	}
	defer zr.Close()

	tempDir, err := os.MkdirTemp("", "sun-panel-restore-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(tempDir)

	// 全部解压并校验通过之后才会改动现有数据
	if err = extractBackup(&zr.Reader, tempDir); err != nil {
		return "", err
	}
	backupDb, err := openBackupDatabase(filepath.Join(tempDir, backupDatabaseName))
	if err != nil {
		return "", err
	}
	defer closeDatabase(backupDb)

	// 保存恢复前的数据库，用于人工回退
	snapshotDir := filepath.Join(filepath.Dir(filepath.Clean(b.uploadsPath())), "backup")
	if err = os.MkdirAll(snapshotDir, 0700); err != nil {
		return "", err
	}
	snapshot = filepath.Join(snapshotDir, "before-restore-"+time.Now().Format("20060102-150405.000")+".db")
	if err = b.dumpDatabase(snapshot); err != nil {
		return "", fmt.Errorf("snapshot database: %w", err)
	}

	// 上传文件名是唯一的哈希值，先写入不会影响现有数据
	if err = copyDir(filepath.Join(tempDir, "uploads"), b.uploadsPath()); err != nil {
		return snapshot, err
	}
	if err = global.Db.Transaction(func(tx *gorm.DB) error {
		return copyTables(backupDb, tx, true)
	}); err != nil {
		return snapshot, fmt.Errorf("restore database: %w", err)
	}

	// 数据已替换，旧的登录状态与配置缓存全部失效
	global.UserToken.Flush()
	global.CUserToken.Flush()
	global.SystemSetting.Cache.Flush()

	return snapshot, copyDir(filepath.Join(tempDir, "custom"), GlobalSetting.GetCustomPath())
}

func (b *BackupType) uploadsPath() string {
	return global.Config.GetValueStringOrDefault("base", "source_path")
}

func (b *BackupType) dumpDatabase(file string) error {
	dst, err := openSqlite(file)
	if err != nil {
		return err
	}
	defer closeDatabase(dst)
	if err := os.Chmod(file, 0600); err != nil {
		return err
	}

	// 在同一个读事务内导出，保证各表数据一致
	return global.Db.Transaction(func(src *gorm.DB) error {
		return dst.Transaction(func(tx *gorm.DB) error {
			return copyTables(src, tx, false)
		})
	})
}

// 打开 SQLite 文件并将表结构升级到当前版本
func openSqlite(file string) (*gorm.DB, error) {
	db, err := database.DbInit(&database.SQLiteConfig{Filename: file})
	if err != nil {
		return nil, err
	}
	if err := database.CreateDatabase(database.SQLITE, db); err != nil {
		closeDatabase(db)
		return nil, err
	}
	return db, nil
}

func openBackupDatabase(file string) (*gorm.DB, error) {
	db, err := openSqlite(file)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrBackupInvalidFile, err)
	}
	// 没有可用的管理员会导致恢复之后无法登录
	var count int64
	if err := db.Model(&models.User{}).Where("role=? AND status=?", 1, 1).Count(&count).Error; err != nil || count == 0 {
		closeDatabase(db)
		return nil, fmt.Errorf("%w: no active admin account", ErrBackupInvalidFile)
	}
	return db, nil
}

func closeDatabase(db *gorm.DB) {
	if sqlDb, err := db.DB(); err == nil {
		sqlDb.Close()
	}
}

// 按表复制全部数据（包含软删除的记录），保留原始 ID
func copyTables(src, dst *gorm.DB, clean bool) error {
	for _, model := range database.Models() {
		stmt := &gorm.Statement{DB: dst}
		if err := stmt.Parse(model); err != nil {
			return err
		}
		table := stmt.Schema.Table
		if clean {
			if err := dst.Session(&gorm.Session{AllowGlobalUpdate: true}).Unscoped().Delete(model).Error; err != nil {
				return fmt.Errorf("clean table %s: %w", table, err)
			}
		}
		if err := copyTable(src, dst, table, stmt.Schema.DBNames); err != nil {
			return fmt.Errorf("copy table %s: %w", table, err)
		}
	}
	return nil
}

func copyTable(src, dst *gorm.DB, table string, columns []string) error {
	rows, err := src.Table(table).Select(columns).Rows()
	if err != nil {
		return err
	}
	defer rows.Close()

	batch := make([]map[string]interface{}, 0, backupBatchSize)
	flush := func() error {
		if len(batch) == 0 {
			return nil
		}
		err := dst.Table(table).Create(batch).Error
		batch = batch[:0]
		return err
	}
	for rows.Next() {
		row := map[string]interface{}{}
		if err := src.ScanRows(rows, &row); err != nil {
			return err
		}
		for k, v := range row {
			// MySQL 驱动的文本为 []byte，直接写入 SQLite 会变成 BLOB
			if text, ok := v.([]byte); ok {
				row[k] = string(text)
			}
		}
		batch = append(batch, row)
		if len(batch) == backupBatchSize {
			if err := flush(); err != nil {
				return err
			}
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	return flush()
}

func extractBackup(zr *zip.Reader, targetDir string) error {
	manifestFile, err := zr.Open(backupManifestName)
	if err != nil {
		return fmt.Errorf("%w: missing manifest", ErrBackupInvalidFile)
	}
	defer manifestFile.Close()
	manifest := BackupManifest{}
	if err := json.NewDecoder(manifestFile).Decode(&manifest); err != nil || manifest.App != backupAppName {
		return fmt.Errorf("%w: unrecognized manifest", ErrBackupInvalidFile)
	}
	if manifest.FormatVersion > backupFormatVersion {
		return fmt.Errorf("%w: created by a newer version", ErrBackupInvalidFile)
	}

	hasDatabase := false
	for _, f := range zr.File {
		if strings.HasSuffix(f.Name, "/") || f.Name == backupManifestName {
			continue
		}
		// 仅接受已知的内容，并拒绝越界路径（zip slip）与符号链接
		known := f.Name == backupDatabaseName || strings.HasPrefix(f.Name, backupUploadsDir) || strings.HasPrefix(f.Name, backupCustomDir)
		if !known || !filepath.IsLocal(f.Name) || path.Clean(f.Name) != f.Name || strings.Contains(f.Name, `\`) || !f.Mode().IsRegular() {
			return fmt.Errorf("%w: illegal entry %q", ErrBackupInvalidFile, f.Name)
		}
		hasDatabase = hasDatabase || f.Name == backupDatabaseName

		r, err := f.Open()
		if err != nil {
			return fmt.Errorf("%w: %v", ErrBackupInvalidFile, err)
		}
		err = writeFile(filepath.Join(targetDir, filepath.FromSlash(f.Name)), r)
		r.Close()
		if err != nil {
			if errors.Is(err, zip.ErrChecksum) || errors.Is(err, zip.ErrFormat) {
				return fmt.Errorf("%w: %v", ErrBackupInvalidFile, err)
			}
			return err
		}
	}
	if !hasDatabase {
		return fmt.Errorf("%w: missing database", ErrBackupInvalidFile)
	}
	return nil
}

func zipAddFile(zw *zip.Writer, file, name string) error {
	in, err := os.Open(file)
	if err != nil {
		return err
	}
	defer in.Close()
	w, err := zw.Create(name)
	if err != nil {
		return err
	}
	_, err = io.Copy(w, in)
	return err
}

func zipAddDir(zw *zip.Writer, dir, prefix string) error {
	return walkFiles(dir, func(file, rel string) error {
		return zipAddFile(zw, file, prefix+filepath.ToSlash(rel))
	})
}

func copyDir(srcDir, dstDir string) error {
	return walkFiles(srcDir, func(file, rel string) error {
		in, err := os.Open(file)
		if err != nil {
			return err
		}
		defer in.Close()
		return writeFile(filepath.Join(dstDir, rel), in)
	})
}

// 遍历目录下的普通文件，目录不存在时视为空目录
func walkFiles(dir string, fn func(file, rel string) error) error {
	// 目录本身可能是符号链接，解析后再遍历
	root, err := filepath.EvalSymlinks(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	return filepath.WalkDir(root, func(file string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.Type().IsRegular() {
			return nil
		}
		rel, err := filepath.Rel(root, file)
		if err != nil {
			return err
		}
		return fn(file, rel)
	})
}

func writeFile(file string, r io.Reader) error {
	if err := os.MkdirAll(filepath.Dir(file), 0755); err != nil {
		return err
	}
	out, err := os.OpenFile(file, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0644)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, r); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}
