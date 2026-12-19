import { Call } from './bridge'
import { dialogs, service, type Page } from './library'

export interface Paths {
  database: string
  ehviewer_download: string
  ehviewer_database: string
  kavita_library: string
  translations: string
}

export interface NetworkSettings {
  cookie: string
  proxy: string
  delay: number
}

export interface Setup extends Partial<NetworkSettings> {
  mode: 'create' | 'import' | 'open' | 'save'
  legacy_config: string
  legacy_database: string
  paths: Paths
}

export interface TagSyncResult {
  total: number
  imported: number
  updated: number
  errors: string[]
}

export const resume = (): Promise<Page | null> => Call.ByName(service + '.Resume')
export const currentPaths = (): Promise<Paths> => Call.ByName(service + '.Settings')
export const currentNetwork = (): Promise<NetworkSettings> => Call.ByName(service + '.NetworkSettings')
export const syncTags = (): Promise<TagSyncResult> => Call.ByName(service + '.SyncTags')
export const configure = (setup: Setup): Promise<Page> => Call.ByName(service + '.Configure', setup)
export const preview = (path: string): Promise<Setup> => Call.ByName(service + '.Preview', path)
export const selectPath = (kind: string): Promise<string> => Call.ByName(dialogs + '.Select', kind)
export const reveal = (path: string): Promise<void> => Call.ByName(dialogs + '.Reveal', path)
export const revealLogs = (): Promise<void> => Call.ByName(dialogs + '.RevealLogs')
export const revealPacked = (gid: string): Promise<void> => Call.ByName(dialogs + '.RevealPacked', gid)
