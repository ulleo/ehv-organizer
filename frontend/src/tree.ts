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
