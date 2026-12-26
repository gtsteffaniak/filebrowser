<template>
  <div ref="treeEl" class="file-tree file-tree-root">
    <!-- Loading root -->
    <div v-if="loading" class="tree-loading">
      <LoadingSpinner size="small" mode="placeholder" />
    </div>
    <!-- Error state -->
    <div v-if="error" class="tree-error">
      <i class="material-symbols">error</i>
      <span>{{ t("prompts.error") }}</span>
    </div>
    <div v-if="rootNodes.length" ref="listEl" class="tree-list">
      <div data-virtual-group="rows" :style="virtual.group('rows').style">
        <div
          v-for="row in virtual.group('rows').items"
          :key="row.key"
          class="tree-row"
          :class="{ 'tree-placeholder': row.kind !== 'node' }"
          :data-index="row.index"
        >
          <!-- Guide line per level of depth -->
          <span v-for="level in row.depth" :key="level" class="tree-guide"></span>
          <a
            v-if="row.kind === 'node'"
            :href="getNodeUrl(row.node)"
            class="tree-node"
            :class="{
              'current-item': isCurrentItem(row.node),
              'drag-over': row.node.dragOver,
              'context-item': isSelected(row.node),
              'hidden-file': row.node.isHidden,
            }"
            @click="onNodeClick($event, row.node)"
            @contextmenu.prevent="handleContextMenu($event, row.node)"
            @dragover.prevent="handleDragOver($event, row.node)"
            @dragleave.prevent="handleDragLeave($event, row.node)"
            @drop.prevent="handleDrop($event, row.node)"
          >
            <!-- Expand/collapse arrow for folders-->
            <span
              v-if="row.node.isDir"
              class="expand-icon"
              @click.stop.prevent="toggleExpand(row.node, true)"
            >
              <i class="material-symbols" :class="{ rotated: row.node.expanded }">
                chevron_right
              </i>
            </span>
            <span v-else class="expand-icon-placeholder"></span>
            <Icon
              :mimetype="row.node.isDir ? 'directory' : (row.node.type ?? '')"
              :filename="row.node.name"
              :isShared="row.node.isShared"
              class="node-icon"
            />
            <i v-if="row.node.pinned" class="material-symbols pinned-indicator">push_pin</i>
            <span class="node-name" :title="row.node.name">
              {{ row.node.name }}
            </span>
          </a>
          <div v-else-if="row.kind === 'empty'" class="tree-empty-folder">
            <i class="material-symbols-outlined">sentiment_dissatisfied</i>
            <span>{{ t('files.lonely') }}</span>
          </div>
          <div v-else-if="row.kind === 'loading'" class="tree-loading">
            <LoadingSpinner size="small" mode="placeholder" />
          </div>
          <div v-else class="tree-error small">
            {{ row.node.childrenError }}
          </div>
        </div>
      </div>
    </div>
    <!-- Empty state -->
    <div v-if="rootNodes.length === 0 && !loading && !error" class="tree-empty">
      <i class="material-symbols-outlined">sentiment_dissatisfied</i>
      {{ t('files.lonely') }}
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, useTemplateRef, watch } from 'vue';
import { resourcesApi } from "@/api/index.js";
import Icon from '@/components/files/Icon.vue';
import LoadingSpinner from '@/components/LoadingSpinner.vue';
import i18n from '@/i18n/index.ts';
import { state, getters, mutations } from "@/store/index.ts";
import { eventBus } from "@/store/eventBus.ts";
import type { FileListItem } from '@/store/types.ts';
import { buildItemUrl, goToItem, joinPath } from "@/utils/url.js";
import { goToItemNotificationButton } from "@/utils/notificationActions.js";
import { notify } from "@/notify/index.ts";
import { notifyMoveCopyFailure, notifyMoveCopyResult } from "@/utils/appNotifications.js";
import { getObjectProperty } from '@/utils/object.js';
import { sortedItems } from '@/utils/sort.ts';
import { findScrollParents, useListingVirtualization } from '@/composables/useListingVirtualization.ts';

export interface TreeNode extends FileListItem {
  isDir: boolean;
  expanded: boolean;
  loading: boolean;
  children: TreeNode[] | null;
  childrenError: string | null;
  dragOver: boolean;
  isHidden?: boolean;
}

