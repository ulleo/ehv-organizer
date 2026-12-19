import { Events } from '@wailsio/runtime'
import { computed, inject, onUnmounted, provide, reactive, ref, type InjectionKey } from 'vue'
import { taskProgress, taskSeen, type TaskProgress } from './taskApi'

const key: InjectionKey<ReturnType<typeof provideTasks>> = Symbol('tasks')

export function createSinglePack() {
  return reactive({ gid: '', busy: false, failed: false, message: '', warnings: [] as string[] })
}

function newer(next: TaskProgress, last?: TaskProgress) {
  if (!last) return true
  if (last.status !== 'running') return false
  if (last.seq !== undefined && next.seq !== undefined) return next.seq > last.seq
  return next.status !== 'running' || last.seq === undefined
}

export function provideTasks(refresh: () => void) {
  const progress = ref<TaskProgress>()
  const tracking = ref(false)
  const singlePack = createSinglePack()
  const running = computed(() => tracking.value || singlePack.busy)
  const error = ref('')
  let generation = 0
  let timer: ReturnType<typeof setTimeout>
  let receive: ((snapshot: TaskProgress) => void) | undefined
  const unsubscribe = Events.On('ehv:task-progress', event => receive?.(event.data))

  function stop() {
    generation++
    clearTimeout(timer)
    receive = undefined
  }

  async function track(launch?: () => Promise<string>) {
    const request = ++generation
    tracking.value = true
    let id = ''
    // Events may arrive before launch returns or the restored task ID is known.
    const pending = new Map<string, TaskProgress>()
    receive = next => {
      if (!next?.task_id) return
      if (!id) {
        if (newer(next, pending.get(next.task_id))) pending.set(next.task_id, next)
      } else if (next.task_id === id && newer(next, progress.value)) {
        void update(next)
      }
    }

    function checkAfterSilence() {
      clearTimeout(timer)
      timer = setTimeout(read, 5000)
    }

    function fail(cause: unknown, fallback = '无法读取后台任务，请刷新窗口。') {
      stop()
      tracking.value = false
      progress.value = undefined
      error.value = cause instanceof Error ? cause.message : fallback
    }

    function takePending(taskId: string) {
      const queued = pending.get(taskId)
      pending.clear()
      return queued
    }

    async function update(snapshot: TaskProgress) {
      if (snapshot.status === 'running') {
        progress.value = snapshot
        checkAfterSilence()
        return
      }

      // Stop both sources before awaiting the acknowledgement of this result.
      stop()
      const terminal = generation
      if (!id) tracking.value = false
      try {
        const show = snapshot.task_id && !snapshot.seen && await taskSeen(snapshot.task_id)
        if (generation !== terminal) return
        progress.value = show ? snapshot : undefined
        if (id || show) refresh()
        tracking.value = false
      } catch (cause) {
        if (generation === terminal) fail(cause)
      }
    }

    async function read() {
      const before = progress.value
      try {
        let snapshot = await taskProgress(id)
        if (generation !== request) return
        if (!id && snapshot.status === 'running') {
          id = snapshot.task_id
          const queued = takePending(id)
          if (queued && newer(queued, snapshot)) snapshot = queued
        }
        if ((id && snapshot.task_id !== id) || !newer(snapshot, progress.value)) {
          if (progress.value === before) checkAfterSilence()
          return
        }
        await update(snapshot)
      } catch (cause) {
        if (generation === request && progress.value === before) fail(cause)
      }
    }

    if (launch) {
      try {
        id = await launch()
        if (generation !== request) return
      } catch (cause) {
        if (generation === request) fail(cause, '无法启动后台任务。')
        return
      }
    }
    const first = read()
    if (id) {
      const queued = takePending(id)
      if (queued) receive?.(queued)
    }
    await first
  }

  function start(launch: () => Promise<string>) {
    if (running.value) return
    progress.value = undefined
    error.value = ''
    return track(launch)
  }

  function restoreTasks(writable: boolean) {
    stop()
    progress.value = undefined
    error.value = ''
    singlePack.gid = ''
    tracking.value = writable
    if (writable) void track()
  }
  onUnmounted(() => {
    stop()
    unsubscribe()
  })
  const tasks = { restoreTasks, start, progress, running, singlePack, error }
  provide(key, tasks)
  return tasks
}

export function useTasks() {
  return inject(key, undefined)
}
