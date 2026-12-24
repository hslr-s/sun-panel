<script setup lang="ts">
import { NAlert, NButton, NButtonGroup, NCard, NEllipsis, NImage, NImageGroup, NRadioButton, NRadioGroup, NSpin, NTabPane, NTabs, NUpload, useDialog, useMessage } from 'naive-ui'
import type { UploadFileInfo } from 'naive-ui'
import { computed, onMounted, ref, watch } from 'vue'
import { deletes, getList } from '@/api/system/file'
import { set as savePanelConfig } from '@/api/panel/userConfig'
import { RoundCardModal, SvgIcon } from '@/components/common'
import { apiRespErrMsg, copyToClipboard, timeFormat } from '@/utils/cmn'
import { t } from '@/locales'
import { useAuthStore, usePanelState } from '@/store'
import { FileType } from '@/enums'

interface InfoModalState {
  title: string
  show: boolean
  fileInfo: File.Info | null
}
const imageList = ref<File.Info[]>([])
const ms = useMessage()
const dialog = useDialog()
const panelStore = usePanelState()
const authStore = useAuthStore()
const loading = ref(false)
const scope = ref<'mine' | 'public'>('mine')
const fileType = ref<FileType>(FileType.CardIcon)
const isPublic = computed(() => scope.value === 'public')
// 公共图库仅管理员可以上传和删除
const canEdit = computed(() => !isPublic.value || authStore.userInfo?.role === 1)
let requestId = 0
const infoModalState = ref<InfoModalState>({
  show: false,
  title: '',
  fileInfo: null,
})

async function getFileList() {
  const id = ++requestId
  loading.value = true
  try {
    const { data } = await getList<Common.ListResponse<File.Info[]>>({ isPublic: isPublic.value, type: fileType.value })
    // 快速切换筛选条件时，忽略过期的响应
    if (id === requestId)
      imageList.value = data.list
  }
  catch (error) {
    apiRespErrMsg(error)
  }
  finally {
    if (id === requestId)
      loading.value = false
  }
}

function handleUploadFinish({ file, event }: { file: UploadFileInfo; event?: ProgressEvent }) {
  const res = JSON.parse((event?.target as XMLHttpRequest).response)
  if (res.code === 0)
    getFileList()
  else
    apiRespErrMsg(res)

  return file
}

async function copyImageUrl(text: string) {
  const res = await copyToClipboard(text)
  if (res) {
    ms.success(t('apps.uploadsFileManager.copySuccess'))
    if (window.location.protocol !== 'https:') {
      ms.warning(t('common.noHttpsWarning'))
    }
  }
  else
    ms.error(t('apps.uploadsFileManager.copyFailed'))
}

function handleDelete(id: number) {
  dialog.warning({
    title: t('common.warning'),
    content: t('apps.uploadsFileManager.deleteWarningText'),
    positiveText: t('common.confirm'),
    negativeText: t('common.cancel'),
    onPositiveClick: () => {
      deletesImges(id)
    },
  })
}

async function deletesImges(id: number) {
  try {
    const { code, msg } = await deletes([id])
    if (code === 0) {
      getFileList()
      ms.success(t('common.success'))
    }
    else {
      ms.error(`${t('common.failed')}:${msg}`)
    }
  }
  catch (error) {
    ms.error(t('common.failed'))
  }
}

function handleInfoClick(fileInfo: File.Info) {
  infoModalState.value.fileInfo = fileInfo
  infoModalState.value.show = true
}

function handleSetWallpaper(imgSrc: string) {
  panelStore.panelConfig.backgroundImageSrc = imgSrc
  savePanelConfig({ panel: panelStore.panelConfig }).catch((error) => {
    ms.error(`${t('common.failed')}:${error.msg}`)
  })
}

watch([scope, fileType], () => {
  imageList.value = []
  getFileList()
})

onMounted(() => {
  getFileList()
})
</script>

