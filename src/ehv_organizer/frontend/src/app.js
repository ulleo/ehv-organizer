/**
 * API client for EHV Organizer backend.
 */
const API = {
    // Error carrying the backend's detail message when present, so the
    // toasts say "Series name already exists" instead of "failed: 400"
    async _error(method, url, res) {
        let detail = `${res.status}`;
        try {
            const body = await res.clone().json();
            if (typeof body?.detail === 'string') detail = body.detail;
        } catch { /* non-JSON body — status code is all we have */ }
        const error = new Error(`${method} ${url} failed: ${detail}`);
        error.status = res.status;
        return error;
    },
    async get(url) {
        const res = await fetch(url);
        if (!res.ok) throw await this._error('GET', url, res);
        return res.json();
    },
    async put(url, body) {
        const res = await fetch(url, {
            method: 'PUT',
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify(body),
        });
        if (!res.ok) throw await this._error('PUT', url, res);
        return res.json();
    },
    async post(url, body = {}) {
        const res = await fetch(url, {
            method: 'POST',
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify(body),
        });
        if (!res.ok) throw await this._error('POST', url, res);
        return res.json();
    },
    async delete(url) {
        const res = await fetch(url, { method: 'DELETE' });
        if (!res.ok) throw await this._error('DELETE', url, res);
        return res.json();
    },
    async listManga(params = {}) {
        const query = new URLSearchParams();
        if (params.page) query.set('page', params.page);
        if (params.page_size) query.set('page_size', params.page_size);
        if (params.status) query.set('status', params.status);
        if (params.category) query.set('category', params.category);
        if (params.language) query.set('language', params.language);
        if (params.search) query.set('search', params.search);
        if (params.sort_by) query.set('sort_by', params.sort_by);
        if (params.sort_order) query.set('sort_order', params.sort_order);
        return this.get(`/api/manga?${query.toString()}`);
    },
    async getManga(gid) {
        return this.get(`/api/manga/${encodeURIComponent(gid)}`);
    },
    async updateManga(gid, data) {
        return this.put(`/api/manga/${encodeURIComponent(gid)}`, data);
    },
    async setTagOrigin(gid, namespace, name, origin) {
        return this.put(`/api/manga/${encodeURIComponent(gid)}/tag-origin`, { namespace, name, origin });
    },
    async moveToTag(gid, namespace, name) {
        return this.post(`/api/manga/${encodeURIComponent(gid)}/move-to-tag`, { namespace, name });
    },
    async getConfig() {
        return this.get('/api/config');
    },
    async updateConfig(data) {
        return this.put('/api/config', { data });
    },
    async scan() {
        return this.post('/api/scan');
    },
    async getScanProgress(taskId) {
        return this.get('/api/scan/progress' + taskQuery(taskId));
    },
    async fetchTags(gids = null) {
        return this.post('/api/tags/fetch', gids);
    },
    async getStats() {
        return this.get('/api/stats');
    },
    async getNamespaces() {
        return this.get('/api/tags/namespaces');
    },
    async searchTags(q, namespace = null) {
        const params = new URLSearchParams({ q });
        if (namespace) params.set('namespace', namespace);
        return this.get(`/api/tags/search?${params.toString()}`);
    },
    async openDirectory(path) {
        return this.post(`/api/filesystem/open?path=${encodeURIComponent(path)}`);
    },
    async organizeManga(gid) {
        return this.post(`/api/manga/${gid}/organize`);
    },
    async batchOrganizeManga(gids) {
        return this.post('/api/manga/batch-organize', gids);
    },
    async packManga(gid) {
        return this.post(`/api/manga/${encodeURIComponent(gid)}/pack`);
    },
    async batchPackManga(gids) {
        return this.post('/api/manga/batch-pack', gids);
    },
    async packAll() {
        return this.post('/api/pack');
    },
    async health() {
        return this.get('/api/health');
    },
    async getTree() {
        return this.get('/api/tree');
    },
    async listSeries() {
        return this.get('/api/series');
    },
    async createSeries(data) {
        return this.post('/api/series', data);
    },
    async getSeries(seriesId) {
        return this.get(`/api/series/${seriesId}`);
    },
    async addMangaToSeries(seriesId, manga) {
        return this.post(`/api/series/${seriesId}/manga`, { manga });
    },
    async removeMangaFromSeries(seriesId, mangaGid) {
        return this.delete(`/api/series/${seriesId}/manga/${mangaGid}`);
    },
    async reorderMangaInSeries(seriesId, mangaOrder) {
        return this.put(`/api/series/${seriesId}/reorder`, { manga_order: mangaOrder });
    },
    async updateSeries(seriesId, data) {
        return this.put(`/api/series/${seriesId}`, data);
    },
    async deleteSeries(seriesId) {
        return this.delete(`/api/series/${seriesId}`);
    },
    async detectSeries(gids) {
        return this.post('/api/series/detect', { gids });
    },
    async applyDetectedSeries(series) {
        return this.post('/api/series/apply', { series });
    },
    async moveManga(gid, data) {
        return this.post(`/api/manga/${gid}/move`, data);
    },
    async aiSuggest(gid) {
        return this.post('/api/ai/suggest', { gid });
    },
    async aiChat(gid, message) {
        return this.post('/api/ai/chat', { gid, message });
    },
};

function taskQuery(taskId) {
    return taskId ? '?task_id=' + encodeURIComponent(taskId) : '';
}

// Keep only the task whose result this tab has yet to show.
const pendingTaskKey = 'ehv.pendingTaskId';

function getPendingTaskId() {
    try { return sessionStorage.getItem(pendingTaskKey); }
    catch { return null; }
}

function setPendingTaskId(taskId) {
    try {
        if (taskId) sessionStorage.setItem(pendingTaskKey, taskId);
        else sessionStorage.removeItem(pendingTaskKey);
    } catch { /* Live progress still works when tab storage is disabled. */ }
}

function mangaEditForm(manga = {}) {
    return {
        title: manga.title || '',
        title_japanese: manga.title_japanese || '',
        final_title: manga.final_title || '',
        sub_title: manga.sub_title || '',
        category: manga.category || '',
        language: manga.language || '',
        status: manga.status || 'pending',
        notes: manga.notes || '',
        is_special: !!manga.is_special,
        tags: (manga.tags || []).map(t => ({
            namespace: t.namespace,
            name: t.name,
            display_name: t.display_name,
            origin: t.origin,
        })),
    };
}

// Combine the same two responses regardless of network delivery order.
function reconcileSavedDetail(save, snapshot) {
    const saved = save.confirmed;
    // Both endpoints return the same UTC ISO format. Keep sub-millisecond
    // precision, which would be lost converting the timestamps to Date.
    if (saved.updated_at && snapshot.updated_at && saved.updated_at !== snapshot.updated_at) {
        return saved.updated_at > snapshot.updated_at ? saved : snapshot;
    }
    // Tag-only updates may not advance the manga timestamp. Keep refreshed
    // fields and fill in confirmed changes still at their pre-save value.
    const current = mangaEditForm(snapshot);
    const merged = { ...snapshot };
    // Background fetches preserve manual tags. A snapshot missing a newly
    // confirmed manual tag predates this edit, even with equal timestamps.
    const includesTag = (tags, tag) =>
        tags.some(t => t.namespace === tag.namespace && t.name === tag.name);
    if (save.unsaved.has('tags') && saved.tags?.some(tag =>
        (!tag.origin || tag.origin === 'manual') && !includesTag(save.stored.tags, tag)
        && !includesTag(current.tags, tag))) {
        merged.tags = saved.tags;
    }
    for (const [key, value] of Object.entries(mangaEditForm(saved))) {
        if (JSON.stringify(current[key]) === JSON.stringify(save.stored[key])
                && JSON.stringify(value) !== JSON.stringify(save.stored[key])) {
            merged[key] = saved[key];
        }
    }
    return merged;
}

/**
 * Alpine.js application for EHV Organizer.
 */