interface TreeRow {
  index: number;
  key: string;
  kind: 'node' | 'empty' | 'loading' | 'error';
  depth: number;
  node: TreeNode;
}

interface TreeScope {
  source: string | null;
  hash: string | null;
  rootPath: string;
}

interface MoveItem {
  from: string;
  fromSource?: string;
  to: string;
  toSource?: string;
  name: string;
  isDir?: boolean;
}

interface SelectionCandidate {
  source?: string;
  path?: string;
  isDir?: boolean;
  heldSelected?: boolean;
}

interface PromptProps {
  items?: unknown;
  item?: SelectionCandidate;
  sourceName?: string;
  path?: string;
  targetPath?: string;
  targetSource?: string;
}

const props = withDefaults(
  defineProps<{
    // Will be ignored if we are in a share
    currentSource?: string | null;
    currentPath?: string;
    // Root path to start from
    rootPath?: string;
  }>(),
  {
    currentSource: null,
    currentPath: '/',
    rootPath: '/',
  }
);

const t = i18n.global.t.bind(i18n.global);

const treeEl = useTemplateRef<HTMLElement>("treeEl");
const listEl = useTemplateRef<HTMLElement>("listEl");
const rootNodes = ref<TreeNode[]>([]);
const loading = ref(false);
const error = ref<string | null>(null);
const expanding = ref(false);
const isRefreshing = ref(false);
let refreshQueued = false;
let unwatchReload: (() => void) | null = null;
const expandTimeouts = new Map<TreeNode, ReturnType<typeof setTimeout>>(); // For auto-expand when dragging a item to a folder
const dragOverPaths = new Set<string>();
const pendingExpandPath = ref<string | null>(null);
const rootLoaded = ref(false);

const treeSource = computed(() => props.currentSource || state.sources.current || null);
const shareHash = computed(() => getters.shareHash() || null);
const isShare = computed(() => !!shareHash.value);
const canModify = computed(() => getters.sourcePermissions().modify);
const showFiles = computed(() => !state.user?.hideFilesInTree); // Defaults to true
const normalizedCurrentPath = computed(() => normalizePath(props.currentPath));
const rows = computed<TreeRow[]>(() => {
  const result: TreeRow[] = [];
  const add = (kind: TreeRow['kind'], depth: number, node: TreeNode, key: string) => {
    result.push({ index: result.length, key, kind, depth, node });
  };
  const walk = (nodes: TreeNode[], depth: number) => {
    for (const node of nodes) {
      add('node', depth, node, node.path);
      if (!node.expanded) continue;
      if (node.children && node.children.length > 0) {
        walk(node.children, depth + 1);
      } else if (node.childrenError) {
        add('error', depth, node, `${node.path}\u0000error`);
      } else if (node.children) {
        add('empty', depth, node, `${node.path}\u0000empty`);
      } else if (node.loading) {
        add('loading', depth, node, `${node.path}\u0000loading`);
      }
    }
  };
  walk(rootNodes.value, 0);
  return result;
});

const virtual = useListingVirtualization<TreeRow>({
  container: listEl,
  groups: () => [{ key: 'rows', items: rows.value }],
  columnsHint: () => 1,
  scroller: (el) => findScrollParents(el),
  itemClass: 'tree-row',
  trackViewMode: false,
});

let rootRequest = 0; // a slow answer for an old source must not replace the nodes of the current one
let rootReloadPending = false;

async function loadRoot() {
  if (expanding.value) {
    rootReloadPending = true;
    loading.value = true;
    return;
  }
  const request = ++rootRequest;
  error.value = null;
  rootLoaded.value = false;
  if (!treeSource.value && !shareHash.value) {
    rootNodes.value = [];
    loading.value = false;
    return;
  }
  loading.value = true;
  const scope = captureScope();
  try {
    const items = await fetchItems(props.rootPath, scope);
    if (request !== rootRequest) return;
    rootNodes.value = items.map(item => createNode(item));
    rootLoaded.value = true;
  } catch (err) {
    if (request !== rootRequest) return;
    console.error('Failed to load tree root:', err);
    error.value = (err as Error).message || 'Failed to load';
    rootNodes.value = [];
  } finally {
    if (request === rootRequest) loading.value = false;
  }
}

function captureScope(): TreeScope {
  return { source: treeSource.value, hash: shareHash.value, rootPath: props.rootPath };
}

