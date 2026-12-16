import assert from 'node:assert/strict';
import test from 'node:test';
import { app } from '../../src/ehv_organizer/frontend/src/app.js';

function setup(t, response = { status: 'started' }) {
    const { fetch, EventSource, sessionStorage } = globalThis;
    t.after(() => Object.assign(globalThis, { fetch, EventSource, sessionStorage }));
    const stored = new Map();
    globalThis.sessionStorage = {
        getItem: key => stored.get(key) ?? null,
        setItem: (key, value) => stored.set(key, String(value)),
        removeItem: key => stored.delete(key),
    };
    globalThis.fetch = async () => new Response(JSON.stringify(response));
    const streams = [];
    globalThis.EventSource = class {
        static CLOSED = 2;
        constructor(url) { this.url = url; streams.push(this); }
        close() { this.closed = true; }
        emit(progress) { return this.onmessage?.({ data: JSON.stringify(progress) }); }
    };
    return { view: createView(), streams };
}

function createView() {
    const view = app();
    view.selectedDirectory = { children: [{ gid: 'ehv:42' }, { gid: 'ehv:50' }] };
    view.showToast = (message, type) => { view.toast = { message, type }; };
    view.askConfirm = async () => true;
    view.loadMangaList = view.loadTreeData = view.updateStats = () => {};
    return view;
}

const partialPack = {
    status: 'completed', phase: 'packing',
    result: { total: 2, packed: 1, failed: 1, skipped_unchanged: 0,
              errors: ['ehv:42: 名称冲突：普通名称和 GID 后缀名称均被占用'] },
};

for (const action of ['batchPack', 'packAll', 'resumeRunningTask']) {
    test(`${action} 向用户显示局部失败及冲突原因`, async (t) => {
        const snapshot = action === 'resumeRunningTask' ? { status: 'running', phase: 'packing' } : undefined;
        const { view, streams } = setup(t, snapshot);
        await view[action]();
        assert.equal(view.packingManga, true);
        streams[0].emit(partialPack);
        assert.equal(view.toast.type, 'error');
        assert.match(view.toast.message, /1 成功.*1 失败/);
        assert.match(view.toast.message, /ehv:42.*名称冲突/);
        assert.equal(view.packingManga, false);
        assert.equal(streams[0].closed, true);
    });
}

test('启动确认后再订阅，第一帧即成功时也能完成', async (t) => {
    const { view, streams } = setup(t);
    const started = view.batchPack();
    assert.equal(streams.length, 0);
    await started;
    streams[0].emit({
        status: 'completed', phase: 'packing',
        result: { packed: 1, skipped_unchanged: 1, failed: 0, errors: [] },
    });
    assert.equal(view.toast.type, 'success');
    assert.match(view.toast.message, /1 成功.*1 跳过.*0 失败/);
    assert.equal(view.packingManga, false);
});

test('拒绝启动时不接管其他任务的进度或遗留忙碌状态', async (t) => {
    const { view, streams } = setup(t, { status: 'error', message: '任务忙' });
    await view.batchPack();
    assert.equal(view.toast.type, 'error');
    assert.match(view.toast.message, /任务忙/);
    assert.equal(view.packingManga, false);
    assert.notEqual(view.taskProgress.status, 'running');
    assert.equal(streams.length, 0);
});

test('启动失败立即显示原因，刷新不再重复提示失败的任务', async (t) => {
    const failure = { task_id: 'A', message: '后台线程启动失败' };
    const { view, streams } = setup(t, { ...failure, status: 'error' });
    await view.triggerScan();
    assert.equal(view.taskRunning, false);
    assert.match(view.toast.message, /后台线程启动失败/);
    globalThis.fetch = async () => Response.json({ ...failure, status: 'failed' });
    const reloaded = createView();
    await reloaded.resumeRunningTask();
    assert.equal(reloaded.taskProgress.status, 'idle');
    assert.equal(streams.length, 0);
});

