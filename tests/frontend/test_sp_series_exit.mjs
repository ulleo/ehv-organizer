import assert from 'node:assert/strict';
import test from 'node:test';
import { app } from '../../src/ehv_organizer/frontend/src/app.js';

for (const action of ['remove', 'delete']) {
    test(`SP ${action} 后表单同步并能保存标题和备注`, async () => {
        const originalFetch = globalThis.fetch;
        let manga = {
            gid: 'ehv:42', title: '特典', notes: '', is_special: true,
            status: 'packed', series: [{ id: 7, name: '系列' }], tags: [],
        };
        let saved;
        globalThis.fetch = async (url, options = {}) => {
            const method = options.method || 'GET';
            let body;
            if (method === 'DELETE') {
                manga = { ...manga, is_special: false, status: 'organized', series: [] };
                body = { status: 'ok' };
            } else if (method === 'PUT') {
                saved = JSON.parse(options.body);
                if (saved.is_special) return new Response('{}', { status: 400 });
                manga = { ...manga, ...saved };
                body = manga;
            } else if (url.startsWith('/api/manga/')) body = manga;
            else if (url.startsWith('/api/manga?')) body = { items: [manga], total: 1, page: 1 };
            else if (url === '/api/series/7') body = { id: 7, name: '系列', manga: [] };
            else if (url === '/api/tree') body = { root: { id: 'root', children: [] } };
            else if (url === '/api/stats') body = { organized: 1 };
            else throw new Error(`Unexpected HTTP request: ${method} ${url}`);
            return new Response(JSON.stringify(body));
        };
        try {
            const view = app();
            await view.selectManga('ehv:42');
            const operation = action === 'remove'
                ? view.removeMangaFromSeries(7, 'ehv:42') : view.deleteSeries(7);
            view.resolveConfirm(true);
            await operation;
            assert.equal(view.selectedManga.is_special, false);
            assert.equal(view.editForm.is_special, false);
            assert.deepEqual(view.selectedManga.series, []);
            view.editForm.title = '移出后标题';
            view.editForm.notes = '编辑备注';
            await view.saveManga();
            assert.equal(saved.is_special, false);
            assert.equal(saved.title, '移出后标题');
            assert.equal(saved.notes, '编辑备注');
            assert.equal(view.toast.message, '保存成功');
        } finally {
            globalThis.fetch = originalFetch;
        }
    });
}