function isCurrentScope(scope: TreeScope) {
  return scope.source === treeSource.value && scope.hash === shareHash.value && scope.rootPath === props.rootPath;
}

async function fetchItems(path: string, scope: TreeScope = captureScope()): Promise<FileListItem[]> {
  let items: FileListItem[];
  if (scope.hash) {
    const res = await resourcesApi.fetchFilesPublic(path, scope.hash, '', false, false, true);
    items = res.items || [];
  } else {
    const res = await resourcesApi.fetchFiles(scope.source, path, false, false, true);
    items = res.items || [];
  }
  // Filter out files if showFiles is false
  if (!showFiles.value) {
    items = items.filter(item => item.type === 'directory');
  }
  const dirs = items.filter(item => item.type === 'directory');
  const files = items.filter(item => item.type !== 'directory');
  return [...sortedItems(dirs, 'name', true), ...sortedItems(files, 'name', true)];
}

function createNode(item: FileListItem): TreeNode {
  return {
    source: treeSource.value || undefined,
    type: item.type,
    isDir: item.type === 'directory',
    expanded: false,
    loading: false,
    children: null,
    childrenError: null,
    isShared: item.isShared,
    dragOver: false, // For drag highlight
    isHidden: item.hidden,
    ...item
  };
}

async function toggleExpand(node: TreeNode, skipNavigate = false) {
  if (!node.isDir) return;

  if (node.expanded) {
    node.expanded = false;
    return;
  }

  // Immediately expand and show loading state
  node.expanded = true;

  // Load children if not loaded
  if (!node.children) {
    node.loading = true;
    node.childrenError = null;
    try {
      const items = await fetchItems(node.path);
      node.children = items.map(item => createNode(item));
    } catch (err) {
      console.error('Failed to load children for', node.path, err);
      node.children = [];
      node.childrenError = (err as Error).message || 'Failed to load';
    } finally {
      node.loading = false;
    }
  }

  if (!skipNavigate && node.path !== props.currentPath) {
    navigateTo(node);
  }
}

async function tryExpandNodes() {
  if (expanding.value || !rootLoaded.value || !pendingExpandPath.value) return;
  const target = pendingExpandPath.value;
  await expandToPath(target);
  if (pendingExpandPath.value === target) {
    pendingExpandPath.value = null;
  } else {
    void tryExpandNodes();
  }
}

function getNodeUrl(node: TreeNode) {
  const source = node.source || treeSource.value;
  return buildItemUrl(source, node.path, true);
}

function onNodeClick(event: MouseEvent, node: TreeNode) {
  if (event.button !== 0) {
    return;
  }
  if (event.ctrlKey || event.metaKey || event.shiftKey || event.altKey) {
    return;
  }
  event.preventDefault();
  handleNodeClick(node);
}

function handleNodeClick(node: TreeNode) {
  // don't navigate to current item if we're already viewing it
  if (isCurrentItem(node)) {
    if (node.isDir) {
      void toggleExpand(node, false); // If the item is a folder, just expand/collapse instead of navigate again
    }
    return;
  }
  navigateTo(node);
}

function handleContextMenu(event: MouseEvent, node: TreeNode) {
  event.preventDefault();
  event.stopPropagation();

  // Build an array with the single node (we don't support multi-select in tree yet, maybe later! But I'm not sure tbh)
  const items = [node];
  mutations.showPrompt({
    name: 'ContextMenu',
    props: {
      posX: event.clientX,
      posY: event.clientY,
      items: items, // Pass to context menu
    },
  });
}

function navigateTo(node: TreeNode) {
  mutations.setNavigationTransitioning(true);
  if (isShare.value) {
    goToItem(shareHash.value, node.path, {}, false, true);
  } else {
    goToItem(treeSource.value, node.path, {});
  }
}

function normalizePath(p?: string | null) {
  if (!p || p === '/') return '/';
  return p.replace(/\/+$/, '');
}

const normalizedNodePaths = new WeakMap<TreeNode, string>();

function normalizedNodePath(node: TreeNode) {
  let normalized = normalizedNodePaths.get(node);
  if (normalized === undefined) {
    normalized = normalizePath(node.path);
    normalizedNodePaths.set(node, normalized);
  }
  return normalized;
}