test('刷新恢复的任务失败时提示原因，旧连接的事件不能覆盖新任务', async (t) => {
    const { view, streams } = setup(t, { status: 'running', phase: 'packing' });
    await view.resumeRunningTask();
    streams[0].emit({ status: 'failed', phase: 'packing', message: '入库目录不可用' });
    assert.equal(view.toast.type, 'error');
    assert.match(view.toast.message, /入库目录不可用/);
    assert.equal(view.packingManga, false);

    globalThis.fetch = async () => new Response(JSON.stringify({ status: 'started' }));
    await view.triggerScan();
    streams[0].emit(partialPack);
    assert.equal(view.scanning, true);
    streams[1].emit({ status: 'failed', phase: 'scanning', message: '扫描出错' });
    assert.equal(view.scanning, false);
    assert.equal(view.toast.type, 'error');
    assert.match(view.toast.message, /扫描出错/);
});

test('单本拉取标签需等到终态才更新详情，错误不报成功', async (t) => {
    const { view, streams } = setup(t);
    view.selectedManga = { gid: 'ehv:42' };
    let refreshed = 0;
    globalThis.fetch = async url => {
        if (url === '/api/tags/fetch') return Response.json({ status: 'started' });
        refreshed++;
        return Response.json(view.selectedManga);
    };
    await view.fetchMangaTags();
    assert.equal(refreshed, 0);
    assert.equal(view.fetchingMangaTags, true);
    await streams[0].emit({
        status: 'completed', phase: 'fetching_tags',
        result: { fetched: 0, skipped: 1, errors: ['标签拉取失败'] },
    });
    assert.equal(refreshed, 1);
    assert.equal(view.fetchingMangaTags, false);
    assert.equal(view.toast.type, 'error');
    assert.match(view.toast.message, /标签拉取失败/);
});

test('打包有警告时同时显示成功数和待处理的旧件', async (t) => {
    const { view, streams } = setup(t);
    await view.packAll();
    streams[0].emit({
        status: 'completed', phase: 'packing',
        result: { packed: 1, skipped_unchanged: 0, failed: 0,
                  warnings: ['ehv:42: 旧件清理失败：Artist/Book.cbz'] },
    });
    assert.match(view.toast.message, /1 成功/);
    assert.match(view.toast.message, /旧件清理失败.*Book\.cbz/);
});

test('断线重连后继续接收终态，未完成前其他操作不得覆盖连接', async (t) => {
    const { view, streams } = setup(t);
    await view.batchPack();
    streams[0].readyState = 0; // EventSource.CONNECTING
    streams[0].onerror();
    await view.batchOrganize();
    assert.equal(view.organizingManga, false);
    assert.equal(streams.length, 1);
    assert.equal(view.packingManga, true);
    streams[0].emit(partialPack);
    assert.match(view.toast.message, /名称冲突/);
    assert.equal(view.packingManga, false);
});

test('单本拉取结束不能覆盖用户刚切换到的另一本漫画', async (t) => {
    const { view, streams } = setup(t);
    view.selectedManga = { gid: 'ehv:42' };
    const refreshed = [];
    globalThis.fetch = async url => {
        if (url === '/api/tags/fetch') return Response.json({ status: 'started' });
        refreshed.push(url);
        return Response.json(view.selectedManga);
    };
    const start = view.fetchMangaTags();
    view.selectedManga = { gid: 'ehv:50' };
    await start;
    streams[0].emit({
        status: 'completed', phase: 'fetching_tags',
        result: { fetched: 1, skipped: 0, errors: [] },
    });
    assert.deepEqual(refreshed, []);
});

test('同批出现多条失败与清理警告时分别摘要，保留总失败数', async (t) => {
    const { view, streams } = setup(t);
    await view.packAll();
    streams[0].emit({
        status: 'completed', phase: 'packing',
        result: { packed: 1, skipped_unchanged: 0, failed: 10,
                  errors: Array.from({ length: 10 }, (_, i) => `ehv:${i}: 名称冲突`),
                  warnings: ['ehv:42: 旧件清理失败：Artist/Book.cbz'] },
    });
    assert.equal(view.toast.type, 'error');
    assert.match(view.toast.message, /10 失败.*ehv:0.*名称冲突.*旧件清理失败/);
    assert.doesNotMatch(view.toast.message, /ehv:9:/);
});

test('恢复时无法建立连接不应遗留运行状态', async (t) => {
    const { view } = setup(t, { status: 'running', phase: 'packing' });
    globalThis.EventSource = class { constructor() { throw new Error('连接失败'); } };
    await view.resumeRunningTask();
    assert.equal(view.packingManga, false);
    assert.equal(view.toast.type, 'error');
});

