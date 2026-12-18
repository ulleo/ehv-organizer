import { Call as native } from '@wailsio/runtime'
import type { Setup, TagSyncResult } from './settings'

const pkg = 'github.com/ulleo/ehv-organizer/desktop/internal/library'
export const service = pkg + '.Service'
export const dialogs = pkg + '.Dialogs'
const recordMethod = dialogs + '.RecordAction'
let enabled = false

type Outcome = 'ok' | 'cancelled' | 'error' | 'busy' | 'permission' | 'not_found' | 'conflict'
  | 'invalid' | 'network' | 'database' | 'disk_full' | 'partial'

function failure(cause: unknown): Outcome {
  const message = cause instanceof Error ? cause.message : typeof cause === 'string' ? cause : ''
  if (/取消|cancel/i.test(message)) return 'cancelled'
  if (/正忙|正在运行|正在退出|busy|database is locked/i.test(message)) return 'busy'
  if (/空间不足|磁盘已满|no space left|disk is full|not enough space|enospc/i.test(message)) return 'disk_full'
  if (/无权|权限|只读模式|permission denied|access denied|access is denied|operation not permitted/i.test(message)) return 'permission'
  if (/不存在|未找到|not found|no such file/i.test(message)) return 'not_found'
  if (/冲突|同名|占用|已变化|已替换|已失效|already exists|unique constraint/i.test(message)) return 'conflict'
  if (/数据库|整理库结构|sqlite|database/i.test(message)) return 'database'
  if (/网络请求|超时|http|network|timeout|timed out/i.test(message)) return 'network'
  if (/无效|必须|不支持|请先|请选择|请输入|格式|invalid/i.test(message)) return 'invalid'
  return 'error'
}

function success(action: string, result: unknown): Outcome {
  if ((action === 'Select' && result === '') || (action === 'Open' && result === null)) return 'cancelled'
  if (action === 'TaskSeen' && result === false) return 'error'
  if (action === 'SyncTags' && (result as TagSyncResult)?.errors?.length) return 'partial'
  if (action === 'Pack' && (result as { skipped: string[] })?.skipped?.length) return 'partial'
  return 'ok'
}

// 日志使用原生桥，既不经过下面的包装，也不参与业务调用的等待和错误处理。
async function record(action: string, classify: () => Outcome, start?: number) {
  if (!enabled) return
  try {
    const elapsedMs = start === undefined ? 0 : Math.round(performance.now() - start)
    await native.ByName(recordMethod, action, classify(), elapsedMs)
  } catch { /* 日志不可用时仍允许继续操作。 */ }
}

export function enableActionLogging() {
  if (enabled) return
  enabled = true
  window.addEventListener('error', () => void record('WindowError', () => 'error'))
  window.addEventListener('unhandledrejection', () => void record('UnhandledRejection', () => 'error'))
}

export function recordView(action: 'TreeView' | 'ListView' | 'TreeFilter') {
  void record(action, () => 'ok')
}

export const Call = {
  ByName(method: string, ...args: unknown[]) {
    if (!enabled || method === recordMethod) return native.ByName(method, ...args)
    let action = method.slice(method.lastIndexOf('.') + 1)
    if (action === 'Configure') {
      const mode = (args[0] as Setup)?.mode
      if (!['create', 'import', 'open', 'save'].includes(mode)) return native.ByName(method, ...args)
      action += '.' + mode
    }
    const start = performance.now()
    const onError = (cause: unknown): never => {
      void record(action, () => failure(cause), start)
      throw cause
    }
    try {
      return native.ByName(method, ...args).then(result => {
        if (action !== 'TaskProgress') void record(action, () => success(action, result), start)
        return result
      }, onError)
    } catch (cause) {
      return onError(cause)
    }
  },
}
