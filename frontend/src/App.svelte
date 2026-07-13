<script>
  import { onMount } from "svelte";
  import {
    CreateTask,
    ListTasks,
    UpdateTaskContent,
    UpdateTaskStatus,
    UpdateTaskPriority,
    UpdateTaskDescription,
    ToggleTaskHide,
    SoftDeleteTask,
    RestoreTask,
    PermanentDeleteTask,
  } from "../wailsjs/go/main/App";

  const STATUS_META = {
    open: { label: "Open", color: "#6366f1" },
    ongoing: { label: "Ongoing", color: "#f59e0b" },
    review: { label: "Review", color: "#8b5cf6" },
    hold: { label: "On Hold", color: "#64748b" },
    closed: { label: "Closed", color: "#10b981" },
  };
  const PRIORITY_META = {
    low: { label: "Low", color: "#64748b" },
    high: { label: "High", color: "#f97316" },
    critical: { label: "Critical", color: "#ef4444" },
  };

  // ---------- THEME ----------

  // ---------- State ----------
  let theme = $state("light");
  let tasks = $state([]);
  let editingId = $state(null);
  let editDraft = $state("");
  let draftContent = $state("");
  let filterStatus = $state("all");
  let filterPriority = $state("all");
  let showHidden = $state(false);
  let showDeleted = $state(false);
  let expandedId = $state(null);
  let loading = $state(true);
  let errorMsg = $state("");
  let pendingIds = $state(new Set()); // rows with an in-flight request

  onMount(async () => {
    await refresh();
    loading = false;
    const prefersDark = window.matchMedia(
      "(prefers-color-scheme: dark)",
    ).matches;
    theme = prefersDark ? "dark" : "light";
  });

  async function refresh() {
    try {
      tasks = await ListTasks();
      errorMsg = "";
    } catch (err) {
      errorMsg = `Failed to load tasks: ${err}`;
    }
  }

  $effect(() => {
    document.documentElement.setAttribute("data-theme", theme);
  });

  function toggleTheme() {
    theme = theme === "light" ? "dark" : "light";
  }

  function withPending(id, fn) {
    pendingIds.add(id);
    pendingIds = new Set(pendingIds);
    return fn().finally(() => {
      pendingIds.delete(id);
      pendingIds = new Set(pendingIds);
    });
  }

  // ---------- Quick-add ----------
  async function commitDraft() {
    const text = draftContent.trim();
    if (!text) return;
    draftContent = ""; // reset immediately — feels instant, next input is "fresh"
    try {
      const created = await CreateTask(text);
      tasks = [created, ...tasks];
    } catch (err) {
      errorMsg = `Failed to create task: ${err}`;
      draftContent = text; // restore so the user doesn't lose their input
    }
  }

  function handleDraftKeydown(e) {
    if (e.key === "Enter") {
      e.preventDefault();
      commitDraft();
    }
  }

  function handleDraftBlur() {
    if (draftContent.trim()) commitDraft();
  }

  // ---------- Edit Title -------------------

  function startEditTitle(task) {
    if (task.deletedAt) return;
    editingId = task.id;
    editDraft = task.content;
    // let expanded state stay whatever it was; editing doesn't require expansion
  }

  async function commitTitleEdit(task) {
    const trimmed = editDraft.trim();
    editingId = null;

    if (!trimmed || trimmed === task.content) return;

    const prev = task.content;
    patchLocal(task.id, { content: trimmed });
    try {
      await withPending(task.id, () => UpdateTaskContent(task.id, trimmed));
    } catch (err) {
      patchLocal(task.id, { content: prev });
      errorMsg = `Failed to update title: ${err}`;
    }
  }

  function handleTitleKeydown(e, task) {
    if (e.key === "Enter") {
      e.preventDefault();
      e.target.blur(); // triggers commitTitleEdit via onblur
    } else if (e.key === "Escape") {
      editingId = null;
      e.target.blur();
    }
  }

  // ---------- Mutations (optimistic + reconcile) ----------
  function patchLocal(id, patch) {
    tasks = tasks.map((t) => (t.id === id ? { ...t, ...patch } : t));
  }

  async function setStatus(task, newStatus) {
    const prev = task.status;
    patchLocal(task.id, { status: newStatus });
    try {
      await withPending(task.id, () => UpdateTaskStatus(task.id, newStatus));
    } catch (err) {
      patchLocal(task.id, { status: prev });
      errorMsg = `Failed to update status: ${err}`;
    }
  }

  async function setPriority(task, newPriority) {
    const prev = task.priority;
    patchLocal(task.id, { priority: newPriority });
    try {
      await withPending(task.id, () =>
        UpdateTaskPriority(task.id, newPriority),
      );
    } catch (err) {
      patchLocal(task.id, { priority: prev });
      errorMsg = `Failed to update priority: ${err}`;
    }
  }

  let descTimers = new Map();
  function updateDescription(task, value) {
    patchLocal(task.id, { description: value });
    clearTimeout(descTimers.get(task.id));
    // debounce writes to Go while typing
    const timer = setTimeout(async () => {
      try {
        await UpdateTaskDescription(task.id, value);
      } catch (err) {
        errorMsg = `Failed to save description: ${err}`;
      }
    }, 400);
    descTimers.set(task.id, timer);
  }

  async function toggleHide(task) {
    const prev = task.hide;
    patchLocal(task.id, { hide: !prev });
    try {
      await withPending(task.id, () => ToggleTaskHide(task.id));
    } catch (err) {
      patchLocal(task.id, { hide: prev });
      errorMsg = `Failed to toggle hide: ${err}`;
    }
  }

  async function softDelete(task) {
    const prevDeletedAt = task.deletedAt;
    patchLocal(task.id, { deletedAt: new Date().toISOString() });
    try {
      const updated = await SoftDeleteTask(task.id);
      patchLocal(task.id, updated);
    } catch (err) {
      patchLocal(task.id, { deletedAt: prevDeletedAt });
      errorMsg = `Failed to delete: ${err}`;
    }
  }

  async function restore(task) {
    patchLocal(task.id, { deletedAt: null });
    try {
      const updated = await RestoreTask(task.id);
      patchLocal(task.id, updated);
    } catch (err) {
      errorMsg = `Failed to restore: ${err}`;
      await refresh();
    }
  }

  async function permanentDelete(task) {
    const snapshot = tasks;
    tasks = tasks.filter((t) => t.id !== task.id);
    try {
      await PermanentDeleteTask(task.id);
    } catch (err) {
      tasks = snapshot;
      errorMsg = `Failed to permanently delete: ${err}`;
    }
  }

  function toggleExpand(id) {
    expandedId = expandedId === id ? null : id;
  }

  // ---------- Derived ----------
  let visibleTasks = $derived.by(() => {
    return tasks.filter((t) => {
      if (showDeleted) return !!t.deletedAt;
      if (t.deletedAt) return false;
      if (t.hide && !showHidden) return false;
      if (filterStatus !== "all" && t.status !== filterStatus) return false;
      if (filterPriority !== "all" && t.priority !== filterPriority)
        return false;
      return true;
    });
  });

  let stats = $derived.by(() => {
    const active = tasks.filter((t) => !t.deletedAt);
    const byStatus = {};
    for (const key of Object.keys(STATUS_META)) {
      byStatus[key] = active.filter((t) => t.status === key).length;
    }
    return {
      total: active.length,
      byStatus,
      hidden: active.filter((t) => t.hide).length,
      deleted: tasks.filter((t) => t.deletedAt).length,
    };
  });

  function formatDate(iso) {
    if (!iso) return "—";
    return new Date(iso).toLocaleString(undefined, {
      month: "short",
      day: "numeric",
      hour: "2-digit",
      minute: "2-digit",
    });
  }