function isCurrentItem(node: TreeNode) {
  if (!isShare.value && node.source !== treeSource.value) return false;
  return normalizedNodePath(node) === normalizedCurrentPath.value;
}

async function expandToPath(targetPath: string) {
  if (!targetPath || targetPath === '/' || expanding.value) return;
  expanding.value = true;
  try {
    if (!rootNodes.value.length) {
      await loadRoot();
    }
    const pathParts = targetPath.split('/').filter(p => p);
    if (pathParts.length === 0) return;

    let currentLevel = rootNodes.value;

    for (const part of pathParts) {
      const node = currentLevel.find(n => n.name === part && n.isDir);
      if (!node) break;

      if (!node.expanded) {
        await toggleExpand(node, true);
      }
      currentLevel = node.children || [];
    }

    await nextTick();
    scrollToCurrent();
  } catch (err) {
    console.error('Error expanding path:', err);
  } finally {
    expanding.value = false;
    if (rootReloadPending) {
      rootReloadPending = false;
      void loadRoot().then(() => {
        pendingExpandPath.value = props.currentPath;
        return tryExpandNodes();
      });
    }
  }
}

function scrollToTop() {
  let el: HTMLElement | null = treeEl.value?.parentElement ?? null;
  while (el) {
    if (el.scrollTop > 0 && /(auto|scroll)/.test(getComputedStyle(el).overflowY)) {
      el.scrollTo({ top: 0, behavior: 'smooth' });
      return;
    }
    el = el.parentElement;
  }
}

function scrollToCurrent() {
  // The row may not be rendered, so it is found in the data
  const index = rows.value.findIndex((row) => row.kind === 'node' && isCurrentItem(row.node));
  if (index === -1) return;
  virtual.scrollToIndex(index, { block: 'center', behavior: 'smooth' });
}

async function refresh() {
  if (isRefreshing.value) {
    refreshQueued = true;
    return;
  }
  if (!treeSource.value && !shareHash.value) return;
  isRefreshing.value = true;
  for (const timeout of expandTimeouts.values()) {
    clearTimeout(timeout);
  }
  expandTimeouts.clear();
  const scope = captureScope();
  try {
    const nodes = await syncNodes(rootNodes.value, props.rootPath, scope);
    if (!isCurrentScope(scope)) return;
    if (!sameNodeList(rootNodes.value, nodes)) {
      rootNodes.value = nodes;
    }
    error.value = null;
    rootLoaded.value = true;
    void tryExpandNodes();
  } catch (err) {
    console.error('Failed to refresh tree:', err);
  } finally {
    isRefreshing.value = false;
    if (refreshQueued) {
      refreshQueued = false;
      void refresh();
    }
  }
}

async function syncNodes(existing: TreeNode[], path: string, scope: TreeScope): Promise<TreeNode[]> {
  const items = await fetchItems(path, scope);
  if (!isCurrentScope(scope)) return existing;
  const known = new Map(existing.map((node) => [node.path, node]));
  const merged = items.map((item) => {
    const currentNode = known.get(item.path);
    if (!currentNode) return createNode(item);
    if (
      (Object.keys(item) as (keyof FileListItem)[]).every((key) => currentNode[key] === item[key]) &&
      currentNode.isHidden === item.hidden &&
      !!currentNode.pinned === !!item.pinned &&
      !!currentNode.isShared === !!item.isShared
    ) {
      return currentNode;
    }
    const wasDir = currentNode.isDir;
    const node: TreeNode = {
      ...createNode(item),
      expanded: currentNode.expanded,
      loading: currentNode.loading,
      children: currentNode.children,
      childrenError: currentNode.childrenError,
      dragOver: currentNode.dragOver,
    };
    if (wasDir !== node.isDir) {
      node.expanded = false;
      node.loading = false;
      node.children = null;
      node.childrenError = null;
    }
    return node;
  });
  for (const node of merged) {
    if (node.isDir && !node.expanded && !node.loading && node.children) {
      node.children = null;
      node.childrenError = null;
    }
  }
  await Promise.all(
    merged
      .filter((node) => node.isDir && node.expanded && node.children)
      .map(async (node) => {
        try {
          const previousChildren = node.children as TreeNode[];
          const children = await syncNodes(previousChildren, node.path, scope);
          if (!isCurrentScope(scope)) return;
          if (!sameNodeList(previousChildren, children)) {
            node.children = children;
          }
          node.childrenError = null;
        } catch (err) {
          console.error('Failed to refresh children for', node.path, err);
        }
      })
  );
  if (!isCurrentScope(scope)) return existing;
  return merged;
}

