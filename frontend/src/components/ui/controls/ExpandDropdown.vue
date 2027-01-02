<template>
  <div
    ref="root"
    class="expand-dropdown"
    :class="{
      'expand-dropdown--open': open,
      'expand-dropdown--transparent': transparent,
    }"
  >
    <div
      ref="anchor"
      class="expand-dropdown-anchor menu-panel no-select border-radius"
      :class="{
        'expand-upward': open && expandUpward && !transparent,
        'expand-dropdown-anchor--placeholder': open && transparent,
      }"
    >
      <button
        ref="trigger"
        type="button"
        class="action expand-dropdown-trigger"
        :id="resolvedInputId"
        :aria-expanded="open ? 'true' : 'false'"
        aria-haspopup="listbox"
        :aria-label="resolvedAriaLabel"
        :disabled="disabled"
        @click="togglePanel"
        @keydown.down.prevent="openPanel"
        @keydown.enter.prevent="togglePanel"
        @keydown.space.prevent="togglePanel"
        @keydown.esc.prevent="close"
      >
        <span class="expand-dropdown-trigger-label">{{ displayLabel }}</span>
        <i
          class="material-symbols expand-dropdown-chevron"
          :class="{ 'expand-dropdown-chevron--open': isExpanded }"
        >expand_more</i>
      </button>
    </div>
    <Teleport :to="fullscreenHost || 'body'">
      <div
        v-if="open"
        ref="overlay"
        class="expand-dropdown expand-dropdown--open expand-dropdown-overlay"
        :class="overlayRootClasses"
        :style="overlayStyle"
        tabindex="-1"
        @pointermove.stop
        @pointerup.stop
        @focusin.stop
      >
        <div
          v-if="transparent"
          class="expand-dropdown-overlay-shell"
          :class="{ 'expand-upward': expandUpward }"
        >
          <div
            class="expand-dropdown-anchor menu-panel no-select border-radius"
            :class="{
              'expand-upward': expandUpward,
            }"
            :style="overlayAnchorStyle"
          >
            <button
              ref="overlayTrigger"
              type="button"
              class="action expand-dropdown-trigger"
              aria-expanded="true"
              aria-haspopup="listbox"
              :aria-label="resolvedAriaLabel"
              :disabled="disabled"
              @click="togglePanel"
              @keydown.esc.prevent="close"
            >
              <span class="expand-dropdown-trigger-label">{{ displayLabel }}</span>
              <i
                class="material-symbols expand-dropdown-chevron expand-dropdown-chevron--open"
              >expand_more</i>
            </button>
          </div>
          <transition
            :css="false"
            @enter="enter"
            @leave="leave"
            @after-leave="onPanelAfterLeave"
          >
            <div
              v-if="panelOpen"
              ref="panel"
              class="expand-dropdown-body menu-panel no-select border-radius"
              :class="{ 'expand-upward': expandUpward }"
              role="listbox"
              :aria-multiselectable="allowMultiple ? 'true' : 'false'"
              :aria-label="resolvedAriaLabel"
            >
              <MenuOptionList
                ref="menuOptions"
                :options="normalizedOptions"
                :selected-keys="selectedKeys"
                :allow-search="allowSearch"
                v-model:search-query="searchQuery"
                :search-placeholder="searchPlaceholder"
                :empty-label="emptyLabel"
                :max-height="dropdownMaxHeight"
                @option-select="selectOption"
                @close="close"
              />
            </div>
          </transition>
        </div>
        <transition
          v-else
          :css="false"
          @enter="enter"
          @leave="leave"
          @after-leave="onPanelAfterLeave"
        >
          <div
            v-if="panelOpen"
            ref="panel"
            class="expand-dropdown-body menu-panel no-select border-radius"
            :class="{ 'expand-upward': expandUpward }"
            role="listbox"
            :aria-multiselectable="allowMultiple ? 'true' : 'false'"
            :aria-label="resolvedAriaLabel"
          >
            <MenuOptionList
              ref="menuOptions"
              :options="normalizedOptions"
              :selected-keys="selectedKeys"
              :allow-search="allowSearch"
              v-model:search-query="searchQuery"
              :search-placeholder="searchPlaceholder"
              :empty-label="emptyLabel"
              :max-height="dropdownMaxHeight"
              @option-select="selectOption"
              @close="close"
            />
          </div>
        </transition>
      </div>
    </Teleport>
  </div>
</template>

