import { Call } from '@wailsio/runtime'
import type { Page } from './library'

export interface Paths {
  database: string
  ehviewer_download: string
  ehviewer_database: string
  kavita_library: string
  translations: string
}

export interface Setup {
  cookie?: string
  proxy?: string
  delay?: number
  mode: 'create' | 'import' | 'open' | 'save'
  legacy_config: string
  legacy_database: string
  paths: Paths
}

const pkg = 'github.com/ulleo/ehv-organizer/desktop/internal/library.'

export const resume = (): Promise<Page | null> => Call.ByName(pkg + 'Service.Resume')
export const currentPaths = (): Promise<Paths> => Call.ByName(pkg + 'Service.Settings')
export const configure = (setup: Setup): Promise<Page> => Call.ByName(pkg + 'Service.Configure', setup)
export const preview = (path: string): Promise<Setup> => Call.ByName(pkg + 'Service.Preview', path)
export const selectPath = (kind: string): Promise<string> => Call.ByName(pkg + 'Dialogs.Select', kind)
export const reveal = (path: string): Promise<void> => Call.ByName(pkg + 'Dialogs.Reveal', path)
export const revealPacked = (gid: string): Promise<void> => Call.ByName(pkg + 'Dialogs.RevealPacked', gid)