function sameNodeList(a: TreeNode[], b: TreeNode[]) {
  return a.length === b.length && a.every((node, i) => node === b[i]);
}

function handleDragOver(event: DragEvent, node: TreeNode) {
  if (!node.isDir || !canModify.value) return;

  const isInternal = Array.from(event.dataTransfer?.types ?? []).includes(
    'application/x-filebrowser-internal-drag'
  );
  if (!isInternal) return;

  event.preventDefault();
  node.dragOver = true;
  dragOverPaths.add(node.path);

  // Auto-expand if collapsed and not loading
  if (!node.expanded && !node.loading && !expandTimeouts.has(node)) {
    const timeout = setTimeout(() => {
      void toggleExpand(node, true); // expand without navigating
      expandTimeouts.delete(node);
    }, 800); // 800ms delay (we need to hover that time to auto expand when dragging a item)
    expandTimeouts.set(node, timeout);
  }
}

function findNodeByPath(path: string): TreeNode | null {
  let level: TreeNode[] | null = rootNodes.value;
  while (level) {
    const exact = level.find((n) => n.path === path);
    if (exact) return exact;
    const parent: TreeNode | undefined = level.find(
      (n) => n.isDir && path.startsWith(`${normalizedNodePath(n)}/`)
    );
    level = parent?.children ?? null;
  }
  return null;
}

function clearAllDragStates() {
  for (const path of dragOverPaths) {
    const node = findNodeByPath(path);
    if (node) node.dragOver = false;
  }
  dragOverPaths.clear();

  // Clear all pending expand timeouts
  for (const timeout of expandTimeouts.values()) {
    clearTimeout(timeout);
  }
  expandTimeouts.clear();
}

function handleDragLeave(event: DragEvent, node: TreeNode) {
  if (!node.isDir) return;
  // Don't clear drag state if we're just moving to a child element
  if ((event.currentTarget as Node).contains(event.relatedTarget as Node | null)) {
    return;
  }
  node.dragOver = false;
  dragOverPaths.delete(node.path);
  // Clear auto-expand timeout
  if (expandTimeouts.has(node)) {
    clearTimeout(expandTimeouts.get(node));
    expandTimeouts.delete(node);
  }
}

