<template>
  <main class="activity-page mx-auto w-full max-w-7xl p-4 md:p-6">
    <header class="mb-5 flex flex-wrap items-end justify-between gap-3">
      <div>
        <h1 class="text-2xl font-semibold">{{ $t('activity.title') }}</h1>
        <p class="mt-1 text-sm text-base-content/70">{{ $t('activity.description') }}</p>
      </div>
      <div class="flex items-center gap-2 text-sm" aria-live="polite">
        <span :class="['activity-dot', { 'activity-dot--on': activeApps.length }]" />
        {{ activeApps.length ? $t('activity.running', { count: activeApps.length }) : $t('activity.idle') }}
      </div>
    </header>

    <nav class="mb-4 flex flex-wrap items-center gap-2" :aria-label="$t('activity.filters')">
      <button v-for="tab in tabs" :key="tab.id" type="button"
        class="btn btn-sm" :class="filter === tab.id ? 'btn-primary' : 'btn-ghost'"
        :aria-pressed="filter === tab.id" @click="filter = tab.id">
        {{ $t(tab.label) }}<span v-if="tab.id === 'live'" class="ml-1 opacity-75">{{ activeApps.length }}</span>
      </button>
      <label class="input input-bordered input-sm ml-auto flex min-w-48 items-center gap-2">
        <span class="sr-only">{{ $t('activity.search') }}</span>
        <input v-model="query" type="search" :placeholder="$t('activity.search')" />
      </label>
      <button type="button" class="btn btn-ghost btn-sm" :aria-label="$t('activity.refresh')"
        :title="$t('activity.refresh')" @click="refreshAll">
        <svg viewBox="0 0 24 24" class="h-4 w-4" fill="none" stroke="currentColor" stroke-width="2" aria-hidden="true"><path d="M20 11a8 8 0 0 0-14.9-3M4 4v4h4M4 13a8 8 0 0 0 14.9 3M20 20v-4h-4"/></svg>
      </button>
    </nav>

    <section class="activity-shell">
      <div class="activity-list" :aria-label="$t('activity.installations')">
        <div v-if="visibleItems.length === 0" class="activity-empty">
          {{ query ? $t('activity.no_matches') : (filter === 'live' ? $t('activity.no_live') : $t('activity.no_history')) }}
        </div>
        <button v-for="item in visibleItems" :key="itemKey(item)" type="button"
          class="activity-row" :class="{ 'activity-row--selected': isSelected(item) }"
          :aria-current="isSelected(item) ? 'true' : undefined" @click="selectItem(item)">
          <span :class="['activity-state', isActive(item) ? 'activity-state--live' : stateClass(item)]" aria-hidden="true" />
          <span class="min-w-0 flex-1">
            <span class="block truncate font-medium">{{ appName(item) || $t('activity.unknown_app') }}</span>
            <span class="mt-1 block truncate text-xs text-base-content/65">
              {{ deviceLabel(item) || $t('activity.unknown_device') }}<template v-if="item.version"> · {{ item.version }}</template>
            </span>
          </span>
          <span class="shrink-0 text-right text-xs text-base-content/65">
            {{ isActive(item) ? $t('activity.installing') : formatDate(item) }}
            <span v-if="!isActive(item)" class="mt-1 block">{{ $t(statusLabel(item)) }}</span>
          </span>
        </button>
        <button v-if="filter === 'all' && history.length < historyTotal" type="button" class="btn btn-ghost btn-sm m-3"
          :disabled="loadingHistory" @click="loadMoreHistory">
          {{ $t(loadingHistory ? 'activity.loading' : 'activity.load_more') }}
        </button>
      </div>

      <section class="activity-detail" :aria-label="$t('activity.selected_log')">
        <div v-if="!selected" class="activity-empty activity-empty--detail">
          <p class="font-medium">{{ $t('activity.choose_log') }}</p>
          <p class="mt-1 text-sm text-base-content/65">{{ $t('activity.choose_log_hint') }}</p>
        </div>
        <template v-else>
          <header class="activity-log-header">
            <div class="min-w-0">
              <h2 class="truncate text-base font-semibold">{{ appName(selected) || $t('activity.unknown_app') }}</h2>
              <p class="mt-1 truncate text-xs text-base-content/65">{{ deviceLabel(selected) || $t('activity.unknown_device') }} · {{ isActive(selected) ? $t('activity.installing') : formatDate(selected) }}</p>
            </div>
            <label class="flex items-center gap-2 text-xs">
              <input v-model="followOutput" type="checkbox" class="checkbox checkbox-xs" />
              {{ $t('activity.follow') }}
            </label>
          </header>
          <pre ref="logPane" class="activity-output">{{ output || (loadingLog ? $t('activity.loading') : (!selected.ID && !selected.run_id ? $t('activity.new_install_log') : $t('activity.no_log'))) }}</pre>
        </template>
      </section>
    </section>
  </main>
