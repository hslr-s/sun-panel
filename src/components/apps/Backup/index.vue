<script setup lang="ts">
import { NAlert, NButton, NCard, NUpload, useDialog, useMessage } from 'naive-ui'
import type { UploadFileInfo } from 'naive-ui'
import { ref } from 'vue'
import { exportBackup, restoreBackup } from '@/api/system/backup'
import { SvgIcon } from '@/components/common'
import { t } from '@/locales'
import { apiRespErrMsg } from '@/utils/cmn'
import { useAuthStore } from '@/store'

const ms = useMessage()
const dialog = useDialog()
const authStore = useAuthStore()
const exporting = ref(false)
const restoring = ref(false)

function handleError(error: any) {
  if (error?.code)
    apiRespErrMsg(error)
  else
    ms.error(t('common.networkError'))
}

async function handleExport() {
  exporting.value = true
  try {
    const { blob, fileName } = await exportBackup()
    const url = URL.createObjectURL(blob)
    const link = document.createElement('a')
    link.href = url
    link.download = fileName
    link.click()
    setTimeout(() => URL.revokeObjectURL(url), 1000)
    ms.success(t('common.exportSuccess'))
  }
  catch (error) {
    handleError(error)
  }
  finally {
    exporting.value = false
  }
}

function handleFileChange({ file }: { file: UploadFileInfo }) {
  const rawFile = file.file
  if (!rawFile)
    return

  dialog.warning({
    title: t('common.warning'),
    content: t('apps.backup.restoreConfirm', { name: rawFile.name }),
    positiveText: t('apps.backup.restore'),
    negativeText: t('common.cancel'),
    onPositiveClick: () => {
      handleRestore(rawFile)
    },
  })
}

async function handleRestore(file: File) {
  restoring.value = true
  try {
    await restoreBackup(file)
    ms.success(t('apps.backup.restoreSuccess'))
    // 恢复后所有登录状态失效，清理本地状态后重新登录
    setTimeout(() => {
      authStore.removeToken()
      location.href = '/'
    }, 1500)
  }
  catch (error) {
    handleError(error)
  }
  finally {
    restoring.value = false
  }
}
</script>

<template>
  <div class="h-full overflow-auto p-2">
    <NCard style="border-radius:10px" size="small" :title="t('apps.backup.export')">
      <p>{{ t('apps.backup.exportTip') }}</p>
      <NAlert class="my-3" type="warning" :bordered="false">
        {{ t('apps.backup.sensitiveTip') }}
      </NAlert>
      <NButton type="info" :loading="exporting" :disabled="restoring" @click="handleExport">
        <template #icon>
          <SvgIcon icon="fa6:solid-file-export" />
        </template>
        {{ t('apps.backup.export') }}
      </NButton>
    </NCard>

    <NCard style="border-radius:10px" class="mt-[10px]" size="small" :title="t('apps.backup.restore')">
      <p class="mb-3">
        {{ t('apps.backup.restoreTip') }}
      </p>
      <NUpload accept=".zip" :default-upload="false" :show-file-list="false" :disabled="exporting || restoring" @change="handleFileChange">
        <NButton type="error" :loading="restoring" :disabled="exporting">
          <template #icon>
            <SvgIcon icon="fa6:solid-file-import" />
          </template>
          {{ t('apps.backup.selectFile') }}
        </NButton>
      </NUpload>
    </NCard>
  </div>
</template>
