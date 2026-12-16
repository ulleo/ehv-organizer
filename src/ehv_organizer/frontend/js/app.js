/**
 * Alpine.js application for EHV Organizer.
 */
function app() {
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
        config: null,

        // ── Toast ──────────────────────────────────────────────
        toast: { show: false, message: '', type: 'info' },

        // ── Dashboard Stats ────────────────────────────────────
        stats: {
            pending: 0,
            organized: 0,
            error: 0,
        },

        // ── Manga Tree ─────────────────────────────────────────
        mangaList: [],
        treeSearch: '',
        treeFilter: 'all',
        selectedManga: null,
        treeData: null,
        expandedNodes: {},

        // ── Editor ─────────────────────────────────────────────
        editForm: {
            title: '',
            title_japanese: '',
            final_title: '',
            category: '',
            language: '',
            status: 'pending',
            notes: '',
            tags: [],
        },
        newTag: {
            namespace: '',
            name: '',
        },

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
        seriesList: [],
        showSeriesDialog: false,
        newSeries: {
            name: '',
            description: '',
        },
        selectedSeries: null,
        seriesDetail: null,

        // ── Status Labels ──────────────────────────────────────
        statusLabels: {
            pending: '待整理',
            organized: '已入库',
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

            // Load series list
            await this.loadSeriesList();

            // Update stats
            this.updateStats();

            // Clock
            this.updateClock();
            setInterval(() => this.updateClock(), 1000);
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

        // ── Config ─────────────────────────────────────────────
        async saveConfig() {
            try {
                const c = await API.updateConfig(this.config);
                this.config = c.data;
                this.showToast('设置已保存', 'success');
            } catch (e) {
                this.showToast('保存失败: ' + e.message, 'error');
            }
        },

        // ── Scan ───────────────────────────────────────────────
        async triggerScan() {
            try {
                this.showToast('正在扫描...', 'info');
                await API.scan();
                this.showToast('扫描完成', 'success');
                await this.loadMangaList();
                await this.loadTreeData();
                await this.updateStats();
            } catch (e) {
                this.showToast('扫描失败: ' + e.message, 'error');
            }
        },

            // Initialize SortableJS for tree view
            this.$nextTick(() => {
                this.initSortable();
            });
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

        // ── Config ─────────────────────────────────────────────
        async saveConfig() {
            try {
                const c = await API.updateConfig(this.config);
                this.config = c.data;
                this.showToast('设置已保存', 'success');
            } catch (e) {
                this.showToast('保存失败: ' + e.message, 'error');
            }
        },

        // ── Scan ───────────────────────────────────────────────
        async triggerScan() {
            try {
                this.showToast('正在扫描...', 'info');
                await API.scan();
                this.showToast('扫描完成', 'success');
                await this.loadMangaList();
                await this.loadTreeData();
                this.updateStats();
            } catch (e) {
                this.showToast('扫描失败: ' + e.message, 'error');
            }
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
                // Load all manga for accurate stats
                const result = await API.listManga({ page: 1, page_size: 1000 });
                this.stats.pending = result.items.filter(m => m.status === 'pending').length;
                this.stats.organized = result.items.filter(m => m.status === 'organized').length;
                this.stats.error = result.items.filter(m => m.status === 'error').length;
            } catch (e) {
                // Fallback to counting from current list
                this.stats.pending = this.mangaList.filter(m => m.status === 'pending').length;
                this.stats.organized = this.mangaList.filter(m => m.status === 'organized').length;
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
            } catch (e) {
                this.showToast('加载目录树失败', 'error');
            }
        },

        toggleNode(nodeId) {
            if (this.expandedNodes[nodeId]) {
                delete this.expandedNodes[nodeId];
            } else {
                this.expandedNodes[nodeId] = true;
            }
        },

        isNodeExpanded(nodeId) {
            return !!this.expandedNodes[nodeId];
        },

        selectTreeNode(node) {
            if (node.gid) {
                this.selectManga(node.gid);
            }
        },

        getNodeStatusClass(status) {
            switch (status) {
                case 'organized':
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
            const filteredChildren = this.filterTreeNodes(node);
            if (!filteredChildren || filteredChildren.length === 0) return '';

            let html = '';
            const indent = depth * 16;

            for (const child of filteredChildren) {
                const isExpanded = this.isNodeExpanded(child.id);
                const hasChildren = child.children && child.children.length > 0;
                const isSelected = this.selectedManga?.gid === child.gid;

                // Status class
                let statusClass = '';
                if (child.status === 'organized') statusClass = 'text-green-600 bg-green-50';
                else if (child.status === 'pending') statusClass = 'text-yellow-600 bg-yellow-50';
                else if (child.status === 'error') statusClass = 'text-red-600 bg-red-50';

                // Icon
                let icon = '📄';
                if (child.type === 'directory') icon = isExpanded ? '📂' : '📁';
                else if (child.type === 'cbz') icon = '📦';
                else if (child.type === 'manga') icon = '📖';

                // Expand/collapse icon
                let expandIcon = '';
                if (child.type === 'directory') {
                    expandIcon = isExpanded ? '▼' : '▶';
                }

                // Status label
                const statusLabel = this.statusLabels[child.status] || child.status || '';

                // Build node HTML
                html += `<div style="margin-left: ${indent}px">`;
                html += `<div
                    class="px-2 py-1.5 cursor-pointer rounded transition-colors ${isSelected ? 'bg-blue-50 border-l-4 border-blue-500' : 'hover:bg-gray-50 border-l-4 border-transparent'}"
                    ${child.gid ? `draggable="true" data-manga-gid="${child.gid}"` : ''}
                    @click="${child.type === 'directory' ? `toggleNode('${child.id}')` : `selectTreeNode(${JSON.stringify(child).replace(/"/g, '&quot;')})`}"
                    ${child.type === 'directory' ? `@dragover.prevent="handleDragOver($event)" @drop="handleDropOnCategory($event, '${child.name}')"` : ''}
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

                // Status badge
                if (statusLabel) {
                    html += `<span class="px-1.5 py-0.5 text-xs rounded-full ${statusClass}">${statusLabel}</span>`;
                }

                html += `</div></div>`;

                // Children
                if (hasChildren && isExpanded) {
                    html += `<div class="ml-4 border-l border-gray-200">`;
                    html += this.renderTree(child, depth + 1);
                    html += `</div>`;
                }

                html += `</div>`;
            }

            return html;
        },

        filterTreeNodes(node) {
            if (!this.treeData) return [];

            let filtered = node.children || [];

            // Apply status filter
            if (this.treeFilter !== 'all') {
                filtered = filtered.filter(child => {
                    if (child.status === this.treeFilter) return true;
                    if (child.type === 'directory') {
                        return this.hasDescendantWithStatus(child, this.treeFilter);
                    }
                    return false;
                });
            }

            // Apply search filter
            if (this.treeSearch) {
                const search = this.treeSearch.toLowerCase();
                filtered = filtered.filter(child => {
                    if (child.name.toLowerCase().includes(search)) return true;
                    if (child.metadata?.title?.toLowerCase().includes(search)) return true;
                    if (child.metadata?.final_title?.toLowerCase().includes(search)) return true;
                    if (child.type === 'directory') {
                        return this.hasDescendantWithName(child, search);
                    }
                    return false;
                });
            }

            return filtered;
        },

        hasDescendantWithStatus(node, status) {
            if (node.status === status) return true;
            return (node.children || []).some(child => this.hasDescendantWithStatus(child, status));
        },

        hasDescendantWithName(node, search) {
            if (node.name.toLowerCase().includes(search)) return true;
            if (node.metadata?.title?.toLowerCase().includes(search)) return true;
            if (node.metadata?.final_title?.toLowerCase().includes(search)) return true;
            return (node.children || []).some(child => this.hasDescendantWithName(child, search));
        },

        // ── Manga Selection ────────────────────────────────────
        async selectManga(gid) {
            try {
                this.selectedManga = await API.getManga(gid);
                this.editForm = {
                    title: this.selectedManga.title || '',
                    title_japanese: this.selectedManga.title_japanese || '',
                    final_title: this.selectedManga.final_title || '',
                    category: this.selectedManga.category || '',
                    language: this.selectedManga.language || '',
                    status: this.selectedManga.status || 'pending',
                    notes: this.selectedManga.notes || '',
                    tags: (this.selectedManga.tags || []).map(t => ({
                        namespace: t.namespace,
                        name: t.name,
                    })),
                };
                this.newTag = { namespace: '', name: '' };
            } catch (e) {
                this.showToast('加载漫画详情失败', 'error');
            }
        },

        selectMangaFromList(gid) {
            this.currentView = 'manga';
            this.$nextTick(() => {
                this.selectManga(gid);
            });
        },

        // ── Tag Management ─────────────────────────────────────
        addTag() {
            if (!this.newTag.namespace || !this.newTag.name) {
                this.showToast('请选择命名空间并输入标签名称', 'error');
                return;
            }

            // Check for duplicate
            const exists = this.editForm.tags.some(
                t => t.namespace === this.newTag.namespace && t.name === this.newTag.name
            );
            if (exists) {
                this.showToast('标签已存在', 'error');
                return;
            }

            this.editForm.tags.push({
                namespace: this.newTag.namespace,
                name: this.newTag.name,
            });

            // Reset input
            this.newTag = { namespace: '', name: '' };
        },

        removeTag(index) {
            this.editForm.tags.splice(index, 1);
        },

        // ── Editor ─────────────────────────────────────────────
        async saveManga() {
            if (!this.selectedManga) return;

            try {
                // Convert empty strings back to null for optional fields
                const updateData = {};
                for (const [key, value] of Object.entries(this.editForm)) {
                    if (key === 'tags') {
                        // Include tags in update
                        updateData.tags = value;
                    } else if (value === '' && ['title_japanese', 'final_title', 'category', 'language', 'notes'].includes(key)) {
                        updateData[key] = null;
                    } else {
                        updateData[key] = value;
                    }
                }

                this.selectedManga = await API.updateManga(this.selectedManga.gid, updateData);
                this.editForm = {
                    title: this.selectedManga.title || '',
                    title_japanese: this.selectedManga.title_japanese || '',
                    final_title: this.selectedManga.final_title || '',
                    category: this.selectedManga.category || '',
                    language: this.selectedManga.language || '',
                    status: this.selectedManga.status || 'pending',
                    notes: this.selectedManga.notes || '',
                    tags: (this.selectedManga.tags || []).map(t => ({
                        namespace: t.namespace,
                        name: t.name,
                    })),
                };
                this.showToast('保存成功', 'success');

                // Refresh list and tree
                await this.loadMangaList(this.listPage);
                await this.loadTreeData();
                await this.updateStats();
            } catch (e) {
                this.showToast('保存失败: ' + e.message, 'error');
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
                    }
                });

                treeEl.addEventListener('dragend', (e) => {
                    this.isDragging = false;
                    this.dragSource = null;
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

        handleDropOnCategory(e, category) {
            e.preventDefault();
            const gid = e.dataTransfer.getData('text/plain');
            if (gid) {
                this.moveMangaToCategory(gid, category);
            }
        },

        async moveMangaToCategory(gid, category) {
            try {
                await API.moveManga(gid, { category });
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

        // ── Series Management ──────────────────────────────────
        async loadSeriesList() {
            try {
                this.seriesList = await API.listSeries();
            } catch (e) {
                this.showToast('加载系列列表失败', 'error');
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
                });

                this.showToast('系列创建成功', 'success');
                this.showSeriesDialog = false;
                this.newSeries = { name: '', description: '' };
                this.clearSelection();
                await this.loadSeriesList();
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

        async addMangaToSeries(seriesId) {
            try {
                const mangaGids = this.getSelectedMangaGids();
                const manga = mangaGids.map((gid, index) => ({
                    gid,
                    sort_order: index,
                }));
                await API.addMangaToSeries(seriesId, manga);
                this.showToast('已添加到系列', 'success');
                this.clearSelection();
                await this.loadSeriesDetail(seriesId);
            } catch (e) {
                this.showToast('添加到系列失败: ' + e.message, 'error');
            }
        },

        async removeMangaFromSeries(seriesId, mangaGid) {
            try {
                await API.removeMangaFromSeries(seriesId, mangaGid);
                this.showToast('已从系列移除', 'success');
                await this.loadSeriesDetail(seriesId);
            } catch (e) {
                this.showToast('从系列移除失败: ' + e.message, 'error');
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
            if (this.selectedMangas.size === 0) {
                this.showToast('请先选择漫画', 'error');
                return;
            }
            this.showSeriesDialog = true;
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
