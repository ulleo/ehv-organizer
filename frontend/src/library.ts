import { Call, dialogs, service } from './bridge'
export { dialogs, service }

export interface Manga {
  gid: string
  title: string
  final_title: string
  has_token: boolean
  category: string
  language: string
  status: 'pending' | 'organized' | 'packed' | 'error'
  created_at?: string
  updated_at: string
}

export interface Page {
  writable?: boolean
  stats: Record<Manga['status'] | 'total', number>
  name: string
  total: number
  page: number
  page_size: number
  items: Manga[]
}

export function openLibrary(): Promise<Page | null> {
  return Call.ByName(service + '.Open')
}

export function searchManga(page: number, title: string, status: string): Promise<Page> {
  return Call.ByName(service + '.Search', page, title, status)
}

export interface Tag {
  id: number
  namespace: string
  name: string
  display_name: string
  origin: string
}

export interface Detail extends Manga {
  title_japanese: string
  sub_title: string
  target_folder: string
  notes: string
  source_path: string
  source_exists: boolean
  packed_path: string
  is_special: boolean
  tags: Tag[]
  series: { id: number; name: string; chapter: string; label?: string }[]
}

export function getDetail(gid: string): Promise<Detail> {
  return Call.ByName(service + '.Detail', gid)
}

export function visitGallery(gid: string): Promise<void> {
  return Call.ByName(dialogs + '.VisitGallery', gid)
}

export interface TreeNode {
  name: string
  search_titles?: string[]
  search_tags?: string[]
  status: Manga['status'] | ''
  series_id?: number
  gid?: string
  ambiguous?: boolean
  is_special?: boolean
  children?: TreeNode[]
}

export function loadTree(): Promise<TreeNode[]> {
  return Call.ByName(service + '.Tree')
}

export type Editable = Pick<Detail, 'is_special' | 'title' | 'title_japanese' | 'final_title' | 'sub_title' | 'language' | 'category' | 'notes' | 'status'>

export type TagKey = Pick<Tag, 'namespace' | 'name'>

export function searchByTag(page: number, { namespace, name }: TagKey, status: string): Promise<Page> {
  return Call.ByName(service + '.SearchByTag', page, { namespace, name }, status)
}

export interface TagSuggestion extends TagKey {
  display_name: string | null
  usage: number
}

export function tagNamespaces(): Promise<string[]> {
  return Call.ByName(service + '.TagNamespaces')
}

export function searchTags(query: string, namespace: string): Promise<TagSuggestion[]> {
  return Call.ByName(service + '.SearchTags', query, namespace, 20)
}

export interface MangaEdit extends Partial<Editable> {
  tags?: TagKey[]
  original_tags?: TagKey[]
}

export function setTagManual(gid: string, key: TagKey, manual: boolean): Promise<Detail> {
  return Call.ByName(service + '.SetTagManual', gid, key, manual)
}

export function saveManga(gid: string, edit: MangaEdit): Promise<Detail> {
  return Call.ByName(service + '.SaveManga', gid, edit)
}

export function packManga(gid: string): Promise<{ path: string; pages: number; skipped: string[] }> {
  return Call.ByName(service + '.Pack', gid)
}

export function organize(gid: string): Promise<void> {
  return Call.ByName(service + '.Organize', gid)
}

export function moveToTag(gid: string, { namespace, name }: TagKey): Promise<void> {
  return Call.ByName(service + '.MoveToTag', gid, { namespace, name })
}

export function moveToFolder(gid: string, folder: string): Promise<void> {
  return Call.ByName(service + '.MoveManga', gid, { target_folder: folder })
}

export interface Removal {
  gid: string
  title: string
  root: string
  path: string
  warning: string
  confirmation: string
  permanent: boolean
  removed: boolean
}

export function prepareRemoval(gid: string): Promise<Removal> {
  return Call.ByName(service + '.PrepareRemoval', gid)
}

export function removeArchive(gid: string, confirmation: string): Promise<Removal> {
  return Call.ByName(service + '.RemoveArchive', gid, confirmation)
}