test('无任务 ID 的旧接口丢失进度时释放忙碌状态并提示核实', async (t) => {
    const { view, streams } = setup(t);
    await view.triggerScan();
    streams[0].emit({ status: 'idle' });
    assert.equal(view.taskRunning, false);
    assert.equal(view.toast.type, 'error');
    assert.ok(streams[0].closed);
});

test('仅消费本次 POST 返回的任务，忽略其他任务和无 ID 的帧', async (t) => {
    const { view, streams } = setup(t, { status: 'started', task_id: 'A' });
    await view.batchPack();
    assert.equal(streams[0].url, '/api/progress/stream?task_id=A');
    streams[0].emit({ status: 'failed', task_id: 'B', message: '其他任务' });
    streams[0].emit(partialPack);
    assert.ok(view.packingManga);
    await streams[0].emit({ ...partialPack, task_id: 'A' });
    assert.match(view.toast.message, /名称冲突/);
    assert.ok(streams[0].closed);
    globalThis.fetch = async () => Response.json({ ...partialPack, task_id: 'A' });
    const reloaded = createView();
    await reloaded.resumeRunningTask();
    assert.equal(reloaded.taskProgress.status, 'idle');
});

test('初始快照迟到时不会覆盖本页已经完成的任务', async (t) => {
    const { view, streams } = setup(t);
    const snapshot = Promise.withResolvers();
    globalThis.fetch = () => snapshot.promise;
    const resume = view.resumeRunningTask();
    globalThis.fetch = async () => Response.json({ status: 'started', task_id: 'B' });
    await view.batchPack();
    await streams[0].emit({ ...partialPack, task_id: 'B' });
    snapshot.resolve(Response.json({ task_id: 'A', status: 'running', phase: 'scanning' }));
    await resume;
    assert.equal(view.taskProgress.task_id, 'B');
    assert.equal(view.taskRunning, false);
    assert.equal(streams.length, 1);
});

test('浏览器禁用会话存储时仍能按任务 ID 订阅和显示结果', async (t) => {
    const { view, streams } = setup(t, { status: 'started', task_id: 'A' });
    globalThis.sessionStorage = undefined;
    await view.batchPack();
    assert.equal(streams[0].url, '/api/progress/stream?task_id=A');
    await streams[0].emit({ ...partialPack, task_id: 'A' });
    assert.match(view.toast.message, /名称冲突/);
});

test('刷新期间已完成的任务按 ID 恢复，部分失败只报告一次', async (t) => {
    const { view, streams } = setup(t, { status: 'started', task_id: 'A' });
    await view.batchPack();
    const requests = [];
    globalThis.fetch = async url => {
        requests.push(url);
        return Response.json(url.endsWith('?task_id=A')
            ? { ...partialPack, task_id: 'A' }
            : { status: 'failed', task_id: 'B', message: '其他任务' });
    };
    const reloaded = createView();
    await reloaded.resumeRunningTask();
    assert.equal(reloaded.toast.type, 'error');
    assert.match(reloaded.toast.message, /1 成功.*1 失败.*名称冲突/);
    const next = createView();
    await next.resumeRunningTask();
    assert.equal(next.taskProgress.status, 'idle');
    assert.deepEqual(requests, ['/api/scan/progress?task_id=A', '/api/scan/progress']);
    assert.equal(streams.length, 1);
});

test('从运行中快照订阅时锁定任务 ID，永久断线后刷新仍能收到失败原因', async (t) => {
    const { view, streams } = setup(t, { task_id: 'scan', status: 'running', phase: 'scanning' });
    await view.resumeRunningTask();
    assert.equal(streams[0].url, '/api/progress/stream?task_id=scan');
    streams[0].readyState = EventSource.CLOSED;
    streams[0].onerror();
    assert.equal(view.taskRunning, false);
    assert.match(view.toast.message, /刷新/);
    globalThis.fetch = async () => Response.json({
        status: 'failed', task_id: 'scan', phase: 'scanning', message: '事务回滚',
    });
    const reloaded = createView();
    await reloaded.resumeRunningTask();
    assert.equal(reloaded.toast.type, 'error');
    assert.match(reloaded.toast.message, /事务回滚/);
});