</script>

<main>
  <header class="header">
    <div class="title-and-menu-container">
      <p class="subtitle">Lightweight task &amp; bug tracker</p>

      <button class="theme-toggle" onclick={toggleTheme} title="Toggle theme">
        {theme === "light" ? "🌙" : "☀️"}
      </button>
    </div>

    {#if errorMsg}
      <div class="error-banner" role="alert">
        {errorMsg}
        <button onclick={() => (errorMsg = "")}>✕</button>
      </div>
    {/if}

    <div class="stats">
      <div class="stat stat-total">
        <span class="stat-value">{stats.total}</span>
        <span class="stat-label">Total</span>
      </div>
      {#each Object.entries(STATUS_META) as [key, meta]}
        <div class="stat" style="--accent: {meta.color}">
          <span class="stat-value">{stats.byStatus[key] ?? 0}</span>
          <span class="stat-label">{meta.label}</span>
        </div>
      {/each}
      <div class="stat stat-muted">
        <span class="stat-value">{stats.hidden}</span>
        <span class="stat-label">Hidden</span>
      </div>
      <div class="stat stat-muted">
        <span class="stat-value">{stats.deleted}</span>
        <span class="stat-label">Deleted</span>
      </div>
    </div>
  </header>

  <section class="toolbar">
    <div class="filters">
      <select bind:value={filterStatus} disabled={showDeleted}>
        <option value="all">All statuses</option>
        {#each Object.entries(STATUS_META) as [key, meta]}
          <option value={key}>{meta.label}</option>
        {/each}
      </select>

      <select bind:value={filterPriority} disabled={showDeleted}>
        <option value="all">All priorities</option>
        {#each Object.entries(PRIORITY_META) as [key, meta]}
          <option value={key}>{meta.label}</option>
        {/each}
      </select>

      <label class="toggle">
        <input
          type="checkbox"
          bind:checked={showHidden}
          disabled={showDeleted}
        />
        Show hidden
      </label>

      <label class="toggle">
        <input type="checkbox" bind:checked={showDeleted} />
        Trash ({stats.deleted})
      </label>
    </div>
  </section>

  <section class="list">
    {#if loading}
      <div class="empty">Loading tasks…</div>
    {:else if visibleTasks.length === 0}
      <div class="empty">
        {showDeleted
          ? "Trash is empty."
          : "No tasks match the current filters."}
      </div>
    {/if}

    {#each visibleTasks as task (task.id)}
      <article
        class="task"
        class:hidden-task={task.hide}
        class:deleted-task={task.deletedAt}
        class:pending={pendingIds.has(task.id)}
      >
        <div class="task-row">
          <button
            class="expand-btn"
            onclick={() => toggleExpand(task.id)}
            aria-label="Toggle description"
          >
            {expandedId === task.id ? "▾" : "▸"}
          </button>

          {#if editingId === task.id}
            <input
              class="task-title-input"
              value={editDraft}
              oninput={(e) => (editDraft = e.target.value)}
              onblur={() => commitTitleEdit(task)}
              onkeydown={(e) => handleTitleKeydown(e, task)}
            />
          {:else}
            <button
              class="task-content"
              onclick={() => startEditTitle(task)}
              disabled={!!task.deletedAt}
              title={task.deletedAt ? "" : "Click to edit"}
            >
              {task.content}
            </button>
          {/if}

          <select
            class="pill"
            style="--accent: {STATUS_META[task.status].color}"
            value={task.status}
            onchange={(e) => setStatus(task, e.target.value)}
            disabled={!!task.deletedAt}
          >
            {#each Object.entries(STATUS_META) as [key, meta]}
              <option value={key}>{meta.label}</option>
            {/each}
          </select>

          <select
            class="pill"
            style="--accent: {PRIORITY_META[task.priority].color}"
            value={task.priority}
            onchange={(e) => setPriority(task, e.target.value)}
            disabled={!!task.deletedAt}
          >
            {#each Object.entries(PRIORITY_META) as [key, meta]}
              <option value={key}>{meta.label}</option>
            {/each}
          </select>

          <div class="actions">
            {#if task.deletedAt}
              <button
                class="icon-btn"
                onclick={() => restore(task)}
                title="Restore">↺</button
              >
              <button
                class="icon-btn danger"
                onclick={() => permanentDelete(task)}
                title="Delete forever">✕</button
              >
            {:else}
              <button
                class="icon-btn"
                onclick={() => toggleHide(task)}
                title={task.hide ? "Unhide" : "Hide"}
              >
                {task.hide ? "🙈" : "👁"}
              </button>
              <button
                class="icon-btn danger"
                onclick={() => softDelete(task)}
                title="Move to trash">🗑</button
              >
            {/if}
          </div>
        </div>

        {#if expandedId === task.id}
          <div class="task-detail">
            <textarea
              placeholder="Add a description…"
              value={task.description}
              oninput={(e) => updateDescription(task, e.target.value)}
              disabled={!!task.deletedAt}
            ></textarea>
            <div class="meta">
              <span>Created: {formatDate(task.createdAt)}</span>
              <span>Updated: {formatDate(task.updatedAt)}</span>
              {#if task.deletedAt}<span
                  >Deleted: {formatDate(task.deletedAt)}</span
                >{/if}
            </div>
          </div>
        {/if}
      </article>
    {/each}
  </section>

  {#if !showDeleted}
    <section class="quick-add">
      <input
        type="text"
        placeholder="Type a task and press Enter…"
        bind:value={draftContent}
        onkeydown={handleDraftKeydown}
        onblur={handleDraftBlur}
      />
    </section>
  {/if}
</main>

<style>
  :global(:root),
  :global([data-theme="light"]) {
    --bg: #f6f7fb;
    --surface: #ffffff;
    --border: #eceef3;
    --text: #1e1f26;
    --text-muted: #6b7280;
    --text-faint: #9aa0ac;
    --shadow: rgba(16, 24, 40, 0.04);
    --input-border: #dde1e8;
    --hover-bg: #f2f3f7;
    --danger-hover: #fee2e2;
  }

  :global([data-theme="dark"]) {
    --bg: #14151a;
    --surface: #1c1e26;
    --border: #2a2d38;
    --text: #e8e9ed;
    --text-muted: #9297a6;
    --text-faint: #6b7280;
    --shadow: rgba(0, 0, 0, 0.3);
    --input-border: #363a48;
    --hover-bg: #262933;
    --danger-hover: #4a1f22;
  }

  :global(body) {
    margin: 0;
    background: var(--bg);
    color: var(--text);
    font-family:
      "Inter",
      system-ui,
      -apple-system,
      sans-serif;
    transition:
      background 0.15s ease,
      color 0.15s ease;
  }

  main {
    max-width: 880px;
    margin: 0 auto;
    padding: 2rem 1.25rem 4rem;
  }

  /* ---------- Header ---------- */
  .header {
    display: flex;
    flex-direction: column;
    gap: 1rem;
    margin-bottom: 1.5rem;
  }

  .title-and-menu-container {
    display: flex;
    justify-content: space-between;
    align-items: center;
    margin-bottom: 5%;
  }

  .subtitle {
    margin: 0.15rem 0 0;
    color: var(--text-muted);
    font-size: 0.9rem;
  }

  .stats {
    display: flex;
    flex-wrap: wrap;
    gap: 0.6rem;
  }

  .stat {
    --accent: #4f46e5;
    background: var(--surface);
    border: 1px solid var(--border);
    border-radius: 12px;
    padding: 0.6rem 0.9rem;
    min-width: 78px;
    box-shadow: 0 1px 2px rgba(16, 24, 40, 0.04);
    display: flex;
    flex-direction: column;
    align-items: center;
    border-top: 2px solid var(--accent);
  }

  .stat-total {
    --accent: #41a6f8;
    font-weight: 600;
  }

  .stat-muted {
    --accent: #cbd0da;
  }

  .stat-value {
    font-size: 1.15rem;
    font-weight: 700;
    color: var(--text);
  }

  .stat-label {
    font-size: 0.7rem;
    text-transform: uppercase;
    letter-spacing: 0.04em;
    color: #8a8f9c;
    margin-top: 0.1rem;
  }

  .theme-toggle {
    background: var(--surface);
    border: 1px solid var(--border);
    border-radius: 10px;
    padding: 0.4rem 0.6rem;
    cursor: pointer;
    font-size: 1rem;
    align-self: flex-start;
  }
  .theme-toggle:hover {
    background: var(--hover-bg);
  }

  /* ---------- Toolbar ---------- */
  .toolbar {
    margin-bottom: 1rem;
  }

  .filters {
    display: flex;
    flex-wrap: wrap;
    gap: 0.6rem;
    align-items: center;
  }

  select {
    font-family: inherit;
    font-size: 0.85rem;
    padding: 0.4rem 0.6rem;
    border-radius: 8px;
    border: 1px solid var(--input-border);
    background: var(--surface);
    color: var(--text);
  }

  .toggle {
    display: flex;
    align-items: center;
    gap: 0.35rem;
    font-size: 0.85rem;
    color: var(--text);
    cursor: pointer;
    user-select: none;
  }

  /* ---------- Task list ---------- */
  .list {
    display: flex;
    flex-direction: column;
    gap: 0.55rem;
    margin-bottom: 1.5rem;
  }

  .empty {
    text-align: center;
    padding: 2.5rem 0;
    font-size: 0.9rem;
    color: var(--text-faint);
    border: 1px dashed var(--input-border);
    border-radius: 12px;
  }

  .task {
    background: var(--surface);
    border: 1px solid var(--border);
    border-radius: 12px;
    box-shadow: 0 1px 2px var(--shadow);
    transition: opacity 0.15s ease;
  }

  .task.hidden-task {
    opacity: 0.55;
  }

  .task.deleted-task {
    opacity: 0.6;
    border-style: dashed;
  }

  .task-row {
    display: flex;
    align-items: flex-start;
    gap: 0.6rem;
    padding: 0.65rem 0.8rem;
  }

  .expand-btn {
    background: none;
    border: none;
    cursor: pointer;
    font-size: 0.8rem;
    color: #9aa0ac;
    width: 1.2rem;
  }

  .task-content {
    flex: 1;
    font-size: 0.92rem;
    font-weight: 500;
    white-space: normal;
    overflow-wrap: break-word;
    text-align: left;
    background: none;
    border: none;
    padding: 0.15rem 0.3rem;
    margin: -0.15rem -0.3rem; /* keeps text aligned while giving click padding */
    border-radius: 6px;
    cursor: pointer;
    color: var(--text);
    line-height: 1.4;
  }

  .task-content:hover:not(:disabled) {
    background: var(--hover-bg);
  }

  .task-content:disabled {
    cursor: default;
    color: var(--text);
  }

  .task-title-input {
    flex: 1;
    font-family: inherit;
    font-size: 0.92rem;
    font-weight: 500;
    padding: 0.15rem 0.3rem;
    margin: -0.15rem -0.3rem;
    border: 1px solid var(--input-border);
    border-radius: 6px;
    background: var(--surface);
    color: var(--text);
    outline: none;
  }

  .task-title-input:focus {
    border-color: #6366f1;
  }

  .pill {
    --accent: #6366f1;
    font-size: 0.72rem;
    font-weight: 600;
    padding: 0.25rem 0.55rem;
    border-radius: 999px;
    border: 1px solid var(--accent);
    color: var(--accent);
    background: color-mix(in srgb, var(--accent) 10%, white);
    cursor: pointer;
  }

  .actions {
    display: flex;
    gap: 0.3rem;
  }

  .icon-btn {
    background: none;
    border: none;
    cursor: pointer;
    color: var(--text);
    font-size: 0.9rem;
    padding: 0.2rem 0.35rem;
    border-radius: 6px;
    line-height: 1;
  }

  .icon-btn:hover {
    background: var(--hover-bg);
  }

  .icon-btn.danger:hover {
    background: var(--danger-hover);
  }

  .task-detail {
    padding: 0 0.8rem 0.8rem 2.4rem;
    display: flex;
    flex-direction: column;
    gap: 0.5rem;
  }

  .task-detail textarea {
    font-family: inherit;
    font-size: 0.85rem;
    resize: vertical;
    min-height: 60px;
    border-radius: 8px;
    padding: 0.5rem;
    border: 1px solid var(--input-border);
    background: var(--surface);
    color: var(--text);
  }

  .meta {
    display: flex;
    gap: 1rem;
    font-size: 0.72rem;
    color: #9aa0ac;
  }

  .error-banner {
    display: flex;
    justify-content: space-between;
    align-items: center;
    background: #fee2e2;
    color: #991b1b;
    padding: 0.6rem 0.9rem;
    border-radius: 8px;
    font-size: 0.85rem;
  }
  .error-banner button {
    background: none;
    border: none;
    cursor: pointer;
    color: inherit;
    font-weight: 700;
  }
  .task.pending {
    opacity: 0.7;
    pointer-events: none;
  }

  /* ---------- Quick add ---------- */
  .quick-add input {
    width: 100%;
    box-sizing: border-box;
    font-family: inherit;
    font-size: 0.92rem;
    padding: 0.75rem 1rem;
    border-radius: 12px;
    border: 1.5px dashed var(--input-border);
    background: var(--surface);
    transition: border-color 0.15s ease;
    color: var(--text);
  }

  .quick-add input:focus {
    outline: none;
    border-color: #6366f1;
    border-style: solid;
  }
</style>
