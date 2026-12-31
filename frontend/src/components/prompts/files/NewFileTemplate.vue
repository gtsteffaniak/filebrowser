<template>
  <div class="card-content">
    <p>{{ $t('prompts.newFileTemplateMessage') }}</p>
    <div
      v-for="(item, index) in localItems"
      :key="index"
      :ref="el => dragReorder.itemRefs[index] = el"
      class="new-file-template-row"
      :class="{ 'is-dragging': dragReorder.draggingIndex === index }"
    >
      <i
        class="material-symbols drag-handle"
        aria-hidden="true"
        @pointerdown="dragReorder.onPointerDown(index, $event)"
        @pointermove="dragReorder.onPointerMove($event)"
        @pointerup="dragReorder.onPointerUp($event)"
        @pointercancel="dragReorder.onPointerCancel($event)"
        @lostpointercapture="dragReorder.onPointerCancel($event)"
      >drag_indicator</i>
      <i
        class="file-type-icon"
        :class="typeInfoFor(item).classes"
        aria-hidden="true"
      >{{ typeInfoFor(item).materialSymbol }}</i>
      <div class="form-flex-group form-grow">
        <input
          class="input form-form flat-right"
          type="text"
          v-model.trim="localItems[index]"
          :aria-label="`Template ${index + 1}`"
        />
        <button
          type="button"
          class="button form-button flat-left"
          :title="$t('general.delete')"
          :aria-label="$t('general.delete')"
          @click="removeItem(index)"
        >
          <i class="material-symbols-outlined">delete</i>
        </button>
      </div>
    </div>
    <div class="new-file-template-add">
      <i
        class="file-type-icon"
        :class="typeInfoFor(newItem).classes"
        aria-hidden="true"
      >{{ typeInfoFor(newItem).materialSymbol }}</i>
      <div class="form-flex-group form-grow">
        <input
          class="input form-form flat-right"
          type="text"
          v-model.trim="newItem"
          :placeholder="$t('prompts.newFileTemplatePlaceholder')"
          @keydown.enter.prevent="addItem"
        />
        <button
          type="button"
          class="button form-button flat-left"
          :title="$t('general.add')"
          :aria-label="$t('general.add')"
          @click="addItem"
        >
          <i class="material-symbols-outlined">add</i>
        </button>
      </div>
    </div>
  </div>
  <div class="card-actions">
    <button
      type="button"
      class="button button--flat button--grey"
      @click="cancel"
      :title="$t('general.cancel')"
      :aria-label="$t('general.cancel')"
    >
      {{ $t('general.cancel') }}
    </button>
    <button
      type="button"
      class="button button--flat"
      @click="save"
      :title="$t('general.save')"
      :aria-label="$t('general.save')"
    >
      {{ $t('general.save') }}
    </button>
  </div>
</template>

<script>
import { getters, mutations } from "@/store/index.ts";
import { getTypeInfoFromExt } from "@/utils/files/mimetype.ts";
import { createDragReorder } from "@/utils/ui/dragAndDropReorder.ts";

export default {
  name: "new-file-template",
  props: {
    promptId: {
      type: [String, Number],
      default: null,
    },
    items: {
      type: Array,
      default: () => [],
    },
  },
  data() {
    return {
      localItems: Array.isArray(this.items) ? [...this.items] : [],
      newItem: "",
      dragReorder: createDragReorder({
        getOrder: () => [...this.localItems],
        setOrder: (snapshot) => { this.localItems = snapshot; },
      }),
    };
  },
  beforeUnmount() {
    this.dragReorder.cancel();
  },
  methods: {
    addItem() {
      const value = this.newItem.trim();
      if (!value) return;
      this.localItems.push(value);
      this.newItem = "";
    },
    removeItem(index) {
      this.localItems.splice(index, 1);
    },
    typeInfoFor(item) {
      return getTypeInfoFromExt(item);
    },
    cancel() {
      mutations.closeTopPrompt();
    },
    save() {
      const confirm = getters.currentPrompt()?.confirm;
      const cleaned = this.localItems.map((v) => v.trim()).filter(Boolean);
      if (typeof confirm === "function") {
        confirm(cleaned);
      }
      mutations.closeTopPrompt();
    },
  },
};
</script>

<style scoped src="@/css/components/NewFileTemplate.css"></style>
