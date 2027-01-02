<template>
  <div class="menu-option-list">
    <div v-if="allowSearch" class="menu-option-list-search">
      <input
        ref="searchInput"
        :value="searchQuery"
        type="search"
        class="input menu-option-list-search-input"
        :placeholder="resolvedSearchPlaceholder"
        @input="$emit('update:searchQuery', $event.target.value)"
        @keydown.esc.prevent="$emit('close')"
      />
    </div>
    <div class="menu-option-list-scroll" :style="scrollStyle">
      <template v-for="(option, index) in filteredOptions" :key="optionKey(option.value)">
        <div v-if="option.group && option.group !== filteredOptions[index - 1]?.group" class="menu-group">
          {{ option.group }}
        </div>
        <button
          type="button"
          role="option"
          class="action menu-option"
          :class="{
            'menu-option--selected': isSelected(option.value),
            'menu-option--disabled': option.disabled,
          }"
          :aria-selected="isSelected(option.value) ? 'true' : 'false'"
          :aria-label="option.group ? `${option.group} · ${option.label}` : undefined"
          :disabled="option.disabled"
          @click="$emit('option-select', option)"
        >
          <span>{{ option.label }}</span>
        </button>
      </template>
      <p v-if="filteredOptions.length === 0" class="menu-option-list-empty">
        {{ resolvedEmptyLabel }}
      </p>
    </div>
  </div>
</template>

<script>
export default {
  name: "MenuOptionList",

  props: {
    options: {
      type: Array,
      default: () => [],
    },
    selectedKeys: {
      type: Array,
      default: () => [],
    },
    allowSearch: {
      type: Boolean,
      default: false,
    },
    searchQuery: {
      type: String,
      default: "",
    },
    searchPlaceholder: {
      type: String,
      default: "",
    },
    emptyLabel: {
      type: String,
      default: "",
    },
    maxHeight: {
      type: Number,
      default: undefined,
    },
  },
  emits: {
    "option-select": (_option) => true,
    "update:searchQuery": (_query) => true,
    close: () => true,
  },
  computed: {
    resolvedSearchPlaceholder() {
      return this.searchPlaceholder || this.$t("general.search");
    },
    resolvedEmptyLabel() {
      return this.emptyLabel || this.$t("search.noResults");
    },
    normalizedOptions() {
      return (this.options || []).map((option) => ({
        value: option.value,
        label: option.label,
        group: option.group,
        disabled: !!option.disabled,
      }));
    },
    filteredOptions() {
      const query = this.searchQuery.trim().toLowerCase();
      if (!this.allowSearch || !query) {
        return this.normalizedOptions;
      }
      return this.normalizedOptions.filter((option) => {
        return String(option.label).toLowerCase().includes(query);
      });
    },
    scrollStyle() {
      if (this.maxHeight !== undefined  && this.maxHeight !== null) {
        return { maxHeight: `${this.maxHeight}px` };
      }
      return {};
    },
  },

  methods: {
    optionKey(value) {
      return String(value);
    },
    isSelected(value) {
      return this.selectedKeys.includes(this.optionKey(value));
    },
    focusSearch() {
      this.$refs.searchInput?.focus();
    },
  },
};
</script>

<style scoped>
.menu-group {
  padding: 0.75em 1em 0.25em;
  font-size: 0.85em;
  font-weight: 500;
  color: var(--textSecondary);
}

.menu-option-list {
  display: flex;
  flex-direction: column;
  width: 100%;
  min-width: 0;
}

.menu-option-list-search {
  padding: 0 0.25em 0.35em;
}

.menu-option-list-search-input {
  width: 100%;
  margin-top: 0.1em;
}

.menu-option-list-scroll {
  display: flex;
  flex-direction: column;
  gap: 0.1em;
  max-height: 14rem;
  overflow-y: auto;
  scrollbar-width: none;
}

.menu-option-list-scroll::-webkit-scrollbar {
  display: none;
}

.menu-option-list :deep(.menu-option) {
  display: flex;
  align-items: center;
  justify-content: flex-start;
  width: 100%;
  padding: 0.5em;
  color: var(--textPrimary);
  font: inherit;
}

/* Match listing/search hover inset so scale(1.02) does not clip in the scroll pane */
.menu-option-list :deep(.menu-option:hover) {
  width: 98% !important;
  margin-left: 1% !important;
  padding-left: 0.5em !important;
}

.menu-option-list :deep(.menu-option span) {
  color: var(--textPrimary);
}

.menu-option-list :deep(.menu-option--selected) {
  background-color: rgb(0 0 0 / 8%);
  font-weight: 600;
}

.menu-option-list :deep(.menu-option--disabled) {
  opacity: 0.45;
  cursor: not-allowed;
}

.menu-option-list-empty {
  margin: 0.35em 0.5em;
  font-size: 0.9em;
  color: var(--textSecondary);
}

.menu-option-list .menu-option--selected {
  background-color: color-mix(in srgb, var(--alt-background) 75%, transparent);
}
</style>