test('恢复已过期任务给出提示，后续刷新不再请求旧 ID', async (t) => {
    const { view } = setup(t, { status: 'started', task_id: 'expired' });
    await view.triggerScan();
    const requests = [];
    globalThis.fetch = async url => {
        requests.push(url);
        return Response.json({ detail: '任务已过期' }, { status: 404 });
    };
    const reloaded = createView();
    await reloaded.resumeRunningTask();
    assert.equal(reloaded.toast.type, 'error');
    assert.equal(reloaded.taskRunning, false);
    await createView().resumeRunningTask();
    assert.deepEqual(requests, ['/api/scan/progress?task_id=expired', '/api/scan/progress']);
});

test('任务运行时打开详情，任务失败也要保留草稿并刷新未编辑字段', async (t) => {
    const { view, streams } = setup(t);
    await view.triggerScan();
    let manga = { gid: 'ehv:42', title: '原题', notes: '旧备注', status: 'packed', tags: [] };
    globalThis.fetch = async () => Response.json(manga);
    await view.selectManga(manga.gid);
    view.editForm.notes = '草稿';
    view.newTag.name = '输入中';
    manga = { ...manga, title: '新题', status: 'organized', tags: [{ namespace: 'artist', name: 'A' }] };
    await streams[0].emit({ status: 'failed', phase: 'scanning', message: '扫描失败' });
    assert.equal(view.editForm.notes, '草稿');
    assert.equal(view.newTag.name, '输入中');
    assert.equal(view.editForm.status, 'organized');
    assert.equal(view.editForm.title, '新题');
    assert.equal(view.editForm.tags[0].name, 'A');
    assert.equal(view.selectedManga.notes, '旧备注');
    assert.equal(view.selectedManga.status, 'organized');
});

test('等待任务详情响应时继续编辑或切换漫画，迟到的响应不会覆盖用户操作', async (t) => {
    const { view, streams } = setup(t);
    const manga = { gid: 'ehv:42', title: '原题', status: 'packed', tags: [] };
    globalThis.fetch = async () => Response.json(manga);
    await view.selectManga(manga.gid);
    for (const switchBook of [false, true]) {
        globalThis.fetch = async () => Response.json({ status: 'started' });
        await view.batchPack();
        const detail = Promise.withResolvers();
        globalThis.fetch = () => detail.promise;
        const refresh = streams.at(-1).emit(partialPack);
        if (switchBook) {
            globalThis.fetch = async () => Response.json({ gid: 'ehv:50', title: '另一本' });
            await view.selectManga('ehv:50');
        }
        view.editForm.title = '草稿';
        view.editForm.tags.push({ namespace: 'artist', name: '手动' });
        detail.resolve(Response.json({ ...manga, title: '已更新', status: 'organized' }));
        await refresh;
        assert.equal(view.selectedManga.gid, switchBook ? 'ehv:50' : manga.gid);
        assert.equal(view.selectedManga.title, switchBook ? '另一本' : '已更新');
        assert.equal(view.editForm.title, '草稿');
        assert.equal(view.editForm.tags[0].name, '手动');
    }
});

test('保存后迟到的任务详情不能回退备注和入库状态，也不会污染下一次保存', async (t) => {
    const { view, streams } = setup(t);
    const original = { gid: 'ehv:42', title: '原题', notes: '旧备注', status: 'packed' };
    globalThis.fetch = async () => Response.json(original);
    await view.selectManga(original.gid);
    globalThis.fetch = async () => Response.json({ status: 'started' });
    await view.batchPack();

    const detail = Promise.withResolvers();
    const saves = [];
    globalThis.fetch = (url, options = {}) => {
        if (options.method !== 'PUT') return detail.promise;
        const changes = JSON.parse(options.body);
        saves.push(changes);
        return Response.json({ ...original, ...changes, status: 'organized' });
    };
    const refresh = streams[0].emit(partialPack);
    view.editForm.notes = '已保存的新备注';
    await view.saveManga();
    detail.resolve(Response.json(original));
    await refresh;
    assert.equal(view.selectedManga.notes, '已保存的新备注');
    assert.equal(view.selectedManga.status, 'organized');
    assert.equal(view.editForm.notes, '已保存的新备注');
    assert.equal(view.editForm.status, 'organized');

    view.editForm.title = '改题';
    await view.saveManga();
    assert.equal(saves[1].notes, '已保存的新备注');
});

