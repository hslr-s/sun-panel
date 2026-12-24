package system

import (
	"sun-panel/api/api_v1"
	"sun-panel/api/api_v1/middleware"

	"github.com/gin-gonic/gin"
)

func InitBackupRouter(router *gin.RouterGroup) {
	api := api_v1.ApiGroupApp.ApiSystem.BackupApi

	// 备份包含所有账号的数据，仅管理员可用
	r := router.Group("", middleware.LoginInterceptor, middleware.AdminInterceptor)
	{
		r.POST("/system/backup/export", api.Export)
		r.POST("/system/backup/restore", api.Restore)
	}
}
