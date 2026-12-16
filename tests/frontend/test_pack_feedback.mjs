import assert from 'node:assert/strict';
import test from 'node:test';
import { app } from '../../src/ehv_organizer/frontend/src/app.js';

test('批量入库完成时向用户显示局部失败及冲突原因', async () => {
    const originalFetch = globalThis.fetch;
    const originalEventSource = globalThis.EventSource;
    globalThis.fetch = async () => new Response(JSON.stringify({ status: 'started' }));
    let stream;
    globalThis.EventSource = class {
        constructor() { stream = this; }
        close() {}
    };
    try {
        const view = app();
        view.selectedDirectory = { children: [{ gid: 'ehv:42' }, { gid: 'ehv:50' }] };
        await view.batchPack();
        stream.onmessage({ data: JSON.stringify({
            status: 'completed', phase: 'packing',
            result: { total: 2, packed: 1, failed: 1, skipped_unchanged: 0,
                      errors: ['ehv:42: 名称冲突：普通名称和 GID 后缀名称均被占用'] },
        }) });
        assert.equal(view.toast.type, 'error');
        assert.match(view.toast.message, /1 成功.*1 失败/);
        assert.match(view.toast.message, /ehv:42.*名称冲突/);
        assert.equal(view.packingManga, false);
    } finally {
        globalThis.fetch = originalFetch;
        globalThis.EventSource = originalEventSource;
    }
});
