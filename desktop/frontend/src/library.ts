import { Call } from '@wailsio/runtime'

export interface Manga {
  gid: string
  title: string
  final_title: string
  has_token: boolean
  category: string
  language: string
  status: 'pending' | 'organized' | 'packed' | 'error'
  updated_at: string
}

export interface Page {
  name: string
  total: number
  page: number
  page_size: number
  items: Manga[]
}

const service = 'github.com/ulleo/ehv-organizer/desktop/internal/library.Service'

export function openLibrary(): Promise<Page | null> {
  return Call.ByName(service + '.Open')
}

export function listManga(page: number): Promise<Page> {
  return Call.ByName(service + '.List', page)
}