</template>

<script setup>
import { computed, onMounted, onUnmounted, ref, watch, nextTick } from 'vue';
import { useRoute } from 'vue-router';
import api from '@/api/api';
const route = useRoute();

const tabs = [
  { id: 'live', label: 'activity.live' },
  { id: 'recent', label: 'activity.recent' },
  { id: 'all', label: 'activity.all' },
];
const filter = ref('live');
if (route.query.app) filter.value = 'all';
const query = ref('');
const apps = ref([]);
const activeApps = ref([]);
const history = ref([]);
const historyTotal = ref(0);
const loadingHistory = ref(false);
const selected = ref(null);
const output = ref('');
const loadingLog = ref(false);
const followOutput = ref(true);
const logPane = ref(null);
let refreshTimer = null;
// The ?app= link picks its row once; later refreshes keep the user's choice.
let initialSelectionDone = false;
let requestSequence = 0;

const visibleItems = computed(() => {
  const active = activeApps.value;
  const done = history.value;
  let rows = filter.value === 'live' ? active : filter.value === 'recent' ? [...active, ...done.slice(0, 10)] : [...active, ...done];
  const text = query.value.trim().toLowerCase();
  if (text) rows = rows.filter((item) => `${appName(item)} ${deviceLabel(item)} ${item.version || ''}`.toLowerCase().includes(text));
  return rows;
});

const appID = (item) => Number(item.app_id ?? item.ID ?? 0);
const deviceLabel = (item) => item.device_name || item.device || '';
const appName = (item) => item.custom_name || item.app_name || item.ipa_name || '';
const itemKey = (item) => item.run_id ? `run:${item.run_id}` : `active:${item.ID || 0}:${item.udid || ''}:${item.ipa_name || ''}`;
const isSelected = (item) => selected.value && itemKey(selected.value) === itemKey(item);
const isActive = (item) => !item.run_id && activeApps.value.some((running) => running.ID === item.ID);
const stateClass = (item) => item.status === 'success' || item.refreshed_result ? 'activity-state--success' : item.status === 'failed' || item.refreshed_error ? 'activity-state--failed' : 'activity-state--quiet';
const statusLabel = (item) => item.status === 'success' || item.refreshed_result ? 'activity.success' : item.status === 'failed' || item.refreshed_error ? 'activity.failed' : item.status === 'cancelled' ? 'activity.cancelled' : 'activity.unknown_status';
const formatDate = (item) => {
  const value = item.finished_at || item.refreshed_date || item.installed_date || item.UpdatedAt;
  if (!value) return '';
  const date = new Date(value);
  return Number.isNaN(date.getTime()) ? '' : date.toLocaleString();
};

async function refreshAll() {
  const selectedWasActive = selected.value && isActive(selected.value);
  try {
    const [appResponse, activeResponse, historyResponse] = await Promise.all([api.getAppList(), api.getInstallingApps(), api.getActivityLogs({ offset: 0, limit: 100 })]);
    apps.value = appResponse.data || [];
    activeApps.value = activeResponse.data || [];
    const firstPage = historyResponse.data?.entries || [];
    const loaded = new Map([...history.value, ...firstPage].map((item) => [item.run_id, item]));
    history.value = [...loaded.values()].sort((a, b) => new Date(b.finished_at) - new Date(a.finished_at));
    historyTotal.value = historyResponse.data?.total || 0;
    if (!initialSelectionDone) {
      initialSelectionDone = true;
      const id = Number(route.query.app);
      const initial = id && (activeApps.value.find((item) => item.ID === id) || history.value.find((item) => appID(item) === id) || apps.value.find((item) => item.ID === id));
      if (initial && !selected.value) selectItem(initial);
    }
    // A running log is re-read on each refresh; skip a tick while the last
    // read is still in flight so a slow link still gets to show output.
    if (selected.value && isActive(selected.value)) {
      if (!loadingLog.value) await loadSelectedLog();
    } else if (selectedWasActive) {
      const completed = history.value.find((item) => appID(selected.value) > 0 && appID(item) === appID(selected.value))
        || history.value.find((item) => appName(item) === appName(selected.value) && item.device === deviceLabel(selected.value));
      if (completed) selected.value = completed;
      await loadSelectedLog();
    } else if (selected.value && !selected.value.run_id && !apps.value.some((item) => item.ID === selected.value.ID)) selected.value = null;
  } catch (error) {
    // A failed refresh keeps the last known list visible; the manual refresh
    // button or next polling interval retries without clearing the log pane.
    console.error('Unable to refresh install activity', error);
  }
}

