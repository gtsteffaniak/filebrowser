<template>
  <div class="card-content">
    <div v-if="busy" class="trash-status">
      <LoadingSpinner size="small" />
    </div>
    <p v-else-if="loadError" class="trash-status trash-error">{{ loadError }}</p>
    <p v-else-if="items.length === 0" class="trash-status">{{ t("trash.empty") }}</p>
    <template v-else>
      <p class="card-message">
        {{ retentionDays > 0 ? t("trash.retention", { days: retentionDays }) : t("trash.noRetention") }}
      </p>
      <label class="trash-row">
        <input
          type="checkbox"
          :checked="allSelected"
          :indeterminate="selected.size > 0 && !allSelected"
          @change="toggleAll"
        />
        <span>{{ t("buttons.selectAll") }}</span>
      </label>
      <div ref="list" class="trash-list">
        <div data-virtual-group="items" :style="virtual.group('items').style">
          <label
            v-for="{ item } in virtual.group('items').items"
            :key="item.id"
            class="trash-row trash-item"
            :aria-label="item.path"
          >
            <input type="checkbox" :checked="selected.has(item.id)" @change="toggle(item.id)" />
            <i class="material-symbols" aria-hidden="true">{{ item.isDir ? "folder" : "insert_drive_file" }}</i>
            <span class="trash-info">
              <span class="trash-name" :title="item.path">{{ item.path }}</span>
              <span class="trash-details">{{ details(item) }}</span>
              <span v-if="failures.has(item.id)" class="trash-error">{{ failures.get(item.id) }}</span>
            </span>
          </label>
        </div>
      </div>
    </template>
  </div>
  <div class="card-actions">
    <button
      type="button"
      class="button button--flat button--red"
      :disabled="busy || items.length === 0 || !permissions.delete"
      :aria-label="t('trash.emptyTrash')"
      :title="t('trash.emptyTrash')"
      @click="confirmEmpty"
    >
      {{ t("trash.emptyTrash") }}
    </button>
    <button
      type="button"
      class="button button--flat button--red"
      :disabled="busy || selected.size === 0 || !permissions.delete"
      :aria-label="t('trash.deletePermanently')"
      :title="t('trash.deletePermanently')"
      @click="confirmDelete"
    >
      {{ t("trash.deletePermanently") }}
    </button>
    <button
      type="button"
      class="button button--flat"
      :disabled="busy || selected.size === 0 || !permissions.create"
      :aria-label="t('trash.restore')"
      :title="t('trash.restore')"
      @click="restore(selectedItems)"
    >
      {{ t("trash.restore") }}
    </button>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref, shallowRef, useTemplateRef } from "vue";
import { trashApi } from "@/api/index.js";
import type { TrashItem, TrashResult } from "@/api/trash.ts";
import LoadingSpinner from "@/components/ui/feedback/LoadingSpinner.vue";
import { useListingVirtualization } from "@/composables/listing/useListingVirtualization.ts";
import { useI18n } from "@/i18n/index.ts";
import { notify } from "@/notify/index.ts";
import { getters, mutations, state } from "@/store/index.ts";
import { getHumanReadableFilesize } from "@/utils/files/files.js";
import { fromNow } from "@/utils/listing/moment.ts";

const props = defineProps<{
  promptId?: string | number | null;
  source: string;
}>();

defineOptions({ name: "trash" });

const { t } = useI18n();

const list = useTemplateRef<HTMLElement>("list");
const items = shallowRef<TrashItem[]>([]);
const retentionDays = ref(0);
const busy = ref(true);
const loadError = ref("");
const selected = ref(new Set<string>());
const failures = ref(new Map<string, string>());

const permissions = computed(() => getters.sourcePermissions(props.source));
const selectedItems = computed(() => items.value.filter((item) => selected.value.has(item.id)));
const allSelected = computed(() => items.value.length > 0 && selected.value.size === items.value.length);

const virtual = useListingVirtualization({
  container: list,
  groups: () => [
    {
      key: "items",
      count: items.value.length,
      at: (index) => ({ item: items.value[index] as TrashItem, index }),
    },
  ],
  columnsHint: () => 1,
  scroller: (el) => el,
  itemClass: "trash-item",
  minItems: 10,
});

onMounted(load);

