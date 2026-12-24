import { post } from '@/utils/request'

export interface GetListParams {
  isPublic?: boolean // 是否查询公共图库
  type?: number // 文件类型，不传查询全部
}

export function getList<T>(data: GetListParams = {}) {
  return post<T>({
    url: '/file/getList',
    data,
  })
}

export function deletes<T>(ids: number[]) {
  return post<T>({
    url: '/file/deletes',
    data: { ids },
  })
}