test('同一本漫画发起新刷新或重新选中后忽略旧详情响应', async (t) => {
    const { view } = setup(t);
    const original = { gid: 'ehv:42', title: '原题', status: 'packed' };
    globalThis.fetch = async () => Response.json(original);
    await view.selectManga(original.gid);
    for (const action of ['refreshMangaDetail', 'selectManga']) {
        const detail = Promise.withResolvers();
        globalThis.fetch = () => detail.promise;
        const refresh = view.refreshMangaDetail(original.gid);
        globalThis.fetch = async () => Response.json({ ...original, title: '最新标题', status: 'organized' });
        await view[action](original.gid);
        detail.resolve(Response.json(original));
        await refresh;
        assert.equal(view.selectedManga.title, '最新标题');
        assert.equal(view.editForm.status, 'organized');
    }
});

test('保存返回时已换书，保留当前作品的编辑并允许其详情刷新', async (t) => {
    const { view } = setup(t);
    const original = { gid: 'ehv:42', title: '原题', status: 'packed' };
    globalThis.fetch = async () => Response.json(original);
    await view.selectManga(original.gid);
    const save = Promise.withResolvers();
    globalThis.fetch = () => save.promise;
    const saving = view.saveManga();
    const other = { gid: 'ehv:50', title: '另一本', status: 'packed' };
    globalThis.fetch = async () => Response.json(other);
    await view.selectManga(other.gid);
    view.editForm.notes = '另一本的草稿';
    const detail = Promise.withResolvers();
    globalThis.fetch = () => detail.promise;
    const refresh = view.refreshMangaDetail(other.gid);
    save.resolve(Response.json(original));
    await saving;
    detail.resolve(Response.json({ ...other, status: 'organized' }));
    await refresh;
    assert.equal(view.selectedManga.gid, other.gid);
    assert.equal(view.editForm.notes, '另一本的草稿');
    assert.equal(view.editForm.status, 'organized');
});

test('重新打开详情发出的 GET 也不能覆盖之后成功保存的同一本漫画', async (t) => {
    const { view } = setup(t);
    const manga = { gid: 'ehv:42', notes: '旧备注', status: 'packed' };
    globalThis.fetch = async () => Response.json(manga);
    await view.selectManga(manga.gid);
    const detail = Promise.withResolvers();
    globalThis.fetch = () => detail.promise;
    const selection = view.selectManga(manga.gid);
    view.editForm.notes = '新备注';
    globalThis.fetch = async () => Response.json({ ...manga, notes: '新备注', status: 'organized' });
    await view.saveManga();
    detail.resolve(Response.json(manga));
    await selection;
    assert.equal(view.editForm.notes, '新备注');
    assert.equal(view.selectedManga.status, 'organized');
});

test('换书途中旧书刷新不能取消换书，切换目录后迟到的选择不会再打开详情', async (t) => {
    const { view } = setup(t);
    const original = { gid: 'ehv:42' };
    const other = { gid: 'ehv:50' };
    globalThis.fetch = async () => Response.json(original);
    await view.selectManga(original.gid);
    const detail = Promise.withResolvers();
    globalThis.fetch = () => detail.promise;
    const selection = view.selectManga(other.gid);
    globalThis.fetch = async () => Response.json(original);
    await view.refreshMangaDetail(original.gid);
    detail.resolve(Response.json(other));
    await selection;
    assert.equal(view.selectedManga.gid, other.gid);

    const back = view.selectManga(original.gid);
    view.selectDirectory('folder');
    await back;
    assert.equal(view.selectedManga, null);
});

