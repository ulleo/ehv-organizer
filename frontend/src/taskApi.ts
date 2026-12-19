import { Call } from './bridge'
import { service } from './library'

export interface SourceCandidate {
  gid: string
  source_path: string
  reason: string
  fingerprint: string
}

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
  verified?: number
  moved?: number
  missing?: number
  unverified?: number
  review?: number
  source_conflicts?: number
  source_candidates?: SourceCandidate[]
  errors: string[] | null
  warnings: string[] | null
}

export interface PackProgress {
  all: boolean
  stage: 'checking' | 'writing' | 'syncing' | 'publishing'
  group_size: number
  group_done: number
  success: number
  skipped: number
  failed: number
  bytes: number
  elapsed_ms: number
  rate: number
  fraction: number
}

export interface TaskProgress {
  seq?: number
  packing?: PackProgress
  task_id: string
  phase: string
  status: 'running' | 'completed' | 'failed'
  current: number
  total: number
  message: string
  result: TaskResult | null
  seen: boolean
}

export const startOrganize = (gids: string[]): Promise<string> => Call.ByName(service + '.StartOrganize', gids)
export const startFetchTags = (gids: string[] | null): Promise<string> => Call.ByName(service + '.StartFetchTags', gids)
export const startBatchPack = (gids: string[]): Promise<string> => Call.ByName(service + '.StartBatchPack', gids)
export const startPackAll = (): Promise<string> => Call.ByName(service + '.StartPackAll')
export const startScan = (): Promise<string> => Call.ByName(service + '.StartScan')
export const startTargetScan = (): Promise<string> => Call.ByName(service + '.StartTargetScan')
export const startDeepScan = (): Promise<string> => Call.ByName(service + '.StartDeepScan')
export const confirmSource = (candidate: SourceCandidate): Promise<void> => Call.ByName(service + '.ConfirmSource', candidate)
export const taskProgress = (id: string): Promise<TaskProgress> => Call.ByName(service + '.TaskProgress', id)
export const taskSeen = (id: string): Promise<boolean> => Call.ByName(service + '.TaskSeen', id)
