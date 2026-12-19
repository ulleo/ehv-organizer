import { computed, shallowReactive, shallowRef, watch, type Ref } from 'vue'
import type { TreeNode } from './library'

// A work can be listed under several series. Count each GID once in tree order.
export function directorySize(root: TreeNode, visit?: (gid: string, book: TreeNode, parent: TreeNode) => void) {
  const seen = new Set<string>()
  function walk(parent: TreeNode) {
    for (const child of parent.children ?? []) {
      if (!child.gid) walk(child)
      else if (!seen.has(child.gid)) {
        seen.add(child.gid)
        visit?.(child.gid, child, parent)
      }
    }
  }
  walk(root)
  return seen.size
}

export interface TreeFilters {
  keyword: string
  status: TreeNode['status']
}

// Normalize once per book across all its series. Keep tag boundaries intact.
function indexTags(roots: TreeNode[]) {
  const tags = new Map<string, string>()
  function index(node: TreeNode) {
    if (node.gid && node.search_tags?.length && !tags.has(node.gid)) {
      tags.set(node.gid, node.search_tags.join('\0').toLowerCase())
    }
    node.children?.forEach(index)
  }
  roots.forEach(index)
  return tags
}

// Filtering only affects rows. Panels and directory actions use the full nodes.
function filterTree(roots: TreeNode[], { keyword, status }: TreeFilters, tags?: Map<string, string>) {
  const query = keyword.toLowerCase()
  const gid = 'ehv:' + query.trim().replace(/^ehv:/, '')
  const visible = new Set<TreeNode>()
  const gidPath = new Set<TreeNode>()
  function matchesKeyword(node: TreeNode, statusMatch = true) {
    return !query || node.name.toLowerCase().includes(query)
      || (node.name === '_unknown' && !node.gid && '未分组'.includes(query))
      || !!node.search_titles?.some(title => title.toLowerCase().includes(query))
      || (statusMatch && !!node.gid && (node.gid === gid || !!tags?.get(node.gid)?.includes(query)))
  }
  function visit(node: TreeNode) {
    let statusMatch = !status || node.status === status
    if (node.gid === gid && statusMatch) gidPath.add(node)
    let keywordMatch = matchesKeyword(node, statusMatch)
    // Retain the legacy title and directory behavior. GID and tags match individual books.
    for (const child of node.children ?? []) {
      const found = visit(child)
      keywordMatch ||= found.keywordMatch
      statusMatch ||= found.statusMatch
      if (gidPath.has(child)) gidPath.add(node)
    }
    if (keywordMatch && statusMatch) visible.add(node)
    return { keywordMatch, statusMatch }
  }
  roots.forEach(visit)
  return { visible, gidPath, matchesKeyword }
}

function findPath(
  nodes: TreeNode[], match: (node: TreeNode, parent?: TreeNode) => boolean, parent?: TreeNode,
): TreeNode[] | undefined {
  for (const node of nodes) {
    if (match(node, parent)) return [node]
    if (!node.children) continue
    const found = findPath(node.children, match, node)
    if (found) return [node, ...found]
  }
}

function sameNode(node: TreeNode, target: TreeNode) {
  if (target.gid) return node.gid === target.gid
  if (target.series_id) return node.series_id === target.series_id
  return !node.gid && !node.series_id && node.name === target.name
}

// A series can span folders, and one book can appear in several series.
function preferredPath(
  nodes: TreeNode[], match: (node: TreeNode) => boolean, within?: TreeNode,
  matchesKeyword?: (node: TreeNode) => boolean,
) {
  const local = within && findPath(nodes, (node, parent) => match(node) && !!parent && sameNode(parent, within))
  if (local) return local
  const filtered = matchesKeyword && findPath(nodes, node => match(node) && matchesKeyword(node))
  return filtered ?? findPath(nodes, match)
}