test('任务刷新后移除新增标签，保存后的补读不能重新添加', async (t) => {
    const { view } = setup(t);
    const original = { gid: 'ehv:42', tags: [] };
    const latest = { ...original, tags: [{ namespace: 'artist', name: 'A' }] };
    globalThis.fetch = async () => Response.json(original);
    await view.selectManga(original.gid);
    const save = Promise.withResolvers();
    globalThis.fetch = () => save.promise;
    const saving = view.saveManga();
    globalThis.fetch = async () => Response.json(latest);
    await view.refreshMangaDetail(original.gid);
    assert.equal(view.editForm.tags[0].name, 'A');
    view.removeTag(0);
    save.resolve(Response.json(original));
    await saving;
    assert.deepEqual(view.editForm.tags, []);
    assert.equal(view.selectedManga.tags[0].name, 'A');
});

test('保存后的补读失败时仍接收先前发起的任务刷新，改题不清空新标签', async (t) => {
    const { view } = setup(t);
    const original = { gid: 'ehv:42', tags: [], status: 'packed' };
    const latest = { ...original, tags: [{ namespace: 'artist', name: 'A' }], status: 'organized' };
    globalThis.fetch = async () => Response.json(original);
    await view.selectManga(original.gid);
    const save = Promise.withResolvers();
    const detail = Promise.withResolvers();
    globalThis.fetch = () => save.promise;
    const saving = view.saveManga();
    globalThis.fetch = () => detail.promise;
    const refresh = view.refreshMangaDetail(original.gid);
    globalThis.fetch = async () => Response.json({}, { status: 503 });
    save.resolve(Response.json(original));
    await saving;
    assert.match(view.toast.message, /刷新失败/);
    detail.resolve(Response.json(latest));
    await refresh;
    assert.equal(view.editForm.status, 'organized');
    let update;
    globalThis.fetch = async (url, options) => {
        update = JSON.parse(options.body);
        return Response.json(latest);
    };
    view.editForm.title = '改题';
    await view.saveManga();
    assert.deepEqual(update.tags, latest.tags);
});

for (const saveFirst of [true, false]) {
    test(`保存时将备注改回原值，${saveFirst ? '保存' : '任务刷新'}响应先到都应保留这次修改`, async (t) => {
        const { view } = setup(t);
        const original = { gid: 'ehv:42', notes: '原备注' };
        const saved = { ...original, notes: '保存的备注' };
        globalThis.fetch = async () => Response.json(original);
        await view.selectManga(original.gid);
        const save = Promise.withResolvers();
        const detail = Promise.withResolvers();
        globalThis.fetch = () => save.promise;
        view.editForm.notes = saved.notes;
        const saving = view.saveManga();
        view.editForm.notes = original.notes;
        globalThis.fetch = () => detail.promise;
        const refresh = view.refreshMangaDetail(original.gid);
        globalThis.fetch = async () => Response.json(saved);
        if (!saveFirst) {
            detail.resolve(Response.json(saved));
            await refresh;
        }
        save.resolve(Response.json(saved));
        await saving;
        if (saveFirst) {
            detail.resolve(Response.json(saved));
            await refresh;
        }
        assert.equal(view.selectedManga.notes, saved.notes);
        assert.equal(view.editForm.notes, original.notes);
    });

    test(`保存期间任务刷新，${saveFirst ? '保存' : '刷新'}响应先到仍保留最新标签、状态和后续草稿`, async (t) => {
        const { view, streams } = setup(t);
        await view.triggerFetchTags();
        const original = { gid: 'ehv:42', notes: '原备注', status: 'packed',
            tags: saveFirst ? [] : [{ namespace: 'artist', name: '旧作者' }] };
        globalThis.fetch = async () => Response.json(original);
        await view.selectManga(original.gid);
        const saved = { ...original, notes: '已保存', tags: [] };
        const latest = { ...saved, status: 'organized', tags: [{ namespace: 'artist', name: 'A' }] };
        const save = Promise.withResolvers();
        const detail = Promise.withResolvers();
        const saves = [];
        let reads = 0;
        globalThis.fetch = (url, options = {}) => {
            if (options.method === 'PUT') {
                saves.push(JSON.parse(options.body));
                return saves.length === 1 ? save.promise : Response.json(latest);
            }
            return ++reads === 1 ? detail.promise : Response.json(latest);
        };
        view.editForm.notes = saved.notes;
        view.editForm.tags = [];
        const saving = view.saveManga();
        const refresh = streams[0].emit({
            status: 'completed', phase: 'fetching_tags', result: { fetched: 1, skipped: 0 },
        });
        view.editForm.notes = '下一次保存的草稿';
        if (saveFirst) {
            save.resolve(Response.json(saved));
            await saving;
            detail.resolve(Response.json(latest));
            await refresh;
        } else {
            detail.resolve(Response.json(latest));
            await refresh;
            save.resolve(Response.json(saved));
            await saving;
        }
        assert.equal(view.selectedManga.status, 'organized');
        assert.equal(view.editForm.status, 'organized');
        assert.equal(view.editForm.notes, '下一次保存的草稿');
        assert.equal(view.editForm.tags[0].name, 'A');
        view.editForm.title = '改题';
        await view.saveManga();
        assert.deepEqual(saves[1].tags, latest.tags);
    });
}

