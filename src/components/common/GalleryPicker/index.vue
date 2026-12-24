<script setup lang="ts">
import { NButton, NEmpty, NSpin, NTabPane, NTabs } from 'naive-ui'
import { ref, watch } from 'vue'
import RoundCardModal from '../RoundCardModal/index.vue'
import { getList } from '@/api/system/file'
import type { FileType } from '@/enums'
import { t } from '@/locales'
import { apiRespErrMsg } from '@/utils/cmn/apiMessage'

const props = defineProps<{
  type?: FileType // 不传显示全部类型
}>()

const emit = defineEmits<{
  (e: 'select', src: string): void
}>()

const show = ref(false)
const loading = ref(false)
const scope = ref<'mine' | 'public'>('mine')
const imageList = ref<File.Info[]>([])
let requestId = 0

async function load() {
  const id = ++requestId
  loading.value = true
  imageList.value = []
  try {
    const { data } = await getList<Common.ListResponse<File.Info[]>>({ isPublic: scope.value === 'public', type: props.type })
    // 快速切换页签时，忽略过期的响应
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

function handleSelect(src: string) {
  emit('select', src)
  show.value = false
}

watch([show, scope], () => {
  if (show.value)
    load()
})
</script>

<template>
  <div>
    <NButton size="small" @click="show = true">
      {{ t('gallery.selectFromGallery') }}
    </NButton>

    <RoundCardModal v-model:show="show" style="max-width: 600px;" size="small" :title="t('gallery.selectFromGallery')">
      <NTabs v-model:value="scope" type="segment" size="small">
        <NTabPane name="mine" :tab="t('gallery.mine')" />
        <NTabPane name="public" :tab="t('gallery.public')" />
      </NTabs>
      <NSpin :show="loading">
        <div class="h-[50vh] overflow-auto mt-2">
          <div v-if="imageList.length > 0" class="picker-grid">
            <button
              v-for="item in imageList" :key="item.id"
              type="button" class="picker-item" :title="item.fileName" @click="handleSelect(item.src)"
            >
              <img :src="item.src" :alt="item.fileName" loading="lazy">
            </button>
          </div>
          <NEmpty v-else-if="!loading" class="pt-10" :description="t('common.noData')" />
        </div>
      </NSpin>
    </RoundCardModal>
  </div>
</template>

<style scoped>
.picker-grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(90px, 1fr));
  gap: 10px;
  padding: 4px;
}

.picker-item {
  height: 90px;
  padding: 6px;
  border-radius: 8px;
  border: 1px solid #8884;
  background-color: #8882;
}

.picker-item:hover,
.picker-item:focus-visible {
  border-color: #2080f0;
}

.picker-item img {
  width: 100%;
  height: 100%;
  object-fit: contain;
}
</style>