<script>
import MenuOptionList from "@/components/ui/controls/MenuOptionList.vue";
import { useFullscreen } from "@/composables/preview/useFullscreen.ts";
import { popEnter, popLeave } from "@/utils/ui/transitions.ts";

let expandDropdownIdCounter = 0;
const EXPAND_OPEN_MS = 200;
const EXPAND_CLOSE_MS = 120;
const PANEL_FROM_SCALE_X = 1;

export default {
  name: "ExpandDropdown",

  components: {
    MenuOptionList,
  },

  setup() {
    return { fullscreenHost: useFullscreen() };
  },

  props: {
    modelValue: {
      type: [String, Number, Array],
      default: "",
    },
    options: {
      type: Array,
      default: () => [],
    },
    allowMultiple: {
      type: Boolean,
      default: false,
    },
    allowSearch: {
      type: Boolean,
      default: false,
    },
    defaultPlaceholderIfEmpty: {
      type: String,
      default: "",
    },
    defaultValue: {
      type: [String, Number, Array],
      default: undefined,
    },
    ariaLabel: {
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
    inputId: {
      type: String,
      default: "",
    },
    allSelectedLabel: {
      type: String,
      default: "",
    },
    /** When allowMultiple: "labels" joins names; "count" uses general.source / general.sources with a numeric prefix. */
    multiSummaryMode: {
      type: String,
      default: "labels",
      validator: (value) => value === "labels" || value === "count",
    },
    allValue: {
      type: [String, Number],
      default: undefined,
    },
    emptyMeansAll: {
      type: Boolean,
      default: false,
    },
    disabled: {
      type: Boolean,
      default: false,
    },
    transparent: {
      type: Boolean,
      default: false,
    },
  },

  emits: { "update:modelValue": (_value) => true },

  data() {
    expandDropdownIdCounter += 1;
    return {
      open: false,
      panelOpen: false,
      isExpanded: false,
      searchQuery: "",
      overlayStyle: {},
      overlayAnchorStyle: {},
      localInputId: `expand-dropdown-${expandDropdownIdCounter}`,
      panelResizeObserver: null,
      expandUpward: false,
      dropdownMaxHeight: null,
      overlayContextClassSnapshot: [],
    };
  },

  computed: {
    resolvedInputId() {
      return this.inputId || this.localInputId;
    },
    resolvedAriaLabel() {
      return this.ariaLabel || this.displayLabel;
    },
    overlayContextClassNames() {
      return this.overlayContextClassSnapshot;
    },
    overlayRootClasses() {
      return [
        {
          "expand-dropdown--transparent": this.transparent,
          "expand-dropdown-overlay--anchored": this.transparent,
          "expand-upward": this.expandUpward,
        },
        ...this.overlayContextClassNames,
      ];
    },
    normalizedOptions() {
      return (this.options || []).map((option) => ({
        value: option.value,
        label: option.label,
        group: option.group,
        disabled: !!option.disabled,
      }));
    },
    normalizedModelArray() {
      if (!this.allowMultiple) {
        return [];
      }
      if (Array.isArray(this.modelValue)) {
        return this.modelValue.map((value) => this.optionKey(value));
      }
      if (this.modelValue === undefined || this.modelValue === null || this.modelValue === "") {
        return [];
      }
      return [this.optionKey(this.modelValue)];
    },
    selectedKeys() {
      if (this.allowMultiple) {
        if (
          this.emptyMeansAll
          && this.normalizedModelArray.length === 0
          && this.normalizedOptions.length > 0
        ) {
          return this.normalizedOptions.map((option) => this.optionKey(option.value));
        }
        return this.normalizedModelArray;
      }
      return [this.optionKey(this.effectiveSingleValue)];
    },
    effectiveSingleValue() {
      if (this.allowMultiple) {
        return "";
      }
      if (this.modelValue !== undefined && this.modelValue !== null) {
        return this.modelValue;
      }
      if (this.defaultValue !== undefined && this.defaultValue !== null) {
        return this.defaultValue;
      }
      return "";
    },
    resolvedAllSelectedLabel() {
      return this.allSelectedLabel || this.$t("general.all");
    },
    isAllSelected() {
      if (this.allowMultiple) {
        if (this.normalizedOptions.length === 0) {
          return false;
        }
        const selected = this.normalizedModelArray;
        if (this.emptyMeansAll && selected.length === 0) {
          return true;
        }
        return selected.length === this.normalizedOptions.length;
      }
      if (this.allValue === undefined) {
        return false;
      }
      return this.optionKey(this.effectiveSingleValue) === this.optionKey(this.allValue);
    },
    displayLabel() {
      if (this.isAllSelected) {
        return this.resolvedAllSelectedLabel;
      }
      if (this.allowMultiple) {
        const selected = this.normalizedModelArray;
        if (selected.length === 0) {
          return this.defaultPlaceholderIfEmpty || this.labelForValue(this.defaultValue) || "";
        }
        if (this.multiSummaryMode === "count") {
          if (selected.length === 1) {
            return this.$t("general.source", { prefix: "1 " });
          }
          return this.$t("general.sources", { prefix: `${selected.length} ` });
        }
        const labels = selected
          .map((key) => this.labelForKey(key))
          .filter(Boolean);
        if (labels.length === 0) {
          return this.defaultPlaceholderIfEmpty || "";
        }
        if (labels.length <= 2) {
          return labels.join(", ");
        }
        return this.$t("general.selected", { prefix: `${labels.length} ` });
      }
      return this.labelForValue(this.effectiveSingleValue)
        || this.defaultPlaceholderIfEmpty
        || "";
    },
  },

  watch: {
    async open(isOpen) {
      if (isOpen) {
        await this.$nextTick();
        this.updateOverlayPosition();
      }
    },
    async panelOpen(isOpen) {
      if (isOpen) {
        await this.$nextTick();
        this.observePanelResize();
        this.updateOverlayPosition();
      } else {
        this.unobservePanelResize();
      }
    },
    options: {
      deep: true,
      async handler() {
        if (this.open) {
          await this.$nextTick();
          this.updateOverlayPosition();
        }
      },
    },
  },

  mounted() {
    document.addEventListener("mousedown", this.onDocumentMouseDown);
    window.addEventListener("resize", this.onViewportChange);
    window.addEventListener("scroll", this.onViewportChange, true);
    this.panelResizeObserver = new ResizeObserver(() => {
      if (this.open) {
        this.updateOverlayPosition();
      }
    });
  },

  beforeUnmount() {
    document.removeEventListener("mousedown", this.onDocumentMouseDown);
    window.removeEventListener("resize", this.onViewportChange);
    window.removeEventListener("scroll", this.onViewportChange, true);
    this.unobservePanelResize();
    this.panelResizeObserver = null;
  },

  methods: {
    optionKey(value) {
      return String(value);
    },
    labelForValue(value) {
      const match = this.normalizedOptions.find(
        (option) => this.optionKey(option.value) === this.optionKey(value),
      );
      return match ? match.label : "";
    },
    labelForKey(key) {
      const match = this.normalizedOptions.find(
        (option) => this.optionKey(option.value) === key,
      );
      return match ? match.label : key;
    },
    syncOverlayContextClasses() {
      const el = this.$refs.root;
      if (!el) {
        this.overlayContextClassSnapshot = [];
        return;
      }
      const skip = new Set([
        "expand-dropdown",
        "expand-dropdown--open",
        "expand-dropdown--transparent",
      ]);
      this.overlayContextClassSnapshot = [...el.classList].filter((name) => !skip.has(name));
    },
    resolveDropdownPlacement(anchorRect) {
      const viewportHeight = window.innerHeight;
      const padding = 15;
      const cap = viewportHeight * 0.5;
      const spaceBelow = viewportHeight - anchorRect.bottom;
      const spaceAbove = anchorRect.top;
      const searchHeight = this.allowSearch ? 48 : 0;
      const estimatedHeight = Math.min(
        Math.max(100, this.normalizedOptions.length * 40 + searchHeight + 16),
        cap,
      );
      const minPreferredSpace = estimatedHeight + padding;
      const expandUpward = spaceBelow >= minPreferredSpace
        ? false
        : spaceAbove >= minPreferredSpace
          ? true
          : spaceAbove > spaceBelow;
      const availableSpace = expandUpward ? spaceAbove : spaceBelow;
      const dropdownMaxHeight = Math.max(
        0,
        Math.min(availableSpace - padding, cap),
      );
      return { expandUpward, dropdownMaxHeight };
    },
    openPanel() {
      if (this.disabled || this.open) {
        return;
      }
      const anchor = this.$refs.anchor;
      if (anchor) {
        const placement = this.resolveDropdownPlacement(anchor.getBoundingClientRect());
        this.expandUpward = placement.expandUpward;
        this.dropdownMaxHeight = placement.dropdownMaxHeight;
      } else {
        this.expandUpward = false;
        this.dropdownMaxHeight = null;
      }
      this.panelOpen = false;
      this.isExpanded = true;
      this.syncOverlayContextClasses();
      this.updateOverlayPosition();
      this.open = true;
      void this.$nextTick().then(() => {
        this.panelOpen = true;
        if (this.transparent) {
          this.$refs.overlayTrigger?.focus();
        }
      });
    },
    togglePanel() {
      if (this.disabled) {
        return;
      }
      if (this.open) {
        this.close();
        return;
      }
      this.openPanel();
    },
    close() {
      if (!this.open) {
        return;
      }
      this.isExpanded = false;
      if (!this.panelOpen) {
        this.finishClose();
        return;
      }
      this.panelOpen = false;
    },
    finishClose() {
      this.open = false;
      this.panelOpen = false;
      this.isExpanded = false;
      this.searchQuery = "";
      this.overlayStyle = {};
      this.overlayAnchorStyle = {};
      this.expandUpward = false;
      this.dropdownMaxHeight = null;
      this.unobservePanelResize();
      if (this.transparent) {
        void this.$nextTick().then(() => this.$refs.trigger?.focus());
      }
    },
    onPanelAfterLeave() {
      if (!this.panelOpen) {
        this.finishClose();
      }
    },
    enter(el, done) {
      if (this.allowSearch) {
        this.$refs.menuOptions?.focusSearch();
      }
      popEnter(el, () => {
        this.updateOverlayPosition();
        done();
      }, EXPAND_OPEN_MS, PANEL_FROM_SCALE_X);
    },
    leave(el, done) {
      popLeave(el, done, EXPAND_CLOSE_MS, PANEL_FROM_SCALE_X);
    },
    observePanelResize() {
      const panel = this.$refs.panel;
      if (panel && this.panelResizeObserver) {
        this.panelResizeObserver.observe(panel);
      }
    },
    unobservePanelResize() {
      this.panelResizeObserver?.disconnect();
    },
    updateOverlayPosition() {
      const anchor = this.$refs.anchor;
      if (!anchor) {
        return;
      }
      const anchorRect = anchor.getBoundingClientRect();
      const viewportHeight = window.innerHeight;
      if (this.open) {
        const placement = this.resolveDropdownPlacement(anchorRect);
        this.expandUpward = placement.expandUpward;
        this.dropdownMaxHeight = placement.dropdownMaxHeight;
      }
      const style = {
        position: "fixed",
        left: `${anchorRect.left}px`,
        width: `${anchorRect.width}px`,
        zIndex: 1000,
      };
      if (this.transparent) {
        if (this.expandUpward) {
          style.bottom = `${viewportHeight - anchorRect.bottom}px`;
        } else {
          style.top = `${anchorRect.top}px`;
        }
        this.overlayAnchorStyle = {
          minHeight: `${anchorRect.height}px`,
        };
      } else if (this.expandUpward) {
        style.bottom = `${viewportHeight - anchorRect.top + 1}px`;
      } else {
        style.top = `${anchorRect.bottom - 1}px`;
      }
      this.overlayStyle = style;
    },
    onViewportChange() {
      if (this.open) {
        this.updateOverlayPosition();
      }
    },
    onDocumentMouseDown(event) {
      if (!this.open) {
        return;
      }
      const overlay = this.$refs.overlay;
      const anchor = this.$refs.anchor;
      if (overlay?.contains(event.target) || anchor?.contains(event.target)) {
        return;
      }
      this.close();
    },
    selectOption(option) {
      if (option.disabled) {
        return;
      }
      if (this.allowMultiple) {
        const key = this.optionKey(option.value);
        const next = [...this.normalizedModelArray];
        const index = next.indexOf(key);
        if (index >= 0) {
          next.splice(index, 1);
        } else {
          next.push(key);
        }
        const values = next.map((entryKey) => {
          const match = this.normalizedOptions.find(
            (item) => this.optionKey(item.value) === entryKey,
          );
          return match ? match.value : entryKey;
        });
        this.$emit("update:modelValue", values);
        return;
      }
      this.$emit("update:modelValue", option.value);
      this.close();
    },
  },
};
</script>

<style scoped src="@/css/components/ExpandDropdown.css"></style>
