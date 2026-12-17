import { inject, onUnmounted, provide, ref, type InjectionKey } from 'vue'
import { taskProgress, taskSeen, type TaskProgress } from './taskApi'

const key: InjectionKey<ReturnType<typeof provideTasks>> = Symbol('tasks')

export function provideTasks(refresh: () => void) {
  const progress = ref<TaskProgress>()
  const running = ref(false)
  const error = ref('')
  let generation = 0
  let timer: ReturnType<typeof setTimeout>

  async function track(id: string, request: number) {
    try {
      const snapshot = await taskProgress(id)
      if (generation !== request) return
      if (id && id !== snapshot.task_id) {
        timer = setTimeout(() => track(id, request), 400)
        return
      }
      if (snapshot.status === 'running') {
        running.value = true
        progress.value = snapshot
        timer = setTimeout(() => track(snapshot.task_id, request), 400)
        return
      }
      const show = snapshot.task_id && !snapshot.seen && await taskSeen(snapshot.task_id)
      if (generation !== request) return
      if (show) {
        progress.value = snapshot
        refresh()
      } else {
        progress.value = undefined
      }
    } catch (cause) {
      if (generation !== request) return
      progress.value = undefined
      error.value = cause instanceof Error ? cause.message : '无法读取后台任务，请刷新窗口。'
    }
    if (generation === request) running.value = false
  }

  async function start(launch: () => Promise<string>) {
    if (running.value) return
    const request = ++generation
    progress.value = undefined
    error.value = ''
    running.value = true
    try {
      const id = await launch()
      if (generation === request) await track(id, request)
    } catch (cause) {
      running.value = false
      error.value = cause instanceof Error ? cause.message : '无法启动后台任务。'
    }
  }

  function restoreTasks(writable: boolean) {
    generation++
    clearTimeout(timer)
    progress.value = undefined
    error.value = ''
    running.value = false
    if (writable) void track('', generation)
  }
  onUnmounted(() => {
    generation++
    clearTimeout(timer)
  })
  const tasks = { restoreTasks, start, progress, running, error }
  provide(key, tasks)
  return tasks
}

export function useTasks() {
  return inject(key, undefined)
}
