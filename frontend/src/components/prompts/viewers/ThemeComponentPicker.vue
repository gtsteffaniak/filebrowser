<template>
  <div class="card-content">
    <div class="picker-controls">
      <input
        ref="search" v-model="query" type="search" class="input"
        :placeholder="t('tools.themeStudio.searchSelectors')" :aria-label="t('general.search')"
        @keydown.enter.prevent="add"
      />
      <ButtonGroup
        :buttons="categories" :initial-active="category"
        @button-clicked="category = $event"
        @remove-button-clicked="category = 'all'"
      />
      <p v-if="readOnly" class="small">{{ t("tools.themeStudio.readOnlyPicker") }}</p>
    </div>
    <ul v-if="matches.length" ref="list" class="entity-picker-list">
      <li v-for="row in matches.slice(0, limit)" :key="row.selector">
        <button
          type="button" class="entity-picker-row border-radius"
          :class="{ 'entity-picker-row--picked': selected === row.selector }"
          :aria-pressed="selected === row.selector" :aria-label="row.selector"
          @click="selected = row.selector"
        >
          <code class="entity-picker-name">{{ row.selector }}</code>
          <span class="entity-picker-meta">{{ t("tools.themeStudio.usageCount", { count: row.uses }) }}</span>
        </button>
      </li>
    </ul>
    <p v-else class="entity-picker-empty">{{ t("search.noResults") }}</p>
  </div>
  <div class="card-actions">
    <button type="button" class="button button--flat" :disabled="!selected || readOnly" @click="add">{{ t("general.add") }}</button>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref, watch, useTemplateRef } from "vue";
import { useI18n } from "@/i18n/index.ts";
import { mutations } from "@/store/index.ts";
import ButtonGroup from "@/components/ui/controls/ButtonGroup.vue";
import inventory from "@/utils/ui/class-inventory.json" with { type: "json" };

const { readOnly, insert, promptId } = defineProps<{
  readOnly: boolean;
  insert: (selector: string) => void;
  promptId: number;
}>();
const { t } = useI18n();
const limit = 200;
const search = useTemplateRef<HTMLInputElement>("search");
const list = useTemplateRef<HTMLUListElement>("list");
const query = ref("");
const category = ref("all");
const selected = ref("");
const categories = [
  { value: "all", label: t("general.all") },
  { value: ".", label: t("tools.themeStudio.classes") },
  { value: "#", label: t("tools.themeStudio.ids") },
  { value: "element", label: t("tools.themeStudio.elements") },
];
const matches = computed(() => {
  const text = query.value.trim().toLowerCase();
  return inventory.filter(({ selector }) => {
    const kind = selector.startsWith(".") ? "." : selector.startsWith("#") ? "#" : "element";
    return (category.value === "all" || kind === category.value) && selector.toLowerCase().includes(text);
  });
});
watch(matches, rows => {
  selected.value = rows[0]?.selector || "";
  if (list.value) list.value.scrollTop = 0;
}, { immediate: true });
onMounted(() => search.value?.focus());

function add() {
  if (readOnly || !selected.value) return;
  mutations.closeTopPrompt(promptId);
  insert(selected.value);
}
</script>

<style scoped src="@/css/components/EntityPickerList.css"></style>
<style scoped>
.picker-controls {
  display: grid;
  gap: 0.75em;
  margin-bottom: 0.75em;
}
.picker-controls .button-group { margin: 0; }
.picker-controls p { margin: 0; }
.entity-picker-list {
  padding: 2px 1%;
}
:where(.entity-picker-row) {
  width: 100%;
  font: inherit;
  color: inherit;
  border: var(--borderWidth) solid transparent;
  background-color: transparent;
}
.entity-picker-row.entity-picker-row--picked {
  background: color-mix(in srgb, var(--primaryColor) 50%, transparent);
  border-color: var(--primaryColor);
  color: white;
}
</style>
