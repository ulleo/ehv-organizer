import assert from 'node:assert/strict';
import test from 'node:test';
import { app } from '../../src/ehv_organizer/frontend/src/app.js';

test('改章刷新详情、当前列表页、目录和统计，保留未保存的备注，表单只提交用户改过的状态', async (t) => {
    const view = app();
    view.showToast = () => {};
    let manga = {
        gid: 'ehv:42', title: 'Book', status: 'packed', packed_path: 'Artist/Series/1.cbz',
        series: [{ id: 7, chapter: '1' }], tags: [],
    };
    const saves = [];
    t.mock.method(globalThis, 'fetch', async (url, options = {}) => {
        let body;
        if (url === '/api/series/7/reorder') {
            const [update] = JSON.parse(options.body).manga_order;
            assert.ok(!('sort_order' in update));
            const { chapter } = update;
            manga = { ...manga, status: 'organized', series: [{ id: 7, chapter }] };
            body = { status: 'ok' };
        } else if (options.method === 'PUT') {
            const update = JSON.parse(options.body);
            saves.push(update);
            manga = { ...manga, ...update };
            body = manga;
        } else if (url.startsWith('/api/manga/')) body = manga;
        else if (url.startsWith('/api/manga?')) {
            const page = Number(new URL(url, 'http://localhost').searchParams.get('page'));
            body = { items: [manga], total: 42, page };
        }
        else if (url === '/api/tree') body = { root: { id: 'root', children: [manga] } };
        else if (url === '/api/stats') body = { [manga.status]: 1 };
        else throw new Error(`Unexpected request: ${url}`);
        return Response.json(body);
    });

    await view.loadMangaList(2);
    assert.equal(view.listManga[0].status, 'packed');
    await view.selectManga(manga.gid);
    view.editForm.notes = '草稿';
    await view.updateMangaChapter(7, '2');
    assert.equal(view.selectedManga.series[0].chapter, '2');
    assert.equal(view.selectedManga.status, 'organized');
    assert.equal(view.editForm.status, 'organized');
    assert.equal(view.editForm.notes, '草稿');
    assert.equal(view.treeData.children[0].status, 'organized');
    assert.equal(view.stats.organized, 1);
    assert.equal(view.listPage, 2);
    assert.equal(view.listManga[0].status, 'organized');
    await view.saveManga();
    assert.equal(saves[0].notes, '草稿');
    assert.ok(!('status' in saves[0]));
    view.editForm.status = 'error';
    await view.saveManga();
    assert.equal(saves[1].status, 'error');
});

test('重载树时目录详情跟随最新成员和状态，移除的目录不会被批量操作再次选中', async (t) => {
    const view = app();
    view.selectedDirectory = { id: 'folder', children: [{ gid: 'ehv:1', status: 'organized' }] };
    const folders = [{
        id: 'folder', type: 'directory', children: [{ gid: 'ehv:2', status: 'packed' }],
    }];
    t.mock.method(globalThis, 'fetch', async () => Response.json({ root: { id: 'root', children: folders } }));
    await view.loadTreeData();
    assert.deepEqual(view.getDirectoryMangaList(view.selectedDirectory), folders[0].children);
    folders.length = 0;
    await view.loadTreeData();
    assert.equal(view.selectedDirectory, null);
    assert.equal(view.nodeMap.folder, undefined);
});

test('单本修复失败后按当前记录更新已入库状态，保留草稿和冲突提示', async (t) => {
    const view = app();
    view.showToast = message => { view.toast = { message }; };
    const manga = { gid: 'ehv:3', target_folder: 'A', status: 'organized' };
    view.selectedManga = { ...manga, status: 'packed' };
    view.editForm = { status: 'packed', notes: '草稿' };
    t.mock.method(globalThis, 'fetch', async url => {
        if (url.endsWith('/pack')) return Response.json({ detail: '冲突' }, { status: 400 });
        if (url === '/api/tree') return Response.json({ root: { id: 'root', children: [manga] } });
        if (url === '/api/stats') return Response.json({ organized: 1 });
        if (url.startsWith('/api/manga?')) return Response.json({ items: [manga], total: 1, page: 1 });
        return Response.json(manga);
    });
    await view.packManga();
    assert.equal(view.selectedManga.status, 'organized');
    assert.equal(view.editForm.status, 'organized');
    assert.equal(view.editForm.notes, '草稿');
    assert.equal(view.treeData.children[0].status, 'organized');
    assert.equal(view.stats.organized, 1);
    assert.match(view.toast.message, /冲突/);
});
