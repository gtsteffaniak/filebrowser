<template>
  <div class="card-content">
    <!-- Loading spinner overlay -->
    <div v-show="creating" class="loading-content">
      <LoadingSpinner size="small" />
      <p class="loading-text">{{ $t("prompts.operationInProgress") }}</p>
    </div>
    <div v-show="!creating">
      <p>{{ $t("files.newFolderMessage") }}</p>
      <div class="new-dir-input-row">
        <i class="primary-icons material-symbols file-type-icon" aria-hidden="true">folder</i>
        <input aria-label="New Folder Name" class="input" type="text" @keyup.enter="submit" v-model.trim="name"
          v-focus />
      </div>
    </div>
  </div>

  <div class="card-actions">
    <button
      type="button"
      class="button button--flat button--grey"
      @click="closeTopPrompt"
      :aria-label="$t('general.cancel')"
      :title="$t('general.cancel')"
      >
      {{ $t("general.cancel") }}
    </button>
    <button
      type="button"
      class="button button--flat" :aria-label="$t('general.create')"
      :title="$t('general.create')"
      :disabled="creating"
      @click="submit">
      {{ $t("general.create") }}
    </button>
  </div>
</template>
<script>
import { resourcesApi } from "@/api/index.js";
import { getters, mutations, state } from "@/store/index.ts"; // Import your custom store
import url from "@/utils/files/url.js";
import { notify } from "@/notify/index.ts";
import { goToItemNotificationButton } from "@/notify/notificationActions.js";
import LoadingSpinner from "@/components/ui/feedback/LoadingSpinner.vue";
export default {
  name: "new-dir",
  components: {
    LoadingSpinner,
  },
  props: {
    promptId: {
      type: [String, Number],
      default: null,
    },
    redirect: {
      type: Boolean,
      default: true,
    },
    base: {
      type: [String, Object, null],
      default: null,
    },
  },
  data() {
    return {
      name: "",
      creating: false,
    };
  },
  computed: {
    isFiles() {
      return getters.isFiles();
    },
    isListing() {
      return getters.isListing();
    },
    // Determine parent path and source based on prop
    parentInfo() {
      if (this.base) {
        if (typeof this.base === 'string') {
          return {
            path: this.base,
            source: state.req?.source || null,
          };
        } else if (typeof this.base === 'object' && this.base.path) {
          return {
            path: this.base.path,
            source: this.base.source || state.req?.source || null,
          };
        }
      }
      // Fallback to current path
      return {
        path: state.req?.path,
        source: state.req?.source || null,
      };
    },
    currentPromptName() {
      return getters.currentPromptName();
    },
  },
  watch: {
    currentPromptName(newName, oldName) {
      if (this.creating && oldName === "replace-rename" && newName !== "new-dir") {
        this.creating = false;
      }
    },
  },
  methods: {
    closeTopPrompt() {
      return mutations.closeTopPrompt();
    },
    async submit(event) {
      try {
        event.preventDefault();
        // Guard here (not in createDirectory) so the replace-rename
        // overwrite retry, which calls createDirectory directly, still works.
        if (this.creating || this.name === "") return;
        await this.createDirectory(false);
      } catch (error) {
        console.error(error);
      }
    },

    showNotification(source, newPath) {
      const buttonProps = {
        icon: "folder",
        buttons: [
          goToItemNotificationButton(
            this.$t("buttons.goToItem"),
            source,
            newPath,
            getters.isShare()
          ),
        ],
      };
      notify.showSuccess(this.$t("files.newFolderSuccess"), buttonProps);
    },

    async createDirectory(overwrite = false) {
      this.creating = true;
      try {
        const parentPath = this.parentInfo.path;
        const source = this.parentInfo.source;
        const newPath = `${url.joinPath(parentPath, this.name)}/`;

        if (getters.isShare()) {
          await resourcesApi.postPublic(state.shareInfo?.hash, newPath, "", overwrite, undefined, {}, true);
          state.pendingHighlight = { path: newPath, source: state.shareInfo?.hash };
          mutations.setReload(true);
          mutations.closeTopPrompt();
          this.creating = false;
          // Show notification for shares
          this.showNotification(state.shareInfo?.hash, newPath);
          return;
        }
        await resourcesApi.post(source, newPath, "", overwrite, undefined, {}, true);
        state.pendingHighlight = { path: newPath, source };
        mutations.setReload(true);
        mutations.closeTopPrompt();

        // Show notification
        this.showNotification(source, newPath);
        this.creating = false;
      } catch (error) {
        if (error.message === "conflict") {
          // Show replace-rename prompt for file/folder conflicts
          mutations.showPrompt({
            name: "replace-rename",
            pinned: true,
            confirm: async (event, option) => {
              event.preventDefault();
              try {
                if (option === "overwrite") {
                  await this.createDirectory(true); // Retry with overwrite
                } else if (option === "rename") {
                  // Add a suffix to make the name unique (max 100 attempts)
                  const originalName = this.name;
                  const maxAttempts = 100;
                  let success = false;
                  for (let counter = 1; counter <= maxAttempts && !success; counter++) {
                    try {
                      const newName = counter === 1 ? `${originalName} (1)` : `${originalName} (${counter})`;
                      const parentPath = this.parentInfo.path;
                      const source = this.parentInfo.source;
                      const newPath = `${url.joinPath(parentPath, newName)}/`;

                      if (getters.isShare()) {
                        await resourcesApi.postPublic(state.shareInfo?.hash, newPath, "", false, undefined, {}, true);
                        state.pendingHighlight = { path: newPath, source: state.shareInfo?.hash };
                        mutations.setReload(true);
                        mutations.closeTopPrompt(); // close conflict prompt
                        mutations.closeTopPrompt(); // close new dir prompt
                        success = true;
                        // Show notification for shares after rename
                        this.showNotification(state.shareInfo?.hash, newPath);
                        return;
                      }
                      await resourcesApi.post(source, newPath, "", false, undefined, {}, true);
                      state.pendingHighlight = { path: newPath, source };
                      mutations.setReload(true);
                      mutations.closeTopPrompt(); // close conflict prompt
                      mutations.closeTopPrompt(); // close new dir prompt
                      success = true;

                      // Show notification
                      this.showNotification(source, newPath);
                    } catch (renameError) {
                      if (renameError.message !== "conflict") {
                        throw renameError;
                      }
                    }
                  }
                  if (!success) {
                    throw new Error(`Could not find a unique name after ${maxAttempts} attempts`);
                  }
                }
              } catch (retryError) {
                console.error(retryError);
              } finally {
                this.creating = false;
              }
            },
          });
        } else {
          this.creating = false;
          throw error;
        }
      }
    },
  },
};
</script>

<style scoped>
.loading-content {
  text-align: center;
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 16px;
  padding-top: 2em;
}

.loading-text {
  padding: 1em;
  margin: 0;
  font-size: 1em;
  font-weight: 500;
}

.card-content {
  position: relative;
}

.new-dir-input-row {
  display: flex;
  align-items: center;
  gap: 0.5em;
}

.new-dir-input-row .input {
  flex: 1;
}

.file-type-icon {
  flex-shrink: 0;
}
</style>