async function handleDrop(event: DragEvent, node: TreeNode) {
  if (!node.isDir) return;
  if (!canModify.value) return;
  node.dragOver = false;
  dragOverPaths.delete(node.path);

  // Clear any pending timeout
  if (expandTimeouts.has(node)) {
    clearTimeout(expandTimeouts.get(node));
    expandTimeouts.delete(node);
  }

  const isInternal = Array.from(event.dataTransfer?.types ?? []).includes(
    'application/x-filebrowser-internal-drag'
  );
  if (!isInternal) return;

  event.preventDefault();

  // Get selected items
  const selectedIndices = state.selected;
  if (!selectedIndices || selectedIndices.length === 0) return;

  // Build list of items to move
  const items: MoveItem[] = [];
  for (const index of selectedIndices) {
    const item = getObjectProperty(state.req?.items, index) as FileListItem | undefined;
    if (!item) continue;

    // Prevent dropping onto itself or into its own subdirectory
    if (item.path === node.path) continue; // cannot drop onto itself
    if (node.path.startsWith(`${item.path}/`)) continue; // cannot drop into its own subdirectory

    items.push({
      from: item.path,
      fromSource: item.source || state.req.source,
      to: joinPath(node.path, item.name),
      toSource: node.source || treeSource.value || undefined,
      name: item.name,
      isDir: item.type === 'directory',
    });
  }

  if (items.length === 0) return;

  const targetDir = normalizePath(node.path);
  const sourceDir = normalizePath(state.req.path);
  if (targetDir === sourceDir) {
    notify.showErrorToast(t("files.sameFolder"));
    return;
  }
  // Fetch destination contents to check for conflicts
  let response: { items?: FileListItem[] } | undefined;
  try {
    if (isShare.value) {
      response = await resourcesApi.fetchFilesPublic(node.path, shareHash.value);
    } else {
      response = await resourcesApi.fetchFiles(treeSource.value, node.path);
    }
  } catch (err) {
    console.error('Failed to fetch dir for conflict check', err);
    notify.showErrorToast(t('files.cannotAccesDir'));
    return;
  }

  const targetItems: FileListItem[] = response?.items || [];

  // If any item name already exists in destination
  const conflict = items.some(item => {
    const itemName = item.to.split('/').pop();
    return targetItems.some(target => target.name === itemName);
  });

  const performAction = async (overwrite: boolean, rename: boolean) => {
    mutations.showPrompt({
      name: 'move',
      props: { operationInProgress: true },
    });

    try {
      let result = null;
      if (isShare.value) {
        result = await resourcesApi.moveCopyPublic(shareHash.value, items, 'move', overwrite, rename);
      } else {
        result = await resourcesApi.moveCopy(items, 'move', overwrite, rename);
      }
      const buttonProps = {
        icon: 'folder',
        buttons: [
          goToItemNotificationButton(
            t('buttons.goToItem'),
            isShare.value ? shareHash.value : treeSource.value,
            node.path,
            isShare.value
          ),
        ],
      };
      notifyMoveCopyResult(result, t('prompts.moveSuccess'), buttonProps);
      mutations.closeTopPrompt();
      mutations.setReload(true);
    } catch (err) {
      mutations.closeTopPrompt();
      notifyMoveCopyFailure(err);
    }
  };
  if (conflict) {
    mutations.showPrompt({
      name: 'replace-rename',
      pinned: true,
      confirm: async (e: Event, option: string) => {
        const overwrite = option === 'overwrite';
        const rename = option === 'rename';
        e.preventDefault();
        mutations.closeTopPrompt();
        try {
          await performAction(overwrite, rename);
        } catch (err) {
          notifyMoveCopyFailure(err);
        }
      },
    });
    return;
  }
  try {
    await performAction(false, false);
  } catch (err) {
    notifyMoveCopyFailure(err);
  }
}

function selectionKey(source: string | undefined, path: string) {
  return isShare.value ? path : `${source ?? ''}\u0000${path}`;
}

const selectedKeys = computed(() => {
  const keys = new Set<string>();
  for (const prompt of state.prompts) {
    const promptProps = (prompt.props || {}) as PromptProps;

    // Collect items from various prompt prop
    let candidates: SelectionCandidate[] = [];

    // Most prompts store items in an "items" array
    if (promptProps.items && Array.isArray(promptProps.items)) {
      candidates = promptProps.items as SelectionCandidate[];
    }
    // Rename, share, info have a single "item"
    else if (promptProps.item) {
      candidates = [promptProps.item];
    }
    // Access prompt uses sourceName + path
    else if (promptProps.sourceName && promptProps.path) {
      candidates = [{ source: promptProps.sourceName, path: promptProps.path, isDir: true }];
    }
    // Upload prompt uses targetPath + targetSource (yeah, I wanted to support upload from the tree context menu too)
    else if (promptProps.targetPath && promptProps.targetSource) {
      candidates = [{ source: promptProps.targetSource, path: promptProps.targetPath, isDir: true }];
    }

    for (const selected of candidates) {
      if (!selected.path || selected.heldSelected) continue; // picked from ListingView
      keys.add(selectionKey(selected.source, selected.path));
    }
  }
  return keys;
});

function isSelected(node: TreeNode) {
  return selectedKeys.value.has(selectionKey(node.source, node.path));
}

watch([treeSource, shareHash], async ([source, hash]) => {
  rootNodes.value = [];
  rootLoaded.value = false;
  if (!source && !hash) return;
  await loadRoot();
  void tryExpandNodes();
}, { immediate: true });

watch(() => props.rootPath, (newVal, oldVal) => {
  if (newVal !== oldVal) void loadRoot();
});

watch(() => props.currentPath, (newPath) => {
  if (newPath !== '/') {
    pendingExpandPath.value = newPath;
    void tryExpandNodes();
  } else {
    void nextTick(scrollToTop);
  }
}, { immediate: true });

watch(showFiles, () => {
  void refresh();
});

onMounted(() => {
  unwatchReload = watch(
    () => state.reload,
    (newVal) => {
      if (newVal === true) {
        void refresh();
      }
    },
    { flush: 'sync' }
  );
  eventBus.on('itemsDeleted', refresh);
  eventBus.on('itemsRenamed', refresh);
  eventBus.on('itemsMoved', refresh);
  window.addEventListener('dragend', clearAllDragStates);
});

