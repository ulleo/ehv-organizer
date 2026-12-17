import { Call } from '@wailsio/runtime'

export interface TaskResult {
  total: number
  success: number
  failed: number
  fetched: number
  skipped: number
  new: number
  updated: number
  removed: number
  stale_packed: number
  restored_packed: number
  errors: string[] | null
  warnings: string[] | null
}

export interface TaskProgress {
  task_id: string
  phase: string
  status: 'running' | 'completed' | 'failed'
  current: number
  total: number
  message: string
  result: TaskResult | null
  seen: boolean
}

const service = 'github.com/ulleo/ehv-organizer/desktop/internal/library.Service.'
export const startOrganize = (gids: string[]): Promise<string> => Call.ByName(service + 'StartOrganize', gids)
export const startFetchTags = (gids: string[] | null): Promise<string> => Call.ByName(service + 'StartFetchTags', gids)
export const startBatchPack = (gids: string[]): Promise<string> => Call.ByName(service + 'StartBatchPack', gids)
export const startPackAll = (): Promise<string> => Call.ByName(service + 'StartPackAll')
export const startScan = (): Promise<string> => Call.ByName(service + 'StartScan')
export const taskProgress = (id: string): Promise<TaskProgress> => Call.ByName(service + 'TaskProgress', id)
export const taskSeen = (id: string): Promise<boolean> => Call.ByName(service + 'TaskSeen', id)