export function useTreeNavigation(filters: Ref<TreeFilters>) {
  const roots = shallowRef<TreeNode[]>()
  const selected = shallowRef<TreeNode>()
  const tags = computed(() => indexTags(roots.value ?? []))
  const matches = computed(() => {
    if (!roots.value || (!filters.value.keyword && !filters.value.status)) return
    return filterTree(roots.value, filters.value, filters.value.keyword ? tags.value : undefined)
  })

  // Manual choices override a temporary GID expansion. A collapse only needs
  // remembering while this branch remains on a matching GID path.
  const manual = shallowReactive(new Map<TreeNode, boolean>())
  const rows = {
    get filtered() { return !!matches.value },
    get empty() { return matches.value?.visible.size === 0 },
    expanded: (node: TreeNode) => !node.gid && (manual.get(node) ?? !!matches.value?.gidPath.has(node)),
    visible: (node: TreeNode) => !matches.value || matches.value.visible.has(node),
    matchesGid: (node: TreeNode) => !!matches.value?.gidPath.has(node),
    children(node: TreeNode, peek: boolean) {
      if (!rows.expanded(node)) return peek ? node.children?.filter(child => child.series_id) : undefined
      // Keep hidden folders and series available as drag targets.
      const visible = matches.value?.visible
      return visible ? node.children?.filter(child => !child.gid || visible.has(child)) : node.children
    },
  }

  function resetSeries(folder: TreeNode) {
    for (const child of folder.children ?? []) if (child.series_id) manual.delete(child)
  }

  watch(matches, next => {
    for (const [node, open] of manual) {
      if (!open && !next?.gidPath.has(node)) manual.delete(node)
    }
  })

  function select(node: TreeNode) {
    selected.value = node
    if (node.gid) return
    if (!rows.expanded(node)) {
      manual.set(node, true)
      return
    }
    if (rows.matchesGid(node)) manual.set(node, false)
    else manual.delete(node)
    if (!node.series_id) resetSeries(node)
  }

  function folderOf(gid: string) {
    return findPath(roots.value ?? [], node => node.gid === gid)?.[0]
  }

  function locate(gid: string) {
    const nodes = roots.value ?? []
    const current = selected.value
    const path = current?.gid === gid
      ? findPath(nodes, node => node === current)
      : preferredPath(nodes, node => node.gid === gid, current, matches.value?.matchesKeyword)
    const book = path?.at(-1)
    if (!path || !book) return false
    const { keyword, status } = filters.value
    const keepKeyword = !matches.value || matches.value.matchesKeyword(book)
    const keepStatus = !status || book.status === status
    if (!keepKeyword || !keepStatus) {
      filters.value = { keyword: keepKeyword ? keyword : '', status: keepStatus ? status : '' }
    }
    for (const node of path) if (!node.gid) manual.set(node, true)
    selected.value = book
    return true
  }

  function replace(nodes: TreeNode[]) {
    const old = roots.value
    const previous = selected.value
    roots.value = nodes
    if (old && previous) {
      const parent = findPath(old, node => node === previous)?.at(-2)
      selected.value = preferredPath(nodes, node => sameNode(node, previous), parent)?.at(-1)
    }
    if (old && manual.size) {
      const before = new Map(manual)
      manual.clear()
      // Restore per folder, since the same series may occur in different folders.
      function restore(branches: TreeNode[], updated: TreeNode[]) {
        const byKey = new Map(branches.filter(n => !n.gid).map(n => [n.series_id ?? n.name, n]))
        for (const node of updated) {
          if (node.gid) continue
          const prior = byKey.get(node.series_id ?? node.name)
          if (!prior) continue
          const open = before.get(prior)
          if (open !== undefined) manual.set(node, open)
          // A temporary GID expansion can leave a manually opened series in a closed folder.
          if (!node.series_id && prior.children && node.children) {
            restore(prior.children, node.children)
          }
        }
      }
      restore(old, nodes)
    }
  }

  return { roots, selected, rows, select, locate, replace, folderOf }
}

export type TreeRows = ReturnType<typeof useTreeNavigation>['rows']
