import axios from 'axios'
import { post } from '@/utils/request'
import { useAuthStore } from '@/store'

// 下载备份文件，返回文件内容与文件名
export async function exportBackup(): Promise<{ blob: Blob; fileName: string }> {
  const res = await axios.post(`${import.meta.env.VITE_GLOB_API_URL}/system/backup/export`, {}, {
    headers: { token: useAuthStore().token },
    responseType: 'blob',
  })
  const blob = res.data as Blob
  // 失败时接口返回的是 JSON
  if (blob.type.includes('application/json'))
    throw JSON.parse(await blob.text())

  const fileName = /filename="?([^";]+)"?/.exec(res.headers['content-disposition'] || '')?.[1]
  return { blob, fileName: fileName || 'sun-panel-backup.zip' }
}

export function restoreBackup<T>(file: File) {
  const form = new FormData()
  form.append('file', file)
  return post<T>({
    url: '/system/backup/restore',
    data: () => form,
  })
}
