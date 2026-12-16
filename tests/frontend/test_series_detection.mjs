import assert from 'node:assert/strict';
import test from 'node:test';
import { app } from '../../src/ehv_organizer/frontend/src/app.js';

for (const joinExisting of [false, true]) {
    test(joinExisting ? '确认加入已有系列时携带目录并由同一接口校验' : '检测后编辑新系列名称并提交', async () => {
        const originalFetch = globalThis.fetch;
        let submitted;
        globalThis.fetch = async (url, options = {}) => {
            let body;
            if (url === '/api/series/detect') body = {
                series_groups: [{ series_name: 'Detected Story', target_folder: 'Artist B',
                    existing_series_id: 7, existing_series_name: 'Existing Story',
                    mangas: [{ gid: 'ehv:2', title: 'Detected Story Ch.1', part: '1' }] }],
                single_works: [],
            };
            else if (url === '/api/series/apply') {
                submitted = JSON.parse(options.body);
                body = { created: joinExisting ? 0 : 1, linked: 1 };
            } else if (url === '/api/tree') body = { root: { id: 'root', children: [] } };
            else if (url === '/api/stats') body = { organized: 1 };
            else throw new Error(`Unexpected request: ${url}`);
            return new Response(JSON.stringify(body));
        };
        try {
            const view = app();
            view.selectedDirectory = { children: [{ gid: 'ehv:2' }] };
            await view.detectSeries();
            assert.equal(view.showSeriesDetectionDialog, true);
            view.detectedSeries[0].add_to_existing = joinExisting;
            view.detectedSeries[0].series_name = '  Edited Story  ';
            await view.applyDetectedSeries();
            assert.equal(submitted.series[0].target_folder, 'Artist B');
            assert.equal(submitted.series[0].existing_series_id, joinExisting ? 7 : null);
            assert.equal(submitted.series[0].name, joinExisting ? 'Existing Story' : 'Edited Story');
            assert.deepEqual(submitted.series[0].mangas, [{ gid:'ehv:2', chapter:'1', sort_order:0 }]);
            assert.equal(view.showSeriesDetectionDialog, false);
            assert.equal(view.stats.organized, 1);
        } finally {
            globalThis.fetch = originalFetch;
        }
    });
}

test('新系列空名称在提交前报错并保留检测结果', async () => {
    const originalFetch = globalThis.fetch;
    let sent = false;
    globalThis.fetch = async () => { sent = true; return new Response('{}'); };
    try {
        const view = app();
        view.showSeriesDetectionDialog = true;
        view.detectedSeries = [{ series_name: '   ', mangas: [], add_to_existing: false }];
        await view.applyDetectedSeries();
        assert.equal(sent, false);
        assert.equal(view.showSeriesDetectionDialog, true);
        assert.match(view.toast.message, /名称/);
        assert.equal(view.toast.type, 'error');
    } finally {
        globalThis.fetch = originalFetch;
    }
});

test('同目录多项匹配须选择具体 ID，也可改名新建', async () => {
    const originalFetch = globalThis.fetch;
    const submissions = [];
    globalThis.fetch = async (url, options) => {
        if (url === '/api/series/detect') return Response.json({
            series_groups: [{
                series_name: 'Story', target_folder: 'A', existing_series_id: null,
                existing_series_candidates: [{ id: 3, name: 'Story' }, { id: 8, name: 'Story' }],
                mangas: [{ gid: 'ehv:2', part: '2' }],
            }], single_works: [],
        });
        if (url === '/api/series/apply') {
            submissions.push(JSON.parse(options.body).series[0]);
            return Response.json({ created: 0, linked: 1 });
        }
        return Response.json({ root: { id: 'root', children: [] } });
    };
    try {
        const view = app();
        view.selectedDirectory = { children: [{ gid: 'ehv:2' }] };
        await view.detectSeries();
        const group = view.detectedSeries[0];
        await view.applyDetectedSeries();
        assert.equal(submissions.length, 0);
        assert.match(view.toast.message, /选择/);
        group.existing_series_id = 8;
        await view.applyDetectedSeries();
        assert.equal(submissions[0].existing_series_id, 8);
        assert.deepEqual(submissions[0].candidate_ids, [3, 8]);
        assert.equal(submissions[0].detected_name, 'Story');
        group.add_to_existing = false;
        group.series_name = 'Another Story';
        await view.applyDetectedSeries();
        assert.equal(submissions[1].existing_series_id, null);
        assert.equal(submissions[1].name, 'Another Story');
    } finally {
        globalThis.fetch = originalFetch;
    }
});
