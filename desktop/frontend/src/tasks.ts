import { computed, inject, onUnmounted, provide, reactive, ref, type InjectionKey } from 'vue'
import { taskProgress, taskSeen, type TaskProgress } from './taskApi'

const key: InjectionKey<ReturnType<typeof provideTasks>> = Symbol('tasks')

export function createSinglePack() {
  return reactive({ gid: '', busy: false, failed: false, message: '', warnings: [] as string[] })
}

export function provideTasks(refresh: () => void) {
  const progress = ref<TaskProgress>()
  const tracking = ref(false)
  const singlePack = createSinglePack()
  const running = computed(() => tracking.value || singlePack.busy)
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
        tracking.value = true
        progress.value = snapshot
        timer = setTimeout(() => track(snapshot.task_id, request), 400)
        return
      }
      // A restored terminal notification can be acknowledged in the background.
      if (!id) tracking.value = false
      const show = snapshot.task_id && !snapshot.seen && await taskSeen(snapshot.task_id)
      if (generation !== request) return
      progress.value = show ? snapshot : undefined
      if (id || show) refresh()
    } catch (cause) {
      if (generation !== request) return
      progress.value = undefined
      error.value = cause instanceof Error ? cause.message : '无法读取后台任务，请刷新窗口。'
    }
    if (generation === request) tracking.value = false
  }

  async function start(launch: () => Promise<string>) {
    if (running.value) return
    const request = ++generation
    progress.value = undefined
    error.value = ''
    tracking.value = true
    try {
      const id = await launch()
      if (generation === request) await track(id, request)
    } catch (cause) {
      tracking.value = false
      error.value = cause instanceof Error ? cause.message : '无法启动后台任务。'
    }
  }

  function restoreTasks(writable: boolean) {
    generation++
    clearTimeout(timer)
    progress.value = undefined
    error.value = ''
    singlePack.gid = ''
    // A reopened window may still have a live task until the first snapshot arrives.
    tracking.value = writable
    if (writable) void track('', generation)
  }
  onUnmounted(() => {
    generation++
    clearTimeout(timer)
  })
  const tasks = { restoreTasks, start, progress, running, singlePack, error }
  provide(key, tasks)
  return tasks
}

export function useTasks() {
  return inject(key, undefined)
}