for (const failedFirst of [true, false]) {
    test(`保存失败时保留待重试草稿，${failedFirst ? '保存失败' : '后台刷新'}先返回`, async (t) => {
        const { view } = setup(t);
        const original = { gid: 'ehv:42', notes: '原备注', status: 'packed', tags: [] };
        globalThis.fetch = async () => Response.json(original);
        await view.selectManga(original.gid);
        const save = Promise.withResolvers();
        const detail = Promise.withResolvers();
        view.editForm.notes = '待重试';
        view.editForm.tags.push({ namespace: 'artist', name: '作者' });
        globalThis.fetch = () => save.promise;
        const saving = view.saveManga();
        globalThis.fetch = () => detail.promise;
        const refresh = view.refreshMangaDetail(original.gid);
        if (failedFirst) {
            save.resolve(Response.json({}, { status: 503 }));
            await saving;
        }
        detail.resolve(Response.json({ ...original, status: 'organized' }));
        await refresh;
        if (!failedFirst) {
            save.resolve(Response.json({}, { status: 503 }));
            await saving;
        }
        assert.match(view.toast.message, /保存失败/);
        assert.equal(view.editForm.status, 'organized');
        assert.equal(view.editForm.notes, '待重试');
        assert.equal(view.editForm.tags[0].name, '作者');
        let retry;
        globalThis.fetch = async (url, options) => {
            retry = JSON.parse(options.body);
            return Response.json({ ...original, ...retry });
        };
        await view.saveManga();
        assert.equal(retry.notes, '待重试');
        assert.equal(retry.tags[0].name, '作者');
    });
}

test('补读失败且后台迟到快照仍为保存前数据时，保留已确认的备注和标签', async (t) => {
    const { view } = setup(t);
    const original = { gid: 'ehv:42', notes: '原备注', status: 'packed', tags: [] };
    const saved = { ...original, notes: '新备注', status: 'organized', tags: [{ namespace: 'artist', name: 'A' }] };
    globalThis.fetch = async () => Response.json(original);
    await view.selectManga(original.gid);
    const save = Promise.withResolvers();
    const detail = Promise.withResolvers();
    view.editForm.notes = saved.notes;
    view.editForm.tags = saved.tags;
    globalThis.fetch = () => save.promise;
    const saving = view.saveManga();
    globalThis.fetch = () => detail.promise;
    const refresh = view.refreshMangaDetail(original.gid);
    globalThis.fetch = async () => Response.json({}, { status: 503 });
    save.resolve(Response.json(saved));
    await saving;
    detail.resolve(Response.json(original));
    await refresh;
    assert.equal(view.editForm.notes, saved.notes);
    assert.equal(view.editForm.tags[0].name, 'A');
    assert.equal(view.editForm.status, 'organized');
    assert.equal(view.selectedManga.notes, saved.notes);
});

test('保存时重开同一本，刷新已保存内容并保留新表单草稿', async (t) => {
    const { view } = setup(t);
    const original = { gid: 'ehv:42', notes: 'A', title: '旧标题', status: 'packed' };
    const saved = { ...original, notes: 'B', status: 'organized' };
    globalThis.fetch = async () => Response.json(original);
    await view.selectManga(original.gid);
    const save = Promise.withResolvers();
    globalThis.fetch = () => save.promise;
    view.editForm.notes = saved.notes;
    const saving = view.saveManga();
    globalThis.fetch = async () => Response.json(original);
    await view.selectManga(original.gid);
    view.editForm.title = '标题草稿';
    globalThis.fetch = async () => Response.json(saved);
    save.resolve(Response.json(saved));
    await saving;
    assert.equal(view.editForm.notes, saved.notes);
    assert.equal(view.editForm.status, saved.status);
    assert.equal(view.editForm.title, '标题草稿');
});