export function app() {
    // A save, a selection or a newer refresh invalidates older detail snapshots.
    let detailRevision = 0;
    let selectingGid = null;
    let pendingSave = null;

    function invalidateDetailRequests() {
        selectingGid = null;
        return ++detailRevision;
    }

    return {
        // ── Navigation ─────────────────────────────────────────
        currentView: 'dashboard',
        viewTitles: {
            dashboard: '仪表盘',
            manga: '漫画整理',
            'manga-list': '漫画列表',
            settings: '设置',
        },

        // ── Health ─────────────────────────────────────────────
        healthStatus: '检查中...',
        currentTime: '',

        // ── Config ─────────────────────────────────────────────
        config: {
            paths: {
                ehviewer_download: '',
                kavita_library: '',
                database: '',
                ehviewer_database: '',
            },
            exhentai: {
                cookie: '',
                proxy: '',
                delay: 1.5,
            },
            ai: {
                model: '',
                api_base: '',
                api_key: '',
            },
        },
        configSaved: false,
        showMoveToTagDialog: false,
        isNarrowViewport: false,
        treeDrawer: false,
        // 编辑器中单独展示的标签命名空间（顺序即展示顺序）
        specialNamespaces: ['artist', 'group', 'cosplayer', 'language'],

        // ── Toast ──────────────────────────────────────────────
        toast: { show: false, message: '', type: 'info' },

        // ── Confirm dialog (replaces browser confirm()) ───────
        confirmDialog: {
            show: false,
            title: '',
            message: '',
            confirmText: '确定',
            danger: false,
            resolve: null,
        },

        // ── Task State ────────────────────────────────────────
        packingSingle: false,
        taskProgress: {
            status: 'idle',
            current: 0,
            total: 0,
            phase: '',
            message: '',
        },
        eventSource: null,
        get taskRunning() { return this.taskProgress.status === 'running'; },
        get scanning() { return this.taskRunning && ['scanning', 'importing'].includes(this.taskProgress.phase); },
        get fetchingTags() { return this.taskRunning && this.taskProgress.phase === 'fetching_tags'; },
        get fetchingMangaTags() { return this.fetchingTags && this.taskProgress.total === 1; },
        get organizingManga() { return this.taskRunning && this.taskProgress.phase === 'organizing'; },
        get packingManga() { return this.taskRunning && this.taskProgress.phase === 'packing'; },

        // ── Dashboard Stats ────────────────────────────────────
        stats: {
            pending: 0,
            organized: 0,
            packed: 0,
            error: 0,
        },

        // ── Manga Tree ─────────────────────────────────────────
        mangaList: [],
        treeSearch: '',
        treeFilter: 'all',
        selectedManga: null,
        selectedDirectory: null,
        treeData: null,
        expandedNodes: {},
        nodeMap: {},

        // ── Panel State ───────────────────────────────────────
        rightPanelCollapsed: false,
        leftSidebarCollapsed: false,
        treeWidth: 320,
        isResizing: false,

        // ── Editor ─────────────────────────────────────────────
        editForm: mangaEditForm(),
        newTag: {
            namespace: '',
            name: '',
        },
        // Special-namespace inputs are bound per-namespace so the
        // autocomplete can read/clear them without DOM tricks
        newSpecialTag: {
            artist: '',
            group: '',
            cosplayer: '',
            language: '',
        },

        // ── Tag autocomplete ─────────────────────────────────
        // One dropdown serves every tag input; `key` identifies which
        // input is active ('ns:<namespace>' or 'other'), `pos` pins the
        // fixed-position dropdown under that input (the editor scrolls,
        // so absolute positioning inside the form would be clipped).
        tagSuggest: {
            key: null,
            query: '',
            items: [],
            highlighted: 0,
            loading: false,
            timer: null,
            pos: { left: 0, top: 0, width: 260 },
        },

        // ── Computed tag groups ────────────────────────────────
        // 作者类标签选项（移动到目标分组的选择器用）——≥2 个即视为分组不唯一
        get authorTagOptions() {
            return (this.editForm.tags || []).filter(t =>
                ['artist', 'group', 'cosplayer'].includes(t.namespace)
            );
        },

        get specialTags() {
            const result = {};
            for (const ns of this.specialNamespaces) {
                result[ns] = this.editForm.tags.filter(t => t.namespace === ns);
            }
            return result;
        },
        get otherTags() {
            return this.editForm.tags.filter(t => !this.specialNamespaces.includes(t.namespace));
        },

        formatTagName(tag) {
            if (tag.display_name && tag.display_name !== tag.name) {
                return `${tag.display_name} (${tag.name})`;
            }
            return tag.name;
        },

        // Tag names may embed EhTagTranslation icons as markdown images
        // ("![](url)崩坏：星穹铁道") — render those as inline <img>.
        // Escape first, then substitute, so only the img markup is HTML.
        escapeHtml(s) {
            return String(s ?? '')
                .replace(/&/g, '&amp;').replace(/</g, '&lt;')
                .replace(/>/g, '&gt;').replace(/"/g, '&quot;');
        },
        formatTagNameHtml(tag) {
            const esc = this.escapeHtml(this.formatTagName(tag));
            return esc.replace(
                /!\[\]\((https?:\/\/[^\s)]+)\)/g,
                '<img src="$1" class="inline-tag-icon" loading="lazy" alt="">'
            );
        },
        get exhentaiUrl() {
            if (this.selectedManga?.token && this.selectedManga?.gid?.startsWith('ehv:')) {
                const numericGid = this.selectedManga.gid.split(':')[1];
                return `https://exhentai.org/g/${numericGid}/${this.selectedManga.token}`;
            }
            return this.selectedManga?.url || null;
        },

        // ── Available Namespaces ────────────────────────────────
        availableNamespaces: [],

        // ── Chat ───────────────────────────────────────────────
        chatMessages: [],
        chatInput: '',

        // ── Manga List View ────────────────────────────────────
        listManga: [],
        listSearch: '',
        listFilter: '',
        listPage: 1,
        listPageSize: 20,
        listTotal: 0,

        // ── Multi-select & Drag-drop ───────────────────────────
        selectedMangas: new Set(),
        isDragging: false,
        dragSource: null,

        // ── Series Management ──────────────────────────────────
        showSeriesDialog: false,
        newSeries: {
            name: '',
            description: '',
        },
        selectedSeries: null,
        seriesDetail: null,

        // ── Series Detection ───────────────────────────────────
        detectingSeries: false,
        showSeriesDetectionDialog: false,
        applyingSeries: false,
        detectedSeries: [],
        detectedSingleWorks: [],

        // ── Status Labels ──────────────────────────────────────
        statusLabels: {
            pending: '待整理',
            organized: '已整理',
            packed: '已入库',
            error: '有错误',
        },

        // ── Computed ───────────────────────────────────────────
        get filteredMangaList() {
            let list = this.mangaList;
            if (this.treeFilter !== 'all') {
                list = list.filter(m => m.status === this.treeFilter);
            }
            if (this.treeSearch) {
                const search = this.treeSearch.toLowerCase();
                list = list.filter(m =>
                    (m.title || '').toLowerCase().includes(search) ||
                    (m.final_title || '').toLowerCase().includes(search) ||
                    m.gid.toLowerCase().includes(search)
                );
            }
            return list;
        },

        get listTotalPages() {
            return Math.ceil(this.listTotal / this.listPageSize) || 1;
        },

        // ── Initialization ─────────────────────────────────────
        async init() {
            // Restore persisted tree width and track viewport mode
            try {
                const saved = parseInt(localStorage.getItem('ehv-tree-width'), 10);
                if (saved >= 200 && saved <= 600) this.treeWidth = saved;
            } catch {}
            this.updateViewportMode();
            window.addEventListener('resize', () => this.updateViewportMode());

            // Check health
            try {
                const h = await API.health();
                this.healthStatus = h.status;
            } catch {
                this.healthStatus = '离线';
            }

            // Load config
            try {
                const c = await API.getConfig();
                this.config = c.data;
            } catch (e) {
                this.showToast('加载配置失败', 'error');
            }

            // Load manga list for tree view
            await this.loadMangaList();

            // Load tree data
            await this.loadTreeData();

            // Load tag namespaces
            await this.loadNamespaces();

            // Update stats
            this.updateStats();

            // Restore this tab's pending result or attach to a running task.
            await this.resumeRunningTask();

            // Clock
            this.updateClock();
            setInterval(() => this.updateClock(), 1000);

            // Setup routing after data is loaded
            this.setupRouter();

            // Initialize drag and drop
            this.initDragDrop();
        },

        // ── Routing ─────────────────────────────────────────────
        setupRouter() {
            // Handle hash changes
            window.addEventListener('hashchange', () => this.handleRoute());

            // Handle initial route
            this.handleRoute();
        },

        handleRoute() {
            const hash = window.location.hash.slice(1) || '/dashboard';
            const [path, ...params] = hash.split('/').filter(Boolean);

            const validViews = ['dashboard', 'manga', 'manga-list', 'settings'];
            if (validViews.includes(path)) {
                this.currentView = path;

                // Handle manga gid parameter
                if (path === 'manga' && params.length > 0) {
                    const param = decodeURIComponent(params.join('/'));
                    if (param.startsWith('dir/')) {
                        // Directory selection
                        const dirId = param.substring(4);
                        this.$nextTick(() => this.selectDirectory(dirId));
                    } else {
                        // Manga selection
                        this.$nextTick(() => this.selectManga(param));
                    }
                } else {
                    // Clear selection when on manga view without param
                    invalidateDetailRequests();
                    this.selectedManga = null;
                    this.selectedDirectory = null;
                }
            } else {
                // Default to dashboard
                this.currentView = 'dashboard';
                window.location.hash = '#/dashboard';
            }
        },

        navigateTo(view, gid = null) {
            if (gid) {
                window.location.hash = `#/${view}/${gid}`;
            } else {
                window.location.hash = `#/${view}`;
            }
        },

        // ── Panel Toggle ──────────────────────────────────────
        toggleRightPanel() {
            this.rightPanelCollapsed = !this.rightPanelCollapsed;
        },
        toggleLeftSidebar() {
            this.leftSidebarCollapsed = !this.leftSidebarCollapsed;
        },
        startResize(e) {
            e.preventDefault();
            this.isResizing = true;
            document.body.classList.add('tree-resizing');
            const startX = e.clientX;
            const startWidth = this.treeWidth;

            // mousemove can fire hundreds of times per second while the
            // tree (2000+ nodes) and the editor grid both re-layout on
            // every width change — coalesce to one update per frame
            let latest = startWidth;
            let scheduled = false;
            const onMouseMove = (ev) => {
                const diff = ev.clientX - startX;
                // Cap at 45% of the viewport so the editor never collapses
                latest = Math.max(200, Math.min(window.innerWidth * 0.45, startWidth + diff));
                if (!scheduled) {
                    scheduled = true;
                    requestAnimationFrame(() => {
                        this.treeWidth = latest;
                        scheduled = false;
                    });
                }
            };

            const onMouseUp = () => {
                this.isResizing = false;
                this.treeWidth = latest;
                document.body.classList.remove('tree-resizing');
                document.removeEventListener('mousemove', onMouseMove);
                document.removeEventListener('mouseup', onMouseUp);
                try { localStorage.setItem('ehv-tree-width', String(this.treeWidth)); } catch {}
            };

            document.addEventListener('mousemove', onMouseMove);
            document.addEventListener('mouseup', onMouseUp);
        },

        // Narrow viewport: the tree becomes an overlay drawer so the
        // editor keeps the full width
        updateViewportMode() {
            this.isNarrowViewport = window.innerWidth < 1000;
            if (this.isNarrowViewport) this.treeDrawer = false;
        },

        // ── Config ─────────────────────────────────────────────
        // File browser state
        showFileBrowser: false,
        fileBrowserField: '',
        fileBrowserMode: 'directory', // 'directory' or 'file'
        fileBrowserCurrentPath: '',
        fileBrowserParentPath: null,
        fileBrowserItems: [],
        fileBrowserLoading: false,

        // NOTE: named browseFor* — a tree-view method also called
        // selectDirectory and, being later in this object literal, it
        // silently replaced the file-browser opener (clicks did nothing)
        async browseForDirectory(field) {
            await this._openFileBrowser(field, 'directory');
        },

        async browseForFile(field) {
            await this._openFileBrowser(field, 'file');
        },

        async _openFileBrowser(field, mode) {
            this.fileBrowserField = field;
            this.fileBrowserMode = mode;
            this.showFileBrowser = true;
            // Load home directory first
            await this.browseHome();
        },

        async browseHome() {
            try {
                const result = await API.get('/api/filesystem/home');
                await this.browseDirectory(result.path);
            } catch (e) {
                this.showToast('获取主目录失败', 'error');
            }
        },

        async browseDirectory(path) {
            this.fileBrowserLoading = true;
            try {
                const result = await API.get(`/api/filesystem/browse?path=${encodeURIComponent(path)}`);
                this.fileBrowserCurrentPath = result.current_path;
                this.fileBrowserParentPath = result.parent_path;
                this.fileBrowserItems = result.items;
            } catch (e) {
                this.showToast('浏览目录失败: ' + e.message, 'error');
            } finally {
                this.fileBrowserLoading = false;
            }
        },

        async browseParent() {
            if (this.fileBrowserParentPath) {
                await this.browseDirectory(this.fileBrowserParentPath);
            }
        },

        selectFileItem(item) {
            if (item.is_dir) {
                // Navigate into directory
                this.browseDirectory(item.path);
            } else if (this.fileBrowserMode === 'file') {
                // Select this file
                this.config.paths[this.fileBrowserField] = item.path;
                this.showFileBrowser = false;
                this.showToast('已选择文件: ' + item.name, 'success');
            }
        },

        async saveConfig() {
            try {
                const c = await API.updateConfig(this.config);
                this.config = c.data;
                this.configSaved = true;
                this.showToast('设置已保存', 'success');
                setTimeout(() => { this.configSaved = false; }, 3000);
            } catch (e) {
                this.showToast('保存失败: ' + e.message, 'error');
            }
        },

        // ── Background tasks ────────────────────────────────────
        async resumeRunningTask() {
            if (this.taskRunning) return;
            const previous = this.taskProgress;
            const taskId = getPendingTaskId();
            let progress;
            try {
                progress = await API.getScanProgress(taskId);
            } catch (e) {
                if (!taskId || this.taskProgress !== previous) return;
                if (e.status === 404) setPendingTaskId(null);
                this.showToast('恢复任务进度失败：' + e.message, 'error');
                return;
            }
            if (this.taskProgress !== previous) return;
            if (taskId && progress.task_id !== taskId) {
                this.showToast('任务编号不匹配，请刷新页面确认任务结果', 'error');
                return;
            }
            if (progress.status === 'running') {
                this.taskProgress = progress;
                this.subscribeToTaskProgress();
            } else if (taskId && ['completed', 'failed'].includes(progress.status)) {
                return this.finishTask(progress);
            }
        },

        async startTask(phase, message, start, total = 0, detailGid) {
            if (this.taskRunning) {
                this.showToast('已有任务正在运行，请稍后再试', 'info');
                return;
            }
            this.taskProgress = { status: 'running', current: 0, total, phase, message };
            try {
                const response = await start();
                if (response.status !== 'started') throw new Error(response.message || '任务未启动');
                this.taskProgress.task_id = response.task_id;
            } catch (e) {
                this.taskProgress = { status: 'failed', phase, message: e.message };
                this.showToast('启动任务失败：' + e.message, 'error');
                return;
            }
            // The first SSE frame is the latest snapshot, even when the
            // worker has already finished by the time the POST returns.
            this.subscribeToTaskProgress(detailGid);
        },

        triggerScan() {
            return this.startTask('scanning', '正在扫描目录...', () => API.scan());
        },

        triggerFetchTags() {
            return this.startTask('fetching_tags', '正在准备拉取标签...', () => API.fetchTags());
        },

        subscribeToTaskProgress(detailGid) {
            const taskId = this.taskProgress.task_id;
            setPendingTaskId(taskId);
            const lostConnection = () => {
                this.unsubscribeFromTaskProgress();
                this.taskProgress = { status: 'failed', message: '进度连接已关闭，请刷新页面确认任务结果' };
                this.showToast(this.taskProgress.message, 'error');
            };
            try {
                this.eventSource = new EventSource('/api/progress/stream' + taskQuery(taskId));
            } catch {
                lostConnection();
                return;
            }
            const source = this.eventSource;
            source.onmessage = (event) => {
                if (this.eventSource !== source) return;
                let progress;
                try {
                    progress = JSON.parse(event.data);
                } catch {
                    return;
                }
                if (!progress || (taskId && progress.task_id !== taskId)) return;
                if (progress.status === 'running') {
                    this.taskProgress = progress;
                } else if (['completed', 'failed'].includes(progress.status)) {
                    return this.finishTask(progress, detailGid);
                } else if (progress.status === 'idle') {
                    lostConnection();
                }
            };
            source.onerror = () => {
                // EventSource reconnects automatically on transient failures.
                if (this.eventSource === source && source.readyState === EventSource.CLOSED) lostConnection();
            };
        },

        unsubscribeFromTaskProgress() {
            const source = this.eventSource;
            if (!source) return;
            source.onmessage = source.onerror = null;
            source.close();
            this.eventSource = null;
        },

        async finishTask(progress, detailGid) {
            this.unsubscribeFromTaskProgress();
            this.taskProgress = progress;
            this.showTaskResult();
            setPendingTaskId(null);

            const resultToast = this.toast;
            try {
                await this.refreshMangaViews(detailGid);
            } catch (e) {
                if (this.toast === resultToast) {
                    this.showToast(resultToast.message + '；详情刷新失败：' + e.message, 'error');
                }
            }
        },

        showTaskResult() {
            const { status, phase, message, result } = this.taskProgress;
            if (status !== 'completed' || !result) {
                this.showToast(message || '任务未完成，请刷新页面确认', 'error');
                return;
            }
            const { errors = [], warnings = [] } = result;
            let summary = '任务完成';
            let type = warnings.length ? 'info' : 'success';
            if (phase === 'packing') {
                summary = `打包完成：${result.packed} 成功 / ${result.skipped_unchanged} 跳过 / ${result.failed} 失败`;
                if (result.failed) type = 'error';
            } else if (phase === 'organizing') {
                summary = `批量整理完成：${result.success} 成功 / ${result.failed} 失败`;
                if (result.failed) type = 'error';
            } else if (phase === 'fetching_tags') {
                summary = `标签拉取完成：${result.fetched} 成功 / ${result.skipped} 跳过`;
                if (errors.length) type = 'error';
                else if (result.skipped) type = 'info';
            } else if (phase === 'scanning' || phase === 'importing') {
                summary = result.stale_packed || result.restored_packed ? message : '扫描完成';
                // Scan diagnostics include recoveries and degraded imports.
                if (errors.length) type = 'info';
            }
            const preview = items => items.length <= 3 ? items :
                [...items.slice(0, 3), `另有 ${items.length - 3} 条`];
            this.showToast([summary, ...preview(errors), ...preview(warnings)].join('；'), type);
        },

        // ── Clock ──────────────────────────────────────────────
        updateClock() {
            this.currentTime = new Date().toLocaleString('zh-CN');
        },

        // ── Toast ──────────────────────────────────────────────
        showToast(message, type = 'info') {
            this.toast = { show: true, message, type };
            setTimeout(() => { this.toast.show = false; }, 3000);
        },

        // ── Confirm dialog ────────────────────────────────────
        askConfirm({ title, message, confirmText = '确定', danger = false }) {
            return new Promise(resolve => {
                this.confirmDialog = { show: true, title, message, confirmText, danger, resolve };
            });
        },
        resolveConfirm(answer) {
            const resolve = this.confirmDialog.resolve;
            this.confirmDialog.show = false;
            if (resolve) resolve(answer);
        },

        // ── Manga List ─────────────────────────────────────────
        async loadMangaList(page = 1) {
            try {
                const params = {
                    page: page,
                    page_size: this.listPageSize,
                };
                if (this.listFilter) params.status = this.listFilter;
                if (this.listSearch) params.search = this.listSearch;

                const result = await API.listManga(params);
                // Use separate copies for tree view and list view
                this.mangaList = [...result.items];
                this.listManga = [...result.items];
                this.listTotal = result.total;
                this.listPage = result.page;
            } catch (e) {
                this.showToast('加载漫画列表失败', 'error');
            }
        },

        async loadAllMangaForStats() {
            try {
                const result = await API.getStats();
                this.stats.pending = result.pending || 0;
                this.stats.organized = result.organized || 0;
                this.stats.packed = result.packed || 0;
                this.stats.error = result.error || 0;
            } catch (e) {
                // Fallback to counting from current list
                this.stats.pending = this.mangaList.filter(m => m.status === 'pending').length;
                this.stats.organized = this.mangaList.filter(m => m.status === 'organized').length;
                this.stats.packed = this.mangaList.filter(m => m.status === 'packed').length;
                this.stats.error = this.mangaList.filter(m => m.status === 'error').length;
            }
        },

        async updateStats() {
            await this.loadAllMangaForStats();
        },

        // ── Tree Data ──────────────────────────────────────────
        async loadTreeData() {
            try {
                const result = await API.getTree();
                this.treeData = result.root;
                this.nodeMap = {};
                this.buildNodeMap(this.treeData);
                if (this.selectedDirectory) {
                    this.selectedDirectory = this.nodeMap[this.selectedDirectory.id] ?? null;
                }
            } catch (e) {
                this.showToast('加载目录树失败', 'error');
            }
        },

        buildNodeMap(node) {
            if (!node) return;
            this.nodeMap[node.id] = node;
            if (node.children) {
                for (const child of node.children) {
                    this.buildNodeMap(child);
                }
            }
        },

        toggleNode(nodeId) {
            if (this.expandedNodes[nodeId]) {
                delete this.expandedNodes[nodeId];
            } else {
                this.expandedNodes[nodeId] = true;
            }
            // Select directory for detail view
            const node = this.nodeMap[nodeId];
            if (node && node.type === 'directory') {
                invalidateDetailRequests();
                this.selectedManga = null;

                // Check if it's a series node
                if (nodeId.startsWith('series:')) {
                    const seriesId = parseInt(nodeId.replace('series:', ''));
                    this.selectedDirectory = null;
                    this.loadSeriesDetail(seriesId);
                    window.history.replaceState(null, '', `#/series/${seriesId}`);
                } else {
                    this.selectedDirectory = node;
                    this.seriesDetail = null;
                    this.selectedSeries = null;
                    window.history.replaceState(null, '', `#/manga/dir/${encodeURIComponent(nodeId)}`);
                }
            }
        },

        selectTreeNodeById(nodeId) {
            const node = this.nodeMap[nodeId];
            if (node) {
                this.selectTreeNode(node);
                if (this.isNarrowViewport) this.treeDrawer = false;
            }
        },

        isNodeExpanded(nodeId) {
            return !!this.expandedNodes[nodeId];
        },

        selectTreeNode(node) {
            if (node.gid) {
                this.navigateTo('manga', node.gid);
            } else if (node.type === 'directory') {
                this.navigateTo('manga', `dir/${node.id}`);
            }
        },

        expandPathToManga(gid) {
            if (!this.treeData) return;

            // Find the path to the manga in the tree
            const findPath = (node, targetGid, path = []) => {
                if (node.gid === targetGid) {
                    return [...path, node.id];
                }
                if (node.children) {
                    for (const child of node.children) {
                        const result = findPath(child, targetGid, [...path, node.id]);
                        if (result) return result;
                    }
                }
                return null;
            };

            const path = findPath(this.treeData, gid);
            if (path) {
                // Expand all nodes in the path (except the last one which is the manga itself)
                for (let i = 0; i < path.length - 1; i++) {
                    this.expandedNodes[path[i]] = true;
                }

                // Scroll to the selected manga after a short delay
                this.$nextTick(() => {
                    const element = document.querySelector(`[data-gid="${gid}"]`);
                    if (element) {
                        element.scrollIntoView({ behavior: 'smooth', block: 'center' });
                    }
                });
            }
        },

        getNodeStatusClass(status) {
            switch (status) {
                case 'organized':
                    return 'text-blue-600 bg-blue-50';
                case 'packed':
                    return 'text-green-600 bg-green-50';
                case 'pending':
                    return 'text-yellow-600 bg-yellow-50';
                case 'error':
                    return 'text-red-600 bg-red-50';
                default:
                    return 'text-gray-600 bg-gray-50';
            }
        },

        getNodeIcon(node) {
            if (node.type === 'directory') {
                return this.isNodeExpanded(node.id) ? '📂' : '📁';
            } else if (node.type === 'cbz') {
                return '📦';
            } else if (node.type === 'manga') {
                return '📖';
            }
            return '📄';
        },

        renderTree(node, depth) {
            if (!this.treeData) return '';

            let html = '';
            const indent = depth * 16;

            for (const child of (node.children || [])) {
                const visible = this.passesStatusFilter(child) && this.passesSearchFilter(child);

                // Manga rows that don't match are not rendered; directories
                // stay in the DOM as hidden drop targets (revealed during a
                // drag via .drag-active — no re-render, drag survives)
                if (!visible && child.type !== 'directory') continue;

                const isExpanded = this.isNodeExpanded(child.id);
                const hasChildren = child.children && child.children.length > 0;
                const isMangaSelected = this.selectedManga?.gid === child.gid;
                const isDirectorySelected = this.selectedDirectory?.id === child.id;

                // Status class
                let statusClass = '';
                if (child.status === 'organized') statusClass = 'text-blue-600 bg-blue-50';
                else if (child.status === 'packed') statusClass = 'text-green-600 bg-green-50';
                else if (child.status === 'pending') statusClass = 'text-yellow-600 bg-yellow-50';
                else if (child.status === 'error') statusClass = 'text-red-600 bg-red-50';

                // Icon
                let icon = '📄';
                if (child.type === 'directory') {
                    // Check if it's a series node (id starts with "series:")
                    if (child.id.startsWith('series:')) {
                        icon = '📚';
                    } else {
                        icon = isExpanded ? '📂' : '📁';
                    }
                }
                else if (child.type === 'cbz') icon = '📦';
                else if (child.type === 'manga') icon = '📖';

                // Expand/collapse icon
                let expandIcon = '';
                if (child.type === 'directory') {
                    expandIcon = isExpanded ? '▼' : '▶';
                }

                // Selection style - different for manga vs directory
                let selectedStyle = '';
                if (isMangaSelected) selectedStyle = 'bg-blue-50 border-l-4 border-blue-500';
                else if (isDirectorySelected) selectedStyle = 'bg-purple-50 border-l-4 border-purple-500';
                else selectedStyle = 'hover:bg-gray-50 border-l-4 border-transparent';

                // Status label
                const statusLabel = this.statusLabels[child.status] || child.status || '';

                // Build node HTML
                const escapedId = child.id.replace(/\\/g, '\\\\').replace(/'/g, "\\'");
                const escapedName = child.name.replace(/\\/g, '\\\\').replace(/'/g, "\\'");
                const hiddenClass = visible ? '' : ' filter-hidden';
                html += `<div style="margin-left: ${indent}px" ${child.gid ? `data-gid="${child.gid}"` : ''}>`;
                html += `<div
                    class="px-2 py-1.5 cursor-pointer rounded transition-colors ${selectedStyle}${hiddenClass}"
                    ${child.gid ? `draggable="true" data-manga-gid="${child.gid}"` : ''}
                    @click="${child.type === 'directory' ? `toggleNode('${escapedId}')` : `selectTreeNodeById('${escapedId}')`}"
                    ${child.type === 'directory' ? `@dragover.prevent="handleDragOver($event)" @drop="handleDropOnCategory($event, '${escapedId}', '${escapedName}')"` : ''}
                >`;
                html += `<div class="flex items-center gap-2">`;

                // Expand icon
                if (child.type === 'directory') {
                    html += `<span class="text-xs w-4">${expandIcon}</span>`;
                } else {
                    html += `<span class="w-4"></span>`;
                }

                // Node icon
                html += `<span class="text-sm">${icon}</span>`;

                // Node name
                html += `<span class="text-sm truncate flex-1 ${child.type === 'directory' ? 'font-medium' : ''}">${child.name}</span>`;

                // Ambiguous placement marker (multiple author tags, kept in place)
                if (child.metadata?.ambiguous) {
                    html += `<span title="分组不唯一（多个作者/社团/角色），整理时不自动移动——详情页点击「移动到目标分组」选择" class="text-xs text-amber-500">⚠</span>`;
                }

                // Special (SP) marker — packs as Format=Special into the
                // Kavita Specials tab; the SP{nn} prefix is the sort key
                if (child.metadata?.is_special) {
                    html += `<span title="特典 (SP)——打包为 Format=Special 进 Kavita Specials 标签页，SP 序号按系列内顺序派生" class="px-1.5 py-0.5 text-xs rounded-full bg-purple-100 text-purple-600 shrink-0">SP</span>`;
                }

                // Count badge for directories
                if (child.type === 'directory' && child.children && child.children.length > 0) {
                    html += `<span class="px-1.5 py-0.5 text-xs rounded-full bg-gray-100 text-gray-600">${child.children.length}</span>`;
                }

                // Status badge
                if (statusLabel) {
                    html += `<span class="px-1.5 py-0.5 text-xs rounded-full ${statusClass}">${statusLabel}</span>`;
                }

                html += `</div></div>`;

                // Children — only for directories that pass the filters
                // (hidden directories are drop targets only, no subtree)
                if (visible && child.type === 'directory' && hasChildren && isExpanded) {
                    html += `<div class="ml-4 border-l border-gray-200">`;
                    html += this.renderTree(child, depth + 1);
                    html += `</div>`;
                }

                html += `</div>`;
            }

            return html;
        },

        passesStatusFilter(child) {
            if (this.treeFilter === 'all') return true;
            if (child.status === this.treeFilter) return true;
            if (child.type === 'directory') {
                return this.hasDescendantWithStatus(child, this.treeFilter);
            }
            return false;
        },

        passesSearchFilter(child) {
            if (!this.treeSearch) return true;
            const search = this.treeSearch.toLowerCase();
            if (this.matchesNodeSearch(child, search)) return true;
            if (child.type === 'directory') {
                return this.hasDescendantWithName(child, search);
            }
            return false;
        },

        hasDescendantWithStatus(node, status) {
            if (node.status === status) return true;
            return (node.children || []).some(child => this.hasDescendantWithStatus(child, status));
        },

        // Quick search matches every title a node carries: display name,
        // raw title, Japanese title, final title and sub title.
        matchesNodeSearch(node, search) {
            if (node.name?.toLowerCase().includes(search)) return true;
            const md = node.metadata || {};
            return [md.title, md.title_japanese, md.final_title, md.sub_title]
                .some(v => v && v.toLowerCase().includes(search));
        },

        hasDescendantWithName(node, search) {
            if (this.matchesNodeSearch(node, search)) return true;
            return (node.children || []).some(child => this.hasDescendantWithName(child, search));
        },

        // ── Directory Selection ─────────────────────────────────
        selectDirectory(dirId) {
            if (this.isNarrowViewport) this.treeDrawer = false;
            invalidateDetailRequests();
            this.selectedManga = null;
            this.selectedDirectory = this.findDirectoryInTree(this.treeData, dirId);
        },

        findDirectoryInTree(node, dirId) {
            if (!node) return null;
            if (node.id === dirId && node.type === 'directory') {
                return node;
            }
            if (node.children) {
                for (const child of node.children) {
                    const found = this.findDirectoryInTree(child, dirId);
                    if (found) return found;
                }
            }
            return null;
        },

        getDirectoryMangaList(directory) {
            if (!directory || !directory.children) return [];
            const mangaList = [];
            const collectManga = (node) => {
                if (node.gid) {
                    mangaList.push(node);
                }
                if (node.children) {
                    node.children.forEach(collectManga);
                }
            };
            collectManga(directory);
            return mangaList;
        },

        // ── Manga Selection ────────────────────────────────────
        refreshMangaViews(gid = this.selectedManga?.gid) {
            return Promise.all([
                this.loadMangaList(this.listPage), this.loadTreeData(), this.updateStats(),
                this.refreshMangaDetail(gid),
            ]);
        },

        async refreshMangaDetail(gid, afterSave = false) {
            if (!gid || this.selectedManga?.gid !== gid) return;
            // Don't let a refresh of the old book cancel a pending navigation.
            if (selectingGid && selectingGid !== gid) return;
            // The post-save read supersedes the task response only if it succeeds.
            const revision = afterSave ? detailRevision : invalidateDetailRequests();
            const save = pendingSave?.form === this.editForm && (afterSave || !pendingSave.confirmed)
                ? pendingSave : null;
            const updated = await API.getManga(gid);
            if (revision !== detailRevision || this.selectedManga?.gid !== gid) return;
            if (afterSave) invalidateDetailRequests();
            const detail = !afterSave && save?.confirmed ? reconcileSavedDetail(save, updated) : updated;
            this.mergeMangaDetail(detail, save?.baseline ?? mangaEditForm(this.selectedManga),
                save && !save.confirmed ? save.unsaved : null);
        },

        mergeMangaDetail(updated, baseline, unsaved) {
            // During a save, advance the submitted baseline only for fields we
            // actually refreshed. A user can edit back to the pre-save value.
            const next = mangaEditForm(updated);
            for (const [key, value] of Object.entries(baseline)) {
                if (unsaved?.has(key)) continue;
                const unchanged = key === 'tags'
                    ? JSON.stringify(this.editForm.tags) === JSON.stringify(value)
                    : this.editForm[key] === value;
                if (!unchanged) continue;
                this.editForm[key] = next[key];
                baseline[key] = key === 'tags' ? next.tags.map(tag => ({ ...tag })) : next[key];
            }
            this.selectedManga = updated;
        },

        async selectManga(gid) {
            const revision = invalidateDetailRequests();
            selectingGid = gid;
            try {
                const selected = await API.getManga(gid);
                if (revision !== detailRevision) return;
                this.selectedManga = selected;
                this.editForm = mangaEditForm(this.selectedManga);
                this.newTag = { namespace: '', name: '' };
                this.newSpecialTag = { artist: '', group: '', cosplayer: '', language: '' };
                this.closeTagSuggest();

                // Expand tree to show the selected manga
                this.expandPathToManga(gid);
            } catch (e) {
                if (revision === detailRevision) this.showToast('加载漫画详情失败', 'error');
            } finally {
                if (revision === detailRevision) selectingGid = null;
            }
        },

        selectMangaFromList(gid) {
            this.navigateTo('manga', gid);
        },

        // ── Tag Management ─────────────────────────────────────
        addTag() {
            if (!this.newTag.namespace || !this.newTag.name?.trim()) {
                this.showToast('请选择命名空间并输入标签名称', 'error');
                return;
            }

            const namespace = this.newTag.namespace.trim();
            const name = this.newTag.name.trim();

            // Check for duplicate
            const exists = this.editForm.tags.some(
                t => t.namespace === namespace && t.name === name
            );
            if (exists) {
                this.showToast('标签已存在', 'error');
                return;
            }

            this.editForm.tags.push({
                namespace: namespace,
                name: name,
            });

            // Reset name, keep namespace for consecutive adds
            this.newTag.name = '';
        },

        // Returns true when the tag was actually added.
        addSpecialTag(namespace, name) {
            if (!name || !name.trim()) {
                this.showToast('请输入标签名称', 'error');
                return false;
            }

            const tagName = name.trim();

            // Check for duplicate
            const exists = this.editForm.tags.some(
                t => t.namespace === namespace && t.name === tagName
            );
            if (exists) {
                this.showToast('标签已存在', 'error');
                return false;
            }

            this.editForm.tags.push({
                namespace: namespace,
                name: tagName,
            });

            this.showToast(`已添加 ${namespace}: ${tagName}`, 'success');
            return true;
        },

        addSpecialTagFromInput(ns) {
            if (this.addSpecialTag(ns, this.newSpecialTag[ns])) {
                this.newSpecialTag[ns] = '';
            }
            this.closeTagSuggest();
        },

        // ── Tag autocomplete ───────────────────────────────────
        // namespace === null targets the "other tags" name input
        // (searches all namespaces); otherwise it is one of the
        // special namespaces whose input is focused.
        suggestKey(namespace) {
            return namespace === null ? 'other' : 'ns:' + namespace;
        },

        closeTagSuggest() {
            clearTimeout(this.tagSuggest.timer);
            this.tagSuggest.key = null;
            this.tagSuggest.query = '';
            this.tagSuggest.items = [];
        },

        onTagSuggestFocus(namespace, event) {
            // Re-open when tabbing/clicking back into a filled input
            if (event.target.value.trim()) this.onTagSuggestInput(namespace, event);
        },

        onTagSuggestInput(namespace, event) {
            const q = event.target.value.trim();
            clearTimeout(this.tagSuggest.timer);
            if (!q) {
                if (this.tagSuggest.key === this.suggestKey(namespace)) this.closeTagSuggest();
                return;
            }

            const r = event.target.getBoundingClientRect();
            this.tagSuggest.key = this.suggestKey(namespace);
            this.tagSuggest.query = q;
            this.tagSuggest.pos = { left: r.left, top: r.bottom + 4, width: Math.max(r.width, 260) };
            this.tagSuggest.timer = setTimeout(() => this.fetchTagSuggestions(namespace, q), 200);
        },

        async fetchTagSuggestions(namespace, q) {
            // A newer keystroke may have arrived while debouncing
            if (this.tagSuggest.query !== q) return;
            this.tagSuggest.loading = true;
            try {
                const items = await API.searchTags(q, namespace);
                if (this.tagSuggest.query !== q) return; // stale response
                this.tagSuggest.items = items;
                this.tagSuggest.highlighted = 0;
            } catch (e) {
                // Autocomplete is best-effort; raw input still works
            } finally {
                this.tagSuggest.loading = false;
            }
        },

        get tagSuggestOpen() {
            if (!this.tagSuggest.key) return false;
            return this.tagSuggest.items.length > 0 || this.canAddNewTag;
        },

        get canAddNewTag() {
            const q = this.tagSuggest.query;
            if (!this.tagSuggest.key || !q) return false;
            return !this.tagSuggest.items.some(
                it => it.name.toLowerCase() === q.toLowerCase()
            );
        },

        get tagSuggestMaxIndex() {
            return this.tagSuggest.items.length + (this.canAddNewTag ? 0 : -1);
        },

        tagAlreadyAdded(item) {
            return this.editForm.tags.some(
                t => t.namespace === item.namespace && t.name === item.name
            );
        },

        tagSuggestKeydown(namespace, event) {
            if (event.key === 'ArrowDown' && this.tagSuggestOpen) {
                event.preventDefault();
                this.tagSuggest.highlighted = Math.min(this.tagSuggest.highlighted + 1, this.tagSuggestMaxIndex);
            } else if (event.key === 'ArrowUp' && this.tagSuggestOpen) {
                event.preventDefault();
                this.tagSuggest.highlighted = Math.max(this.tagSuggest.highlighted - 1, 0);
            } else if (event.key === 'Enter') {
                event.preventDefault();
                if (this.tagSuggestOpen && this.tagSuggest.highlighted < this.tagSuggest.items.length) {
                    this.selectTagSuggestion(this.tagSuggest.items[this.tagSuggest.highlighted]);
                } else {
                    // No suggestion picked: add the raw input as a new tag
                    this.addTagFromSuggestion();
                }
            } else if (event.key === 'Escape') {
                this.closeTagSuggest();
            }
        },

        onTagSuggestBlur() {
            // Dropdown items use @mousedown.prevent, so focus never
            // leaves the input when clicking one — blur means the user
            // clicked elsewhere
            this.closeTagSuggest();
        },

        suggestItemLabel(item) {
            const name = this.formatTagNameHtml(item);
            if (this.tagSuggest.key === 'other') {
                return `<span class="text-gray-400">${this.escapeHtml(item.namespace)}:</span> ${name}`;
            }
            return name;
        },

        selectTagSuggestion(item) {
            if (this.tagAlreadyAdded(item)) {
                this.showToast('标签已存在', 'error');
                this.closeTagSuggest();
                return;
            }

            this.editForm.tags.push({
                namespace: item.namespace,
                name: item.name,
                display_name: item.display_name,
            });

            if (this.tagSuggest.key === 'other') {
                // Keep the picked namespace for consecutive adds
                this.newTag.namespace = item.namespace;
                this.newTag.name = '';
            } else {
                this.newSpecialTag[this.tagSuggest.key.slice(3)] = '';
            }

            this.showToast(`已添加 ${item.namespace}:${item.name}`, 'success');
            this.closeTagSuggest();
        },

        addTagFromSuggestion() {
            const q = this.tagSuggest.query;
            if (!q) return;

            if (this.tagSuggest.key === 'other') {
                this.newTag.name = q;
                this.addTag();
            } else {
                const ns = this.tagSuggest.key.slice(3);
                if (this.addSpecialTag(ns, q)) this.newSpecialTag[ns] = '';
            }
            this.closeTagSuggest();
        },

        async toggleTagOrigin(tag) {
            if (!tag.id) {
                this.showToast('新标签保存后自动标记为手动', 'info');
                return;
            }
            const target = tag.origin === 'manual' ? null : 'manual';
            try {
                await API.setTagOrigin(this.selectedManga.gid, tag.namespace, tag.name, target);
                tag.origin = target;
                this.showToast(target === 'manual' ? '已标记为手动，拉取时保留' : '已取消手动标记', 'success');
            } catch (e) {
                this.showToast('标记失败: ' + e.message, 'error');
            }
        },

        async moveToTagConfirm(tag) {
            try {
                const r = await API.moveToTag(this.selectedManga.gid, tag.namespace, tag.name);
                this.showToast(`已移动到: ${r.target_folder}`, 'success');
                this.showMoveToTagDialog = false;
                await this.loadMangaList(this.listPage);
                await this.loadTreeData();
                await this.selectMangaFromList(this.selectedManga.gid);
            } catch (e) {
                this.showToast('移动失败: ' + e.message, 'error');
            }
        },

        removeTag(index) {
            this.editForm.tags.splice(index, 1);
        },

        fetchMangaTags() {
            if (!this.selectedManga) return;
            const gid = this.selectedManga.gid;
            return this.startTask('fetching_tags', '正在拉取标签...', () => API.fetchTags([gid]), 1, gid);
        },

        async organizeManga() {
            if (!this.selectedManga) return;
            try {
                const result = await API.organizeManga(this.selectedManga.gid);
                if (result.success) {
                    this.showToast(`整理成功: ${result.classification} → ${result.suggested_folder}`, 'success');
                    // Reload manga data
                    await this.selectManga(this.selectedManga.gid);
                    await this.loadMangaList();
                    await this.loadTreeData();
                    await this.updateStats();
                } else {
                    this.showToast('整理失败: ' + result.error, 'error');
                }
            } catch (e) {
                this.showToast('整理失败: ' + e.message, 'error');
            }
        },

        async batchFetchTags() {
            if (!this.selectedDirectory) return;
            const mangaList = this.getDirectoryMangaList(this.selectedDirectory);
            if (mangaList.length === 0) {
                this.showToast('目录中没有漫画', 'info');
                return;
            }

            const gids = mangaList.map(m => m.gid);
            return this.startTask('fetching_tags', `正在拉取 ${gids.length} 本漫画的标签...`,
                () => API.fetchTags(gids), gids.length);
        },

        async batchOrganize() {
            if (!this.selectedDirectory) return;
            const mangaList = this.getDirectoryMangaList(this.selectedDirectory);
            if (mangaList.length === 0) {
                this.showToast('目录中没有漫画', 'info');
                return;
            }

            const gids = mangaList.map(m => m.gid);
            return this.startTask('organizing', `正在整理 ${gids.length} 本漫画...`,
                () => API.batchOrganizeManga(gids), gids.length);
        },

        // ── Packing ────────────────────────────────────────────
        // 打包前置条件：已分组（target_folder 存在且非 _unknown）
        get canPack() {
            const tf = this.selectedManga?.target_folder;
            return !!tf && tf !== '_unknown';
        },
        get packDisabledReason() {
            if (!this.selectedManga) return '';
            const tf = this.selectedManga.target_folder;
            if (!tf || tf === '_unknown') return '未分组（待整理），先整理到位再打包';
            return '';
        },

        async packManga() {
            if (!this.selectedManga || this.packingSingle) return;
            const gid = this.selectedManga.gid;
            this.packingSingle = true;
            let message;
            let type = 'success';
            try {
                const r = await API.packManga(gid);
                const extra = r.skipped?.length ? `（${r.skipped.join('；')}）` : '';
                message = `已打包: ${r.path}（${r.pages} 页）${extra}`;
            } catch (e) {
                message = '打包失败: ' + e.message;
                type = 'error';
            }

            // Even a failed repair can move a broken archive out of packed.
            try {
                await this.refreshMangaViews(gid);
            } catch (e) {
                message += '；详情刷新失败: ' + e.message;
                if (type === 'success') type = 'info';
            } finally {
                this.packingSingle = false;
            }
            this.showToast(message, type);
        },

        async batchPack() {
            if (!this.selectedDirectory) return;
            const mangaList = this.getDirectoryMangaList(this.selectedDirectory);
            if (mangaList.length === 0) {
                this.showToast('目录中没有漫画', 'info');
                return;
            }

            const gids = mangaList.map(m => m.gid);
            return this.startTask('packing', `正在打包 ${gids.length} 本漫画...`,
                () => API.batchPackManga(gids), gids.length);
        },

        async packAll() {
            if (this.packingManga) return;
            const n = (this.stats.organized || 0) + (this.stats.packed || 0);
            const ok = await this.askConfirm({
                title: '📦 打包整个库',
                message: `将打包全部已分组漫画（约 ${n} 本：已整理 ${this.stats.organized} + 已入库 ${this.stats.packed}）。\n\n已入库且内容未变的自动跳过。`,
                confirmText: '开始打包',
            });
            if (!ok) return;

            return this.startTask('packing', '正在准备全库打包...', () => API.packAll());
        },

        async openSourcePath() {
            if (!this.selectedManga?.source_path) return;
            if (!this.selectedManga.source_exists) {
                this.showToast('源目录不存在（可能已手动清理）', 'info');
                return;
            }
            try {
                await API.openDirectory(this.selectedManga.source_path);
                this.showToast('已打开源目录', 'success');
            } catch (e) {
                this.showToast('打开目录失败: ' + e.message, 'error');
            }
        },

        async openTargetPath() {
            if (!this.selectedManga) return;
            // Packed: open the CBZ's containing folder in the library
            if (this.selectedManga.packed_path) {
                const rel = this.selectedManga.packed_path;
                const parent = rel.includes('/') ? rel.slice(0, rel.lastIndexOf('/')) : '';
                const base = this.config?.paths?.kavita_library || '';
                const target = parent ? `${base}/${parent}` : base;
                try {
                    await API.openDirectory(target);
                    this.showToast('已打开目标目录', 'success');
                } catch (e) {
                    this.showToast('打开目录失败: ' + e.message, 'error');
                }
                return;
            }
            // Not packed yet: fall back to copying the planned CBZ name
            const targetPath = this.selectedManga.final_title
                ? `${this.selectedManga.final_title}.cbz`
                : null;
            if (targetPath) {
                navigator.clipboard.writeText(targetPath).then(() => {
                    this.showToast('目标路径已复制到剪贴板', 'success');
                }).catch(() => {
                    this.showToast('目标: ' + targetPath, 'info');
                });
            } else {
                this.showToast('尚未设置整理后标题', 'info');
            }
        },

        // ── Editor ─────────────────────────────────────────────
        async saveManga() {
            if (!this.selectedManga) return;
            this.closeTagSuggest();
            // A submitted draft is still unsaved until the PUT succeeds.
            const baseline = mangaEditForm(this.editForm);
            const stored = mangaEditForm(this.selectedManga);
            const unsaved = new Set(Object.keys(baseline).filter(key =>
                JSON.stringify(baseline[key]) !== JSON.stringify(stored[key])));
            const save = { form: this.editForm, baseline, stored, unsaved };
            pendingSave = save;

            try {
                // Convert empty strings back to null for optional fields
                const updateData = {};
                for (const [key, value] of Object.entries(this.editForm)) {
                    if (key === 'status' && (value === 'packed' || value === this.selectedManga.status)) continue;
                    if (key === 'tags') {
                        // Include tags in update
                        updateData.tags = value;
                    } else if (value === '' && ['title_japanese', 'final_title', 'sub_title', 'category', 'language', 'notes'].includes(key)) {
                        updateData[key] = null;
                    } else {
                        updateData[key] = value;
                    }
                }

                const gid = this.selectedManga.gid;
                const revision = detailRevision;
                const saved = await API.updateManga(gid, updateData);
                save.confirmed = saved;
                this.showToast('保存成功', 'success');
                if (this.selectedManga?.gid === gid && pendingSave === save) {
                    if (revision === detailRevision && this.editForm === save.form) {
                        if (!selectingGid || selectingGid === gid) invalidateDetailRequests();
                        this.mergeMangaDetail(saved, save.baseline);
                    } else {
                        // Apply confirmed changes even if the follow-up read fails.
                        // A reopened form has its own baseline and independent edits.
                        const previous = this.editForm === save.form ? baseline : mangaEditForm(this.selectedManga);
                        this.mergeMangaDetail(reconcileSavedDetail(save, this.selectedManga), previous);
                        try {
                            await this.refreshMangaDetail(gid, true);
                        } catch (e) {
                            this.showToast('保存成功，详情刷新失败：' + e.message, 'error');
                        }
                    }
                }

                // Refresh list and tree
                await this.loadMangaList(this.listPage);
                await this.loadTreeData();
                await this.updateStats();
            } catch (e) {
                this.showToast('保存失败: ' + e.message, 'error');
            } finally {
                if (pendingSave === save) pendingSave = null;
            }
        },

        // ── Multi-select ───────────────────────────────────────
        toggleMangaSelect(gid, event) {
            if (event && event.ctrlKey) {
                // Ctrl+click for multi-select
                if (this.selectedMangas.has(gid)) {
                    this.selectedMangas.delete(gid);
                } else {
                    this.selectedMangas.add(gid);
                }
            } else if (event && event.shiftKey && this.selectedManga) {
                // Shift+click for range select
                const list = this.filteredMangaList;
                const currentIndex = list.findIndex(m => m.gid === gid);
                const lastIndex = list.findIndex(m => m.gid === this.selectedManga.gid);
                if (currentIndex !== -1 && lastIndex !== -1) {
                    const start = Math.min(currentIndex, lastIndex);
                    const end = Math.max(currentIndex, lastIndex);
                    for (let i = start; i <= end; i++) {
                        this.selectedMangas.add(list[i].gid);
                    }
                }
            } else {
                // Normal click - single select
                this.selectedMangas.clear();
                this.selectedMangas.add(gid);
                this.selectManga(gid);
            }
        },

        isMangaSelected(gid) {
            return this.selectedMangas.has(gid);
        },

        clearSelection() {
            this.selectedMangas.clear();
        },

        getSelectedMangaGids() {
            return Array.from(this.selectedMangas);
        },

        // ── Drag & Drop ────────────────────────────────────────
        initDragDrop() {
            // Initialize drag events on tree nodes
            this.$nextTick(() => {
                const treeEl = document.getElementById('manga-tree');
                if (!treeEl) return;

                // Make manga items draggable
                treeEl.addEventListener('dragstart', (e) => {
                    const item = e.target.closest('[data-manga-gid]');
                    if (item) {
                        this.isDragging = true;
                        this.dragSource = item.dataset.mangaGid;
                        e.dataTransfer.setData('text/plain', item.dataset.mangaGid);
                        e.dataTransfer.effectAllowed = 'move';
                        item.classList.add('opacity-50');
                        // Reveal hidden drop targets via CSS only — an
                        // Alpine re-render mid-drag would cancel the drag.
                        // Deferred: the browser captures the drag ghost at
                        // the end of dragstart; a synchronous layout of
                        // hundreds of revealed rows kills the ghost.
                        setTimeout(() => {
                            if (this.isDragging) treeEl.classList.add('drag-active');
                        }, 0);
                    }
                });

                treeEl.addEventListener('dragend', (e) => {
                    this.isDragging = false;
                    this.dragSource = null;
                    treeEl.classList.remove('drag-active');
                    const item = e.target.closest('[data-manga-gid]');
                    if (item) {
                        item.classList.remove('opacity-50');
                    }
                });
            });
        },

        handleDragOver(e) {
            e.preventDefault();
            e.dataTransfer.dropEffect = 'move';
        },

        handleDropOnCategory(e, nodeId, nodeName) {
            e.preventDefault();
            e.stopPropagation();
            const gid = e.dataTransfer.getData('text/plain');
            if (!gid) {
                console.log('No gid found in drag data');
                return;
            }

            console.log('Drop on:', nodeId, nodeName, 'gid:', gid);

            // Check if dropping on a series node
            if (nodeId.startsWith('series:')) {
                const seriesId = parseInt(nodeId.replace('series:', ''));
                console.log('Adding to series:', seriesId);
                this.addMangaToSeriesById(seriesId, gid);
            } else {
                // Dropping on an artist/group directory
                console.log('Moving to category:', nodeName);
                this.moveMangaToCategory(gid, nodeName);
            }
        },

        async addMangaToSeriesById(seriesId, gid) {
            try {
                await API.addMangaToSeries(seriesId, [{ gid, sort_order: 0 }]);
                this.showToast('已添加到系列', 'success');
                await this.loadTreeData();
            } catch (e) {
                this.showToast('添加到系列失败: ' + e.message, 'error');
            }
        },

        async moveMangaToCategory(gid, category) {
            try {
                await API.moveManga(gid, { target_folder: category });
                this.showToast('已移动到分类: ' + category, 'success');
                await this.loadMangaList(this.listPage);
                await this.loadTreeData();
            } catch (e) {
                this.showToast('移动失败: ' + e.message, 'error');
            }
        },

        async moveMangaToArtist(gid, artist) {
            try {
                await API.moveManga(gid, { artist });
                this.showToast('已设置作者: ' + artist, 'success');
                await this.loadMangaList(this.listPage);
                await this.loadTreeData();
            } catch (e) {
                this.showToast('移动失败: ' + e.message, 'error');
            }
        },

        async moveMangaToGroup(gid, group) {
            try {
                await API.moveManga(gid, { group });
                this.showToast('已设置社团: ' + group, 'success');
                await this.loadMangaList(this.listPage);
                await this.loadTreeData();
            } catch (e) {
                this.showToast('移动失败: ' + e.message, 'error');
            }
        },

        // ── Tag Namespaces ─────────────────────────────────────
        async loadNamespaces() {
            try {
                this.availableNamespaces = await API.getNamespaces();
            } catch (e) {
                this.showToast('加载命名空间失败', 'error');
            }
        },

        async createSeries() {
            if (!this.newSeries.name) {
                this.showToast('请输入系列名称', 'error');
                return;
            }

            try {
                const mangaGids = this.getSelectedMangaGids();
                const result = await API.createSeries({
                    name: this.newSeries.name,
                    description: this.newSeries.description,
                    manga_gids: mangaGids,
                    target_folder: this.selectedDirectory?.name || null,
                });

                this.showToast('系列创建成功', 'success');
                this.showSeriesDialog = false;
                this.newSeries = { name: '', description: '' };
                this.clearSelection();
                await this.loadTreeData();
            } catch (e) {
                this.showToast('创建系列失败: ' + e.message, 'error');
            }
        },

        async loadSeriesDetail(seriesId) {
            try {
                this.seriesDetail = await API.getSeries(seriesId);
                this.selectedSeries = seriesId;
            } catch (e) {
                this.showToast('加载系列详情失败', 'error');
            }
        },

        async reorderSeriesManga(seriesId, newOrder) {
            try {
                await API.reorderMangaInSeries(seriesId, newOrder);
                this.showToast('章节顺序已更新', 'success');
                await this.loadSeriesDetail(seriesId);
            } catch (e) {
                this.showToast('调整顺序失败: ' + e.message, 'error');
            }
        },

        openSeriesDialog() {
            // Allow creating empty series (no manga selected required)
            this.showSeriesDialog = true;
        },

        // ── Series Editing ─────────────────────────────────────
        editingSeriesName: false,
        editSeriesNameValue: '',

        startEditSeriesName() {
            if (!this.seriesDetail) return;
            this.editSeriesNameValue = this.seriesDetail.name;
            this.editingSeriesName = true;
            this.$nextTick(() => {
                const input = this.$refs.seriesNameInput;
                if (input) input.focus();
            });
        },

        async saveSeriesName() {
            if (!this.seriesDetail || !this.editSeriesNameValue.trim()) {
                this.editingSeriesName = false;
                return;
            }

            if (this.editSeriesNameValue.trim() === this.seriesDetail.name) {
                this.editingSeriesName = false;
                return;
            }

            try {
                await API.updateSeries(this.seriesDetail.id, { name: this.editSeriesNameValue.trim() });
                this.seriesDetail.name = this.editSeriesNameValue.trim();
                this.showToast('系列名称已更新', 'success');
                // Rename changes every member's pack path (series subfolder)
                // and rolls them back to 待重打 — the tree must follow
                await this.loadTreeData();
                await this.updateStats();
            } catch (e) {
                this.showToast('更新系列名称失败: ' + e.message, 'error');
                return;  // keep the edit box open for a retry
            }
            this.editingSeriesName = false;
        },

        cancelEditSeriesName() {
            this.editingSeriesName = false;
        },

        async deleteSeries(seriesId) {
            if (!seriesId) return;
            const ok = await this.askConfirm({
                title: '🗑️ 删除系列',
                message: '确定要删除这个系列吗？\n\n漫画不会被删除，仅解除系列关联。',
                confirmText: '删除',
                danger: true,
            });
            if (!ok) return;

            try {
                await API.deleteSeries(seriesId);
                if (this.selectedManga?.series?.some(series => series.id === seriesId)) {
                    await this.selectManga(this.selectedManga.gid);
                }
                this.showToast('系列已删除', 'success');
                this.seriesDetail = null;
                this.selectedSeries = null;
                await this.loadTreeData();
            } catch (e) {
                this.showToast('删除系列失败: ' + e.message, 'error');
            }
        },

        async removeMangaFromSeries(seriesId, mangaGid) {
            if (!seriesId || !mangaGid) return;
            const ok = await this.askConfirm({
                title: '从系列中移出',
                message: '确定要将这部漫画从系列中移出吗？\n\n移出后按独立漫画命名重新打包。',
                confirmText: '移出',
                danger: true,
            });
            if (!ok) return;

            try {
                await API.removeMangaFromSeries(seriesId, mangaGid);
                if (this.selectedManga?.gid === mangaGid) {
                    await this.selectManga(mangaGid);
                }
                this.showToast('已从系列中移出', 'success');
                // Reload series detail
                await this.loadSeriesDetail(seriesId);
                await this.loadTreeData();
            } catch (e) {
                this.showToast('移出失败: ' + e.message, 'error');
            }
        },

        async updateMangaChapter(seriesId, chapter) {
            if (!this.selectedManga) return;
            const gid = this.selectedManga.gid;
            try {
                const chapterValue = chapter === '' ? null : chapter;
                await API.reorderMangaInSeries(seriesId, [{
                    gid,
                    chapter: chapterValue,
                }]);
                await this.refreshMangaViews(gid);
                this.showToast('章节编号已更新', 'success');
                // Reload series detail if viewing
                if (this.selectedSeries) {
                    await this.loadSeriesDetail(this.selectedSeries);
                }
            } catch (e) {
                this.showToast('更新章节编号失败: ' + e.message, 'error');
            }
        },

        // ── Series Detection ───────────────────────────────────
        async detectSeries() {
            if (!this.selectedDirectory) return;
            const mangaList = this.getDirectoryMangaList(this.selectedDirectory);
            if (mangaList.length === 0) {
                this.showToast('目录中没有漫画', 'info');
                return;
            }

            const gids = mangaList.map(m => m.gid);
            this.detectingSeries = true;

            try {
                const result = await API.detectSeries(gids);
                this.detectedSeries = result.series_groups.map(group => {
                    const candidates = group.existing_series_candidates ?? (group.existing_series_id
                        ? [{ id: group.existing_series_id, name: group.existing_series_name }]
                        : []);
                    return {
                        ...group,
                        detected_name: group.series_name,
                        existing_series_candidates: candidates,
                        add_to_existing: candidates.length > 0,
                    };
                });
                this.detectedSingleWorks = result.single_works;
                this.showSeriesDetectionDialog = true;
            } catch (e) {
                this.showToast('系列检测失败: ' + e.message, 'error');
            } finally {
                this.detectingSeries = false;
            }
        },

        async applyDetectedSeries() {
            if (this.applyingSeries) return;
            this.applyingSeries = true;
            try {
                const series = this.detectedSeries.map(group => {
                    const candidates = group.existing_series_candidates;
                    const selected = group.add_to_existing
                        ? candidates.find(item => item.id === group.existing_series_id) : null;
                    if (group.add_to_existing && !selected) {
                        throw new Error('请按 ID 选择要加入的系列，或取消勾选后改名新建');
                    }
                    const name = (selected?.name ?? group.series_name)?.trim();
                    if (!name || name.length > 256) throw new Error('系列名称须为 1–256 个字符');
                    if (!selected && candidates.length > 1 && name === group.detected_name) {
                        throw new Error('同目录匹配到多个系列，请选择具体系列或改名新建');
                    }
                    return {
                        name,
                        target_folder: group.target_folder,
                        existing_series_id: selected?.id ?? null,
                        preview_token: group.preview_token,
                        detected_name: group.detected_name,
                        candidate_ids: candidates.map(item => item.id),
                        mangas: group.mangas.map((m, i) => ({
                            gid: m.gid, chapter: m.part || null, sort_order: i,
                        })),
                    };
                });
                const { created, linked } = await API.applyDetectedSeries(series);

                this.showToast(`已创建 ${created} 个系列，关联 ${linked} 本漫画`, 'success');
                this.showSeriesDetectionDialog = false;
                await this.refreshMangaViews();
            } catch (e) {
                this.showToast('应用系列失败: ' + e.message, 'error');
            } finally {
                this.applyingSeries = false;
            }
        },

        // ── Chat ───────────────────────────────────────────────
        async sendMessage() {
            if (!this.chatInput.trim()) return;
            if (!this.selectedManga) {
                this.showToast('请先选择一部漫画', 'error');
                return;
            }

            const message = this.chatInput.trim();
            this.chatMessages.push({ role: 'user', content: message });
            this.chatInput = '';

            // Scroll to bottom
            this.$nextTick(() => {
                const container = document.getElementById('chat-messages');
                if (container) container.scrollTop = container.scrollHeight;
            });

            try {
                const result = await API.aiChat(this.selectedManga.gid, message);
                this.chatMessages.push({ role: 'assistant', content: result.response || '无响应' });
            } catch (e) {
                this.chatMessages.push({ role: 'assistant', content: '请求失败: ' + e.message });
            }

            // Scroll to bottom again
            this.$nextTick(() => {
                const container = document.getElementById('chat-messages');
                if (container) container.scrollTop = container.scrollHeight;
            });
        },

        async aiSuggest() {
            if (!this.selectedManga) {
                this.showToast('请先选择一部漫画', 'error');
                return;
            }

            this.chatMessages.push({ role: 'user', content: '请给出分类建议' });

            try {
                const result = await API.aiSuggest(this.selectedManga.gid);
                this.chatMessages.push({
                    role: 'assistant',
                    content: result.suggestions || '暂无建议'
                });
            } catch (e) {
                this.chatMessages.push({ role: 'assistant', content: '请求失败: ' + e.message });
            }

            // Scroll to bottom
            this.$nextTick(() => {
                const container = document.getElementById('chat-messages');
                if (container) container.scrollTop = container.scrollHeight;
            });
        },

        clearChat() {
            this.chatMessages = [];
        },

        // ── SortableJS ─────────────────────────────────────────
        // Note: SortableJS is not compatible with hierarchical tree view
        // Drag-and-drop is disabled for now

        // ── Utility ────────────────────────────────────────────
        formatFileSize(bytes) {
            if (!bytes) return '';
            const units = ['B', 'KB', 'MB', 'GB', 'TB'];
            let i = 0;
            while (bytes >= 1024 && i < units.length - 1) {
                bytes /= 1024;
                i++;
            }
            return bytes.toFixed(1) + ' ' + units[i];
        },

        formatDate(dateStr) {
            if (!dateStr) return '-';
            const date = new Date(dateStr);
            return date.toLocaleString('zh-CN', {
                month: '2-digit',
                day: '2-digit',
                hour: '2-digit',
                minute: '2-digit',
            });
        },
    };
}