async function loadMoreHistory() {
  if (loadingHistory.value || history.value.length >= historyTotal.value) return;
  loadingHistory.value = true;
  try {
    const response = await api.getActivityLogs({ offset: history.value.length, limit: 100 });
    const page = response.data?.entries || [];
    const loaded = new Map([...history.value, ...page].map((item) => [item.run_id, item]));
    history.value = [...loaded.values()].sort((a, b) => new Date(b.finished_at) - new Date(a.finished_at));
    historyTotal.value = response.data?.total || historyTotal.value;
  } catch (error) {
    console.error('Unable to load older install activity', error);
  } finally {
    loadingHistory.value = false;
  }
}

function selectItem(item) {
  selected.value = item;
  output.value = '';
  loadSelectedLog();
}

async function loadSelectedLog() {
  const item = selected.value;
  if (!item?.run_id && !item?.ID) {
    requestSequence++;
    output.value = '';
    loadingLog.value = false;
    return;
  }
  const sequence = ++requestSequence;
  loadingLog.value = true;
  try {
    const url = item.run_id ? `/api/activity/logs/${encodeURIComponent(item.run_id)}` : `/apps/${item.ID}/log`;
    const response = await fetch(url, { cache: 'no-store' });
    const text = response.ok ? await response.text() : '';
    if (sequence !== requestSequence) return;
    output.value = text;
    await nextTick();
    const pane = logPane.value;
    if (pane && followOutput.value) pane.scrollTop = pane.scrollHeight;
  } catch (error) {
    if (sequence === requestSequence) output.value = '';
  } finally {
    if (sequence === requestSequence) loadingLog.value = false;
  }
}

watch(filter, () => {
  if (selected.value && !visibleItems.value.some(isSelected)) selected.value = null;
});

onMounted(() => {
  refreshAll();
  refreshTimer = setInterval(refreshAll, 3000);
});
onUnmounted(() => {
  clearInterval(refreshTimer);
});
</script>

<style scoped>
.activity-shell {
  display: grid;
  grid-template-columns: minmax(16rem, 0.8fr) minmax(0, 1.5fr);
  min-height: 30rem;
  overflow: hidden;
  border: 1px solid var(--atv-border);
  border-radius: var(--atv-radius-box);
  background: var(--atv-surface);
}
.activity-list { max-height: 40rem; overflow-y: auto; border-right: 1px solid var(--atv-border); }
.activity-row { display: flex; width: 100%; align-items: center; gap: .75rem; border-bottom: 1px solid var(--atv-border); padding: .9rem 1rem; text-align: left; }
.activity-row:hover, .activity-row--selected { background: var(--atv-surface-hover); }
.activity-row:focus-visible, .activity-page button:focus-visible, .activity-page input:focus-visible { outline: 2px solid var(--atv-accent); outline-offset: 2px; }
.activity-state, .activity-dot { display: inline-block; width: .55rem; height: .55rem; flex: 0 0 auto; border-radius: 999px; background: var(--atv-muted); }
.activity-dot--on, .activity-state--live { background: #1b9a72; box-shadow: 0 0 0 3px rgba(27, 154, 114, .13); }
.activity-state--success { background: #1b9a72; }
.activity-state--failed { background: var(--atv-danger); }
.activity-state--quiet { opacity: .45; }
.activity-detail { display: flex; min-width: 0; flex-direction: column; }
.activity-log-header { display: flex; min-height: 4.5rem; align-items: center; justify-content: space-between; gap: 1rem; border-bottom: 1px solid var(--atv-border); padding: .85rem 1rem; }
.activity-output { flex: 1; min-height: 24rem; max-height: 40rem; overflow: auto; background: var(--atv-surface-alt); padding: 1rem; color: var(--atv-ink); font-family: ui-monospace, SFMono-Regular, Menlo, Consolas, monospace; font-size: .78rem; line-height: 1.55; white-space: pre-wrap; overflow-wrap: anywhere; }
.activity-empty { padding: 2rem 1rem; color: var(--atv-muted); text-align: center; }
.activity-empty--detail { display: grid; flex: 1; place-content: center; }
@media (max-width: 760px) {
  .activity-shell { grid-template-columns: 1fr; }
  .activity-list { max-height: 17rem; border-right: 0; border-bottom: 1px solid var(--atv-border); }
  .activity-output { min-height: 18rem; max-height: 55vh; }
}
@media (prefers-reduced-motion: reduce) { .activity-page * { scroll-behavior: auto !important; } }
</style>