for (const saveFirst of [true, false]) {
    for (const versioned of [true, false]) {
        test(`补读失败，${saveFirst ? '保存' : '刷新'}先返回，保留${versioned ? '重打状态' : '后台新标签'}`, async (t) => {
            const { view } = setup(t);
            const tag = { namespace: 'artist', name: '新增' };
            const original = { gid: 'ehv:42', status: 'packed', tags: [{ namespace: 'artist', name: '旧' }] };
            const saved = { ...original, status: 'organized', tags: [] };
            const latest = { ...saved, status: versioned ? 'packed' : 'organized', tags: [tag] };
            if (versioned) {
                original.updated_at = '2026-12-17T00:00:00.000101';
                saved.updated_at = '2026-12-17T00:00:00.000102';
                latest.updated_at = '2026-12-17T00:00:00.000103';
            }
            globalThis.fetch = async () => Response.json(original);
            await view.selectManga(original.gid);
            const save = Promise.withResolvers();
            const detail = Promise.withResolvers();
            globalThis.fetch = () => save.promise;
            view.editForm.tags = [];
            const saving = view.saveManga();
            globalThis.fetch = () => detail.promise;
            const refreshing = view.refreshMangaDetail(original.gid);
            globalThis.fetch = async () => Response.json({}, { status: 503 });
            if (!saveFirst) {
                detail.resolve(Response.json(latest));
                await refreshing;
            }
            save.resolve(Response.json(saved));
            await saving;
            if (saveFirst) {
                detail.resolve(Response.json(latest));
                await refreshing;
            }
            assert.equal(view.editForm.status, latest.status);
            assert.equal(view.selectedManga.status, latest.status);
            assert.equal(view.editForm.tags[0].name, tag.name);
            let submitted;
            globalThis.fetch = async (url, options) => {
                submitted = JSON.parse(options.body);
                return Response.json(latest);
            };
            view.editForm.title = '改题';
            await view.saveManga();
            assert.deepEqual(submitted.tags, [tag]);
        });
    }
}

for (const saveFirst of [true, false]) {
    for (const beforePut of [true, false]) {
        test(`相同时间戳，${saveFirst ? '保存' : '刷新'}先返回，保护手动标签和${beforePut ? '保存结果' : '后续新增标签'}`, async (t) => {
            const { view } = setup(t);
            const manual = { namespace: 'artist', name: '手动', origin: 'manual' };
            const automatic = { namespace: 'artist', name: '自动', origin: 'exhentai' };
            const original = { gid: 'ehv:42', status: 'organized', tags: [], updated_at: '2026-12-17T00:00:00' };
            const saved = { ...original, tags: [manual] };
            const snapshot = { ...original, tags: beforePut ? [automatic] : [manual, automatic] };
            globalThis.fetch = async () => Response.json(original);
            await view.selectManga(original.gid);
            const save = Promise.withResolvers();
            const detail = Promise.withResolvers();
            globalThis.fetch = () => save.promise;
            view.editForm.tags.push(manual);
            const saving = view.saveManga();
            globalThis.fetch = () => detail.promise;
            const refreshing = view.refreshMangaDetail(original.gid);
            globalThis.fetch = async () => Response.json({}, { status: 503 });
            if (!saveFirst) {
                detail.resolve(Response.json(snapshot));
                await refreshing;
            }
            save.resolve(Response.json(saved));
            await saving;
            if (saveFirst) {
                detail.resolve(Response.json(snapshot));
                await refreshing;
            }
            const expected = beforePut ? saved.tags : snapshot.tags;
            assert.deepEqual(view.selectedManga.tags, expected);
            let submitted;
            globalThis.fetch = async (url, options) => {
                submitted = JSON.parse(options.body);
                return Response.json({ ...saved, tags: expected });
            };
            view.editForm.title = '改题';
            await view.saveManga();
            assert.deepEqual(submitted.tags, expected);
        });
    }
}
