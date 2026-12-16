import assert from 'node:assert/strict';
import test from 'node:test';
import { app } from '../../src/ehv_organizer/frontend/src/app.js';

function setup(t, response = { status: 'started' }) {
    const { fetch, EventSource } = globalThis;
    t.after(() => Object.assign(globalThis, { fetch, EventSource }));
    globalThis.fetch = async () => new Response(JSON.stringify(response));
    const streams = [];
    globalThis.EventSource = class {
        constructor() { streams.push(this); }
        close() { this.closed = true; }
        emit(progress) { this.onmessage?.({ data: JSON.stringify(progress) }); }
    };
    const view = app();
    view.selectedDirectory = { children: [{ gid: 'ehv:42' }, { gid: 'ehv:50' }] };
    view.showToast = (message, type) => { view.toast = { message, type }; };
    view.askConfirm = async () => true;
    view.loadMangaList = view.loadTreeData = view.updateStats = view.selectManga = () => {};
    return { view, streams };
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
    view.selectManga = () => { refreshed++; };
    await view.fetchMangaTags();
    assert.equal(refreshed, 0);
    assert.equal(view.fetchingMangaTags, true);
    streams[0].emit({
        status: 'completed', phase: 'fetching_tags',
        result: { fetched: 0, skipped: 1, errors: ['标签拉取失败'] },
    });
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
    view.selectManga = gid => refreshed.push(gid);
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