onBeforeUnmount(() => {
  // Clear all expand timeouts
  for (const timeout of expandTimeouts.values()) {
    clearTimeout(timeout);
  }
  expandTimeouts.clear();
  refreshQueued = false;
  if (unwatchReload) {
    unwatchReload();
  }
  eventBus.off('itemsDeleted', refresh);
  eventBus.off('itemsRenamed', refresh);
  eventBus.off('itemsMoved', refresh);
  window.removeEventListener('dragend', clearAllDragStates);
});
</script>

<style scoped>
.file-tree {
  font-size: 0.9rem;
  user-select: none;
  min-width: 100%;
  width: fit-content;
}

.file-tree-root {
  padding: 0.25em 0;
}

.tree-list {
  margin: 0;
  padding: 0;
  display: flow-root;
}

.tree-row {
  display: flex;
  align-items: stretch;
  margin: 0;
  padding: 0;
}

.tree-guide {
  flex: 0 0 auto;
  box-sizing: content-box;
  width: 0.2em;
  margin-left: 1.2em;
  border-left: 0.05em dotted var(--primaryColor);
}

.tree-placeholder {
  min-height: 2.1em;
  box-sizing: border-box;
  align-items: center;
}

.tree-node {
  display: flex;
  align-items: center;
  padding: 0.15em 0.3em;
  border-radius: 0.4em;
  transition: background-color 0.1s;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
  line-height: 1.4;
  flex: 1 1 0;
  min-width: 0;
  box-sizing: border-box;
  position: relative;
  text-decoration: none;
  color: inherit;
}

.tree-node.hidden-file {
  opacity: 0.5;
}

.tree-node:hover {
  background-color: var(--surfaceSecondary);
}

.tree-node.current-item {
  background-color: var(--primaryColor);
  color: white;
}

.tree-node.context-item,
.tree-node.drag-over {
  background-color: color-mix(in srgb, var(--primaryColor) 25%, transparent) !important;
  color: var(--textPrimary);
}

.expand-icon {
  cursor: pointer;
}

.expand-icon,
.expand-icon-placeholder {
  display: inline-flex;
  width: 1.5em;
  justify-content: center;
  align-items: center;
  font-size: 1em;
  color: var(--textSecondary);
  flex-shrink: 0;
}

.expand-icon i {
  transition: transform 0.12s ease;
}

.expand-icon i.rotated {
  transform: rotate(90deg);
}

.expand-icon:hover {
  color: var(--primaryColor);
}

.pinned-indicator {
  font-size: 0.9rem !important;
  flex-shrink: 0;
  margin: 0;
}

.tree-node.current-item .expand-icon:hover,
.tree-node.current-item .pinned-indicator {
  color: white;
}

.node-icon {
  /* Icon.vue sizes .image-preview from --icon-size/--icon-font-size;
     scope the small-icon tokens here so the glyph scales with the box
     like listing/search small icons instead of overflowing it. */
  --icon-size: 1.75em;
  --icon-font-size: 1.3em;
  margin-right: 0.3em;
  flex-shrink: 0;
}

.node-name {
  flex: 1;
  overflow: hidden;
  text-overflow: ellipsis;
  margin-left: 0.2em;
  min-width: 0;
}

.tree-loading {
  display: flex;
  justify-content: center;
  padding: 0.5em;
  opacity: 0.7;
}

.tree-placeholder .tree-loading {
  flex: 1;
  padding: 0;
}

.tree-error {
  padding: 1em;
  text-align: center;
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 0.5em;
}

.tree-error.small {
  padding: 0.5em;
  font-size: 0.9em;
}

.tree-empty {
  padding: 0.5em;
  text-align: center;
  color: var(--textSecondary);
  font-style: italic;
}

.tree-empty-folder {
  display: flex;
  align-items: center;
  gap: 0.3em;
  padding: 0.5em 1em;
  margin-left: 1.2em;
  color: var(--textSecondary);
  font-style: italic;
  font-size: 0.9em;
}

.tree-empty-folder i {
  font-size: 1.4em;
  line-height: 1;
  display: inline-flex;
  align-items: center;
  height: 1em;
}

</style>
