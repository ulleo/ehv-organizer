/**
 * API client for EHV Organizer backend.
 */
const API = {
    /**
     * Make a GET request.
     * @param {string} url - The URL to request
     * @returns {Promise<any>} The JSON response
     */
    async get(url) {
        const res = await fetch(url);
        if (!res.ok) throw new Error(`GET ${url} failed: ${res.status}`);
        return res.json();
    },

    /**
     * Make a PUT request.
     * @param {string} url - The URL to request
     * @param {object} body - The request body
     * @returns {Promise<any>} The JSON response
     */
    async put(url, body) {
        const res = await fetch(url, {
            method: 'PUT',
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify(body),
        });
        if (!res.ok) throw new Error(`PUT ${url} failed: ${res.status}`);
        return res.json();
    },

    /**
     * Make a POST request.
     * @param {string} url - The URL to request
     * @param {object} body - The request body
     * @returns {Promise<any>} The JSON response
     */
    async post(url, body = {}) {
        const res = await fetch(url, {
            method: 'POST',
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify(body),
        });
        if (!res.ok) throw new Error(`POST ${url} failed: ${res.status}`);
        return res.json();
    },

    /**
     * Make a DELETE request.
     * @param {string} url - The URL to request
     * @returns {Promise<any>} The JSON response
     */
    async delete(url) {
        const res = await fetch(url, {
            method: 'DELETE',
        });
        if (!res.ok) throw new Error(`DELETE ${url} failed: ${res.status}`);
        return res.json();
    },

    // ── Manga API ──────────────────────────────────────────────

    /**
     * List manga with pagination and filters.
     * @param {object} params - Query parameters
     * @returns {Promise<object>} Paginated manga list
     */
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

    /**
     * Get manga details by GID.
     * @param {string} gid - The manga GID
     * @returns {Promise<object>} Manga details
     */
    async getManga(gid) {
        return this.get(`/api/manga/${encodeURIComponent(gid)}`);
    },

    /**
     * Update manga information.
     * @param {string} gid - The manga GID
     * @param {object} data - The update data
     * @returns {Promise<object>} Updated manga details
     */
    async updateManga(gid, data) {
        return this.put(`/api/manga/${encodeURIComponent(gid)}`, data);
    },

    // ── Config API ─────────────────────────────────────────────

    /**
     * Get application config.
     * @returns {Promise<object>} Config data
     */
    async getConfig() {
        return this.get('/api/config');
    },

    /**
     * Update application config.
     * @param {object} data - Config data to update
     * @returns {Promise<object>} Updated config
     */
    async updateConfig(data) {
        return this.put('/api/config', { data });
    },

    // ── Scan API ───────────────────────────────────────────────

    /**
     * Trigger manga scan.
     * @returns {Promise<object>} Scan result
     */
    async scan() {
        return this.post('/api/scan');
    },

    // ── Health API ─────────────────────────────────────────────

    /**
     * Check health status.
     * @returns {Promise<object>} Health status
     */
    async health() {
        return this.get('/api/health');
    },

    // ── Tree API ──────────────────────────────────────────────

    /**
     * Get the tree view of kavita_library.
     * @returns {Promise<object>} Tree structure with stats
     */
    async getTree() {
        return this.get('/api/tree');
    },

    // ── Series API ────────────────────────────────────────────

    /**
     * List all series.
     * @returns {Promise<Array>} List of series
     */
    async listSeries() {
        return this.get('/api/series');
    },

    /**
     * Create a new series.
     * @param {object} data - Series data with name, description, manga_gids
     * @returns {Promise<object>} Created series
     */
    async createSeries(data) {
        return this.post('/api/series', data);
    },

    /**
     * Get series details.
     * @param {number} seriesId - Series ID
     * @returns {Promise<object>} Series details with manga list
     */
    async getSeries(seriesId) {
        return this.get(`/api/series/${seriesId}`);
    },

    /**
     * Add manga to a series.
     * @param {number} seriesId - Series ID
     * @param {Array} manga - Array of {gid, chapter, sort_order}
     * @returns {Promise<object>} Result
     */
    async addMangaToSeries(seriesId, manga) {
        return this.post(`/api/series/${seriesId}/manga`, { manga });
    },

    /**
     * Remove manga from a series.
     * @param {number} seriesId - Series ID
     * @param {string} mangaGid - Manga GID
     * @returns {Promise<object>} Result
     */
    async removeMangaFromSeries(seriesId, mangaGid) {
        return this.delete(`/api/series/${seriesId}/manga/${mangaGid}`);
    },

    /**
     * Reorder manga in a series.
     * @param {number} seriesId - Series ID
     * @param {Array} mangaOrder - Array of {gid, sort_order, chapter}
     * @returns {Promise<object>} Result
     */
    async reorderMangaInSeries(seriesId, mangaOrder) {
        return this.put(`/api/series/${seriesId}/reorder`, { manga_order: mangaOrder });
    },

    // ── Manga Operations API ──────────────────────────────────

    /**
     * Move manga to different category or update artist/group.
     * @param {string} gid - Manga GID
     * @param {object} data - {category, artist, group}
     * @returns {Promise<object>} Result
     */
    async moveManga(gid, data) {
        return this.post(`/api/manga/${gid}/move`, data);
    },

    // ── AI API ─────────────────────────────────────────────────

    /**
     * Get AI classification suggestions for a manga.
     * @param {string} gid - The manga GID
     * @returns {Promise<object>} AI suggestions
     */
    async aiSuggest(gid) {
        return this.post('/api/ai/suggest', { gid });
    },

    /**
     * Send a chat message with manga context.
     * @param {string} gid - The manga GID
     * @param {string} message - The chat message
     * @returns {Promise<object>} AI response
     */
    async aiChat(gid, message) {
        return this.post('/api/ai/chat', { gid, message });
    },
};
