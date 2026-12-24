package system

import (
	"errors"
	"os"
	"path/filepath"
	"sun-panel/api/api_v1/common/apiReturn"
	"sun-panel/biz"
	"sun-panel/global"
	"time"

	"github.com/gin-gonic/gin"
)

type BackupApi struct{}

// 生成并下载整站备份
func (a *BackupApi) Export(c *gin.Context) {
	tempDir, err := os.MkdirTemp("", "sun-panel-export-")
	if err != nil {
		a.fail(c, err, apiReturn.ErrCodeBackupFailed)
		return
	}
	defer os.RemoveAll(tempDir)

	file := filepath.Join(tempDir, "backup.zip")
	if err := biz.Backup.Create(file); err != nil {
		a.fail(c, err, apiReturn.ErrCodeBackupFailed)
		return
	}
	c.Header("Cache-Control", "no-store")
	c.FileAttachment(file, "sun-panel-backup-"+time.Now().Format("20060102-150405")+".zip")
}

// 上传备份文件并恢复
func (a *BackupApi) Restore(c *gin.Context) {
	f, err := c.FormFile("file")
	if err != nil {
		apiReturn.ErrorByCode(c, apiReturn.ErrCodeUploadFailed)
		return
	}
	tempDir, err := os.MkdirTemp("", "sun-panel-import-")
	if err != nil {
		a.fail(c, err, apiReturn.ErrCodeRestoreFailed)
		return
	}
	defer os.RemoveAll(tempDir)

	file := filepath.Join(tempDir, "backup.zip")
	if err := c.SaveUploadedFile(f, file); err != nil {
		a.fail(c, err, apiReturn.ErrCodeRestoreFailed)
		return
	}
	snapshot, err := biz.Backup.Restore(file)
	if err != nil {
		a.fail(c, err, apiReturn.ErrCodeRestoreFailed)
		return
	}
	global.Logger.Infoln("backup restored, previous database saved to:", snapshot)
	apiReturn.SuccessData(c, gin.H{"snapshot": snapshot})
}

func (a *BackupApi) fail(c *gin.Context, err error, code int) {
	global.Logger.Errorln("backup:", err)
	switch {
	case errors.Is(err, biz.ErrBackupBusy):
		code = apiReturn.ErrCodeBackupBusy
	case errors.Is(err, biz.ErrBackupInvalidFile):
		code = apiReturn.ErrCodeBackupInvalidFile
	}
	apiReturn.ErrorByCode(c, code)
}
