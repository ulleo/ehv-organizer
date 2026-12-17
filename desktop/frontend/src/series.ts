import { Call } from '@wailsio/runtime'
import { service } from './library'

interface NewSeries {
  name: string
  description: string
  target_folder: string
  gids: string[]
}

export function createSeries(input: NewSeries): Promise<number> {
  return Call.ByName(service + '.CreateSeries', input)
}

export interface SeriesSummary extends Omit<NewSeries, 'gids'> {
  id: number
  cross_folder: boolean
  count: number
}

export function listSeries(): Promise<SeriesSummary[]> {
  return Call.ByName(service + '.ListSeries')
}

export function addMembers(id: number, gids: string[]): Promise<void> {
  return Call.ByName(service + '.AddSeriesMembers', id, gids.map(gid => ({ gid })))
}

interface SeriesMember {
  gid: string
  title: string
  chapter: string
  is_special: boolean
  sp: string
  sort_order: number
}

export interface Series extends SeriesSummary {
  members: SeriesMember[]
}

export function getSeries(id: number): Promise<Series> {
  return Call.ByName(service + '.Series', id)
}

export function updateSeries(id: number, name: string): Promise<void> {
  return Call.ByName(service + '.UpdateSeries', id, { name })
}

export function removeMember(id: number, gid: string): Promise<void> {
  return Call.ByName(service + '.RemoveSeriesMember', id, gid)
}

export function deleteSeries(id: number): Promise<void> {
  return Call.ByName(service + '.DeleteSeries', id)
}

export function setChapter(id: number, gid: string, chapter: string): Promise<void> {
  return Call.ByName(service + '.ReorderSeries', id, [{ gid, chapter }])
}

interface DetectedMember {
  gid: string
  title: string
  chapter: string
}

export interface SeriesPreview {
  token: string
  groups: {
    name: string
    target_folder: string
    members: DetectedMember[]
    candidates: { id: number; name: string }[]
  }[]
  singles: DetectedMember[]
  skipped: DetectedMember[]
}

export function detectSeries(gids: string[]): Promise<SeriesPreview> {
  return Call.ByName(service + '.DetectSeries', gids)
}

type SeriesChoice = { existing_id: number } | { new_name: string }

export function applyDetectedSeries(gids: string[], token: string, choices: SeriesChoice[]): Promise<{ created: number; linked: number }> {
  return Call.ByName(service + '.ApplyDetectedSeries', gids, token, choices)
}
