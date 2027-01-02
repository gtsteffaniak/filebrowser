<template>
  <div class="tools-wrapper" :class="{ 'tools-wrapper--full': isAdvancedSearchTool || toolName === 'themeStudio' }">
    <button
      v-if="isAdvancedSearchTool"
      type="button"
      class="tools-close-button"
      :aria-label="$t('general.close')"
      :title="$t('general.close')"
      @click="closeAdvancedSearch"
    >
      <i class="material-symbols">close</i>
    </button>
    <!-- Show tools list when no tool is selected -->
    <div v-if="showToolsList" class="tools-list-container">
      <div class="card-title">
        <h1>{{ $t('tools.title') }}</h1>
        <p class="description">{{ $t('tools.description') }}</p>
      </div>

      <div class="normal listing-view">
        <router-link
          v-for="tool in tools"
          :key="tool.path"
          :to="tool.path"
          class="listing-item clickable"
        >
          <div class="tool-icon">
            <i class="material-symbols">{{ tool.icon }}</i>
          </div>
          <div class="tool-content">
            <h3 style="margin:0; padding:0;">{{ tool.name }}</h3>
            <p>{{ tool.description }}</p>
          </div>
        </router-link>
      </div>
    </div>

    <!-- Dynamically render the selected tool component -->
    <component v-else-if="currentTool" :is="currentTool.component" :key="$route.params.toolName" />

    <!-- Show error if tool access denied -->
    <div v-else-if="toolAccessDenied" class="tool-access-denied">
      <errors :errorCode="403" />
      <p class="access-denied-message">{{ $t('tools.accessDenied') }}</p>
      <router-link to="/tools" class="button button--flat">{{ $t('general.back') }}</router-link>
    </div>

    <!-- Show error if tool not found -->
    <div v-else class="tool-not-found">
      <i class="material-symbols-outlined">error</i>
      <h2>{{ $t('tools.toolNotFound') }}</h2>
      <router-link to="/tools" class="button button--flat">{{ $t('general.back') }}</router-link>
    </div>
  </div>
</template>

<script>
import { createAsyncComponent } from "@/utils/browser/asyncComponent.ts";
import { tools as allTools } from "@/utils/config/constants.ts";
import { getters, mutations } from "@/store/index.ts";
import { availableTools, hasToolAccess, toolIdFromPath } from "@/utils/users/toolAccess.ts";
import Errors from "@/views/Errors.vue";

export default {
  name: "Tools",
  components: {
    Errors,
    SizeViewer: createAsyncComponent(() => import('@/views/tools/SizeViewer.vue')),
    DuplicateFinder: createAsyncComponent(() => import('@/views/tools/DuplicateFinder.vue')),
    MaterialIconPicker: createAsyncComponent(() => import('@/views/tools/MaterialIconPicker.vue')),
    FileWatcher: createAsyncComponent(() => import('@/views/tools/FileWatcher.vue')),
    AdvancedSearch: createAsyncComponent(() => import('@/views/tools/AdvancedSearch.vue')),
    ActivityViewer: createAsyncComponent(() => import('@/views/tools/ActivityViewer.vue')),
    ThemeStudio: createAsyncComponent(() => import('@/views/tools/ThemeStudio.vue')),
  },
  computed: {
    tools() {
      return availableTools();
    },
    toolName() {
      return this.$route.params.toolName;
    },
    showToolsList() {
      return !this.toolName;
    },
    currentTool() {
      return getters.currentTool();
    },
    knownToolPath() {
      const path = this.$route.path;
      return allTools().some((tool) => tool.path === path);
    },
    toolAccessDenied() {
      if (!this.toolName || !this.knownToolPath) {
        return false;
      }
      const toolId = toolIdFromPath(this.$route.path);
      return toolId ? !hasToolAccess(toolId) : false;
    },
    isAdvancedSearchTool() {
      return this.$route.path === "/tools/advancedSearch";
    },
  },
  methods: {
    /** Leave the advanced search and go back to where it was opened from (or to the files if there is no previous page). */
    closeAdvancedSearch() {
      mutations.resetSelected();
      if (window.history.state?.back) {
        this.$router.go(-1);
        return;
      }
      void this.$router.push({ path: "/files" }).catch(() => {});
    },
  },
};
</script>

<style scoped>
.listing-item {
  padding: 1em !important;
  margin-top: 1em;
  max-width: 90vw;
}

.tools-wrapper {
  margin: auto;
  width: 100%;
}

.tools-wrapper .tool {
  padding: 1em;
  width: 100%;
}

.tools-list-container {
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  height: unset !important;
  padding-bottom: 2.5em;
}

.tool-content {
  padding: 0.5em;
}

.tool-not-found,
.tool-access-denied {
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  padding: 4em 2em;
  color: var(--textSecondary);
  text-align: center;
}

.tool-not-found i {
  font-size: 4em;
  opacity: 0.5;
  margin-bottom: 0.5em;
}

.tool-not-found h2 {
  margin: 0.5em 0;
  color: var(--textPrimary);
}

.access-denied-message {
  margin: 0.5em 0 1em;
}

.tools-close-button {
  align-self: flex-start;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 2.25em;
  height: 2.25em;
  margin: 0.5em 0 0 0.75em;
  padding: 0;
  border: none;
  border-radius: 50%;
  background: transparent;
  color: #546e7a;
  cursor: pointer;
}

.tools-close-button:hover,
.tools-close-button:focus-visible {
  color: var(--textPrimary);
  background: color-mix(in srgb, var(--surfaceSecondary) 75%, transparent);
}

.tools-wrapper--full {
  max-width: none;
  width: 100%;
  margin: 0;
  align-self: stretch;
  flex: 1;
  min-height: 0;
  display: flex;
  flex-direction: column;
}
</style>