<template>
  <div class="h-full overflow-auto p-2">
    <NCard style="border-radius:10px" size="small">
      <NAlert type="info" :bordered="false">
        {{ $t('apps.uploadsFileManager.alertText') }}
      </NAlert>

      <NTabs v-model:value="scope" class="mt-2" type="segment" size="small">
        <NTabPane name="mine" :tab="t('gallery.mine')" />
        <NTabPane name="public" :tab="t('gallery.public')" />
      </NTabs>
      <div class="flex items-center flex-wrap gap-2 mt-2">
        <NRadioGroup v-model:value="fileType" size="small">
          <NRadioButton :value="FileType.CardIcon">
            {{ t('common.icon') }}
          </NRadioButton>
          <NRadioButton :value="FileType.Wallpaper">
            {{ t('apps.baseSettings.wallpaper') }}
          </NRadioButton>
          <NRadioButton :value="FileType.Unknown">
            {{ t('gallery.other') }}
          </NRadioButton>
        </NRadioGroup>
        <NUpload
          v-if="canEdit"
          class="gallery-upload"
          action="/api/file/uploadImg"
          accept="image/*"
          multiple
          name="imgfile"
          :show-file-list="false"
          :headers="{ token: authStore.token as string }"
          :data="{ type: String(fileType), public: isPublic ? '1' : '0' }"
          @finish="handleUploadFinish"
        >
          <NButton size="small" type="primary">
            {{ t('gallery.upload') }}
          </NButton>
        </NUpload>
      </div>

      <div v-if="loading" class="w-20 h-[100px] mt-10">
        <NSpin description="loading" />
      </div>

      <div class="flex justify-center mt-2">
        <div v-if="imageList.length === 0 && !loading" class="flex">
          {{ $t('apps.uploadsFileManager.nothingText') }}
        </div>
        <NImageGroup v-else>
          <div class="img-group">
            <NCard
              v-for=" item, index in imageList" :key="index"
              size="small" style="border-radius: 5px;" :bordered="true" hoverable
            >
              <template #cover>
                <div class="img-card transparent-grid dark:brightness-75">
                  <NImage lazy style="object-fit: contain;height: 100%;" :src="item.src" />
                </div>
              </template>
              <template #footer>
                <span class="text-xs">
                  <NEllipsis>
                    {{ item.fileName }}
                  </NEllipsis>
                </span>
                <div class="flex justify-center mt-[10px]">
                  <NButtonGroup>
                    <NButton size="tiny" tertiary style="cursor: pointer;" :title="$t('apps.uploadsFileManager.copyLink')" @click="copyImageUrl(item.src)">
                      <template #icon>
                        <SvgIcon icon="ion-copy" />
                      </template>
                    </NButton>
                    <NButton size="tiny" tertiary style="cursor: pointer;" :title="timeFormat(item.createTime)" @click="handleInfoClick(item)">
                      <template #icon>
                        <SvgIcon icon="mdi-information-box-outline" />
                      </template>
                    </NButton>
                    <NButton size="tiny" tertiary style="cursor: pointer;" :title="$t('apps.uploadsFileManager.setWallpaper')" @click="handleSetWallpaper(item.src)">
                      <template #icon>
                        <SvgIcon icon="lucide:wallpaper" />
                      </template>
                    </NButton>
                    <NButton v-if="canEdit" size="tiny" tertiary type="error" style="cursor: pointer;" :title="$t('common.delete')" @click="handleDelete(item.id as number)">
                      <template #icon>
                        <SvgIcon icon="material-symbols-delete" />
                      </template>
                    </NButton>
                  </NButtonGroup>
                </div>
              </template>
            </NCard>
          </div>
        </NImageGroup>
      </div>
    </NCard>

    <RoundCardModal v-model:show="infoModalState.show" style="max-width: 300px;" size="small" :title="$t('apps.uploadsFileManager.infoTitle')">
      <div>
        <div>
          <div class="mb-2">
            <span class="text-slate-500">
              {{ $t('apps.uploadsFileManager.fileName') }}
            </span>
            <div class="text-xs">
              {{ infoModalState.fileInfo?.fileName }}
            </div>
          </div>
          <div class="mb-2">
            <span class="text-slate-500">
              {{ $t('apps.uploadsFileManager.path') }}
            </span>
            <div class="text-xs">
              {{ infoModalState.fileInfo?.src }}
            </div>
          </div>
          <div class="mb-2">
            <span class="text-slate-500">
              {{ $t('apps.uploadsFileManager.uploadTime') }}
            </span>
            <div class="text-xs">
              {{ timeFormat(infoModalState.fileInfo?.createTime) }}
            </div>
          </div>
        </div>
      </div>
    </RoundCardModal>
  </div>
</template>

<style scoped>
.img-card {
  display: flex;
  justify-content: center;
  align-items: center;
  height: 80px;
}

.gallery-upload {
  width: auto;
}

.img-group {
  width: 100%;
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(120px, 1fr));
  gap: 18px;

}
</style>