function errorMessage(e: unknown): string {
  return (e instanceof Error && e.message) || t("prompts.operationFailed");
}

async function load() {
  busy.value = true;
  try {
    const response = await trashApi.list(props.source);
    items.value = response.items;
    retentionDays.value = response.retentionDays;
    // Items that are gone cannot stay selected
    selected.value = new Set(response.items.filter((item) => selected.value.has(item.id)).map((item) => item.id));
    loadError.value = "";
  } catch (e) {
    items.value = [];
    selected.value = new Set();
    loadError.value = errorMessage(e);
  }
  busy.value = false;
}

function details(item: TrashItem): string {
  const parts = [getHumanReadableFilesize(item.size), fromNow(item.deletedAt, state.user.locale)];
  if (item.deletedBy && item.deletedBy !== state.user.username) {
    parts.push(item.deletedBy);
  }
  return parts.join(" · ");
}

function toggle(id: string) {
  const next = new Set(selected.value);
  if (!next.delete(id)) {
    next.add(id);
  }
  selected.value = next;
}

function toggleAll() {
  selected.value = allSelected.value ? new Set() : new Set(items.value.map((item) => item.id));
}

/** Runs an operation, shows what failed on the items themselves and reloads the list. */
async function run(operation: () => Promise<TrashResult>, successMessage: string): Promise<TrashResult | null> {
  busy.value = true;
  let result: TrashResult | null = null;
  try {
    result = await operation();
    failures.value = new Map(result.failed.map((failure) => [failure.id, failure.message]));
    // Missing folders are not reported here, restore() asks what to do about them
    if (result.failed.some((failure) => failure.code !== "parentMissing")) {
      notify.showError(
        t("prompts.partialSuccess", { succeeded: result.succeeded.length, failed: result.failed.length }),
      );
    } else if (result.succeeded.length > 0) {
      notify.showSuccessToast(successMessage);
    }
  } catch (e) {
    notify.showError(errorMessage(e));
  }
  await load();
  return result;
}

async function restore(toRestore: TrashItem[], createParents = false) {
  const result = await run(() => trashApi.restore(props.source, toRestore, createParents), t("trash.restored"));
  if (!result) {
    return;
  }
  if (result.succeeded.length > 0) {
    mutations.setReload(true);
  }
  const missing = new Set(result.failed.filter((f) => f.code === "parentMissing").map((f) => f.id));
  if (missing.size === 0) {
    return;
  }
  confirm(t("trash.restore"), t("trash.parentMissing", { count: missing.size }), t("trash.recreateFolders"), "", () => {
    void restore(toRestore.filter((item) => missing.has(item.id)), true);
  });
}

function confirmDelete() {
  const ids = [...selected.value];
  confirm(
    t("trash.deletePermanently"),
    t("trash.deleteMessage", { count: ids.length }),
    t("trash.deletePermanently"),
    "button--red",
    () => void run(() => trashApi.remove(props.source, ids), t("prompts.deleted")),
  );
}

function confirmEmpty() {
  confirm(t("trash.emptyTrash"), t("trash.emptyMessage"), t("trash.emptyTrash"), "button--red", () => {
    void run(() => trashApi.empty(props.source), t("prompts.deleted"));
  });
}

function confirm(title: string, body: string, label: string, className: string, action: () => void) {
  mutations.showPrompt({
    name: "generic",
    props: {
      title,
      body,
      buttons: [
        {
          label: t("general.cancel"),
          className: "button--grey",
          action: () => mutations.closeTopPrompt(),
        },
        {
          label,
          className,
          action: () => {
            mutations.closeTopPrompt();
            action();
          },
        },
      ],
    },
  });
}
</script>

<style scoped>
.trash-status {
  text-align: center;
  padding: 2em 1em;
  margin: 0;
}

.trash-list {
  max-height: 50vh;
  overflow-y: auto;
}

.trash-row {
  display: flex;
  align-items: center;
  gap: 0.75em;
  padding: 0.5em;
  cursor: pointer;
}

.trash-item {
  border-top: 1px solid var(--divider);
}

.trash-info {
  display: flex;
  flex-direction: column;
  min-width: 0;
}

.trash-name {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.trash-details {
  font-size: 0.85em;
  opacity: 0.7;
}

.trash-error {
  color: var(--errorColor, #f44336);
  font-size: 0.85em;
}
</style>
