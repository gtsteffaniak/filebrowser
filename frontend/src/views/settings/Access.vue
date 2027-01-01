<template>
  <errors v-if="error" :errorCode="error.status" />
  <div class="card-title">
    <h2>{{ $t("general.access") }}</h2>
    <div v-if="sourceOptions.length" class="form-flex-group">
      <ExpandDropdown
        input-id="source-select"
        v-model="selectedSource"
        :options="sourceOptions"
        :aria-label="$t('general.source')"
        @update:model-value="onSourceChanged"
      />
    </div>
  </div>
  <div class="card-content full">
    <div class="settings-items">
      <ActivityViewerButton class="item" :href="activityViewerHref" />
      <ToggleSwitch
        class="item"
        :name="$t('access.createUserDir')"
        :description="$t('access.createUserDirHelp')"
        :model-value="createUserDir"
        :disabled="!selectedSource || homeSaving || !homeLoaded"
        @update:model-value="onCreateUserDirChange"
      />
      <div v-if="showLegacyScope" class="settings-number-input item">
        <div class="no-padding">
          <label for="default-user-scope">{{ $t("access.userFoldersLocation") }}</label>
          <HelpTooltipIcon :text="$t('access.defaultUserScopeHelp', { example: homeExample })" />
        </div>
        <div class="no-padding">
          <input
            id="default-user-scope"
            class="input"
            type="text"
            v-model="defaultUserScope"
            :disabled="true"
            :aria-disabled="true"
          />
        </div>
      </div>
    </div>
    <p v-if="catalogError" class="note">
      {{ catalogError }}
      <button type="button" class="button button--flat" @click="retryCatalog">{{ $t("general.retry") }}</button>
    </p>
    <p v-else-if="!catalogSources.length && !loading" class="note">{{ $t("access.noBindingsHelp") }}</p>
    <p v-else-if="sourceDefaultEnabled" class="note">{{ $t("access.defaultEnabledNote") }}</p>
    <settings-table
      :columns="bindingTableColumns"
      :items="bindingTableRows"
      item-key="id"
      default-sort-key="groupLabel"
      :aria-label="$t('access.sourceAccess')"
      :loading="loading"
      :add-aria-label="$t('access.addGroupToSource')"
      @add="addBinding"
    >
      <template #empty>
        <div class="empty-bindings">
          <p>{{ sourceDefaultEnabled ? $t("access.noBindingsDefaultEnabled") : $t("access.noBindings") }}</p>
          <p class="small">{{ sourceDefaultEnabled ? $t("access.noBindingsDefaultEnabledHelp") : $t("access.noBindingsHelp") }}</p>
        </div>
      </template>
      <template #cell-groupLabel="{ row }">
        <span class="binding-group-cell">
          {{ row.groupLabel }}
          <i
            v-if="row.lockedFromConfig"
            class="material-symbols"
            :title="row.lockMessage || $t('settings.lockedFromConfig')"
          >lock</i>
        </span>
      </template>
      <template #cell-actionsSummary="{ value }">{{ value }}</template>
      <template #cell-edit="{ row }">
        <button
          type="button"
          class="action"
          :disabled="!bindingsLoaded"
          @click="editBinding(row)"
          :aria-label="$t('general.edit')"
          :title="$t('general.edit')"
        >
          <i class="material-symbols">edit</i>
        </button>
      </template>
      <template #cell-delete="{ row }">
        <button
          type="button"
          class="action"
          :disabled="!bindingsLoaded || row.lockedFromConfig"
          @click="removeBinding(row)"
          :aria-label="$t('general.delete')"
          :title="row.lockedFromConfig ? (row.lockMessage || $t('settings.lockedFromConfig')) : $t('general.delete')"
        >
          <i class="material-symbols">delete</i>
        </button>
      </template>
    </settings-table>
    <SettingsItem
      :title="$t('access.pathRules')"
      :description="$t('access.pathRulesHelp')"
      :collapsable="true"
      :start-collapsed="false"
    >
    <settings-table
      :columns="accessTableColumns"
      :items="accessTableRows"
      item-key="path"
      default-sort-key="path"
      :aria-label="$t('access.pathRules')"
      :loading="rulesLoading"
      :add-aria-label="$t('access.rules')"
      @add="addAccess"
    >
      <template #cell-denyTotal="{ value }">{{ value || "-" }}</template>
      <template #cell-allowTotal="{ value }">{{ value || "-" }}</template>
      <template #cell-warning="{ row }">
        <i
          v-if="!row.rule.pathExists"
          class="material-symbols warning-icon"
          :title="$t('messages.pathNotFound')"
        >warning</i>
      </template>
      <template #cell-edit="{ row }">
        <button
          type="button"
          class="action"
          @click="editAccess(row.path)"
          :aria-label="$t('general.edit')"
          :title="$t('general.edit')"
        >
          <i class="material-symbols">edit</i>
        </button>
      </template>
    </settings-table>
    </SettingsItem>
  </div>
</template>

<script>
import {
  getSources, getSourceBindings, getSourceHome,
  patchSourceHome, deleteSourceBinding, getAllAccessRules
} from "@/api/access.ts";
import ToggleSwitch from "@/components/ui/controls/ToggleSwitch.vue";
import HelpTooltipIcon from "@/components/ui/tooltip/HelpTooltipIcon.vue";
import { state, mutations } from "@/store/index.ts";
import Errors from "@/views/Errors.vue";
import SettingsTable from "@/components/ui/Table.vue";
import SettingsItem from "@/components/settings/SettingsItem.vue";
import ExpandDropdown from "@/components/ui/controls/ExpandDropdown.vue";
import ActivityViewerButton from "@/components/settings/ActivityViewerButton.vue";
import { notify } from "@/notify/index.ts";
import { activityViewerPresets } from "@/utils/activity/activityViewerLink.ts";
import { eventBus } from "@/store/eventBus.ts";
export default {
  name: "accessSettings",
  components: {
    Errors,
    SettingsTable,
    SettingsItem,
    ExpandDropdown,
    ActivityViewerButton,
    ToggleSwitch,
    HelpTooltipIcon,
  },
  data: () => ({
    rules: {},
    accessPath: "",
    error: null,
    selectedSource: "",
    catalogSources: [],
    catalogError: "",
    bindings: [],
    bindingsLoaded: false,
    loadGen: 0,
    /** True until first catalog/bindings load completes. */
    loading: true,
    rulesLoading: true,
    createUserDir: false,
    defaultUserScope: "/",
    homeSaving: false,
    homeLoaded: false,
  }),
  async mounted() {
    await this.fetchCatalog();
    await Promise.all([this.fetchBindings(), this.fetchRules()]);
    eventBus.on('accessRulesChanged', this.fetchRules);
    eventBus.on('accessBindingsChanged', this.onBindingsChanged);
  },
  beforeUnmount() {
    eventBus.off('accessRulesChanged', this.fetchRules);
    eventBus.off('accessBindingsChanged', this.onBindingsChanged);
  },
  computed: {
    sourceOptions() {
      return this.catalogSources.map((source) => ({
        value: source.name,
        label: source.defaultEnabled
          ? this.$t("access.sourceAllUsersLabel", { name: source.name })
          : source.name,
      }));
    },
    sourceDefaultEnabled() {
      const selected = this.catalogSources.find((source) => source.name === this.selectedSource);
      return Boolean(selected?.defaultEnabled);
    },
    bindingTableRows() {
      return this.bindings.map((binding) => ({
        ...binding,
        id: binding.id || `${binding.group}:${binding.root}`,
        groupLabel: binding.origin && binding.origin !== "local"
          ? `${binding.group} (${binding.origin})`
          : binding.group,
        actionsSummary: this.formatActions(binding.actions),
      }));
    },
    showLegacyScope() {
      const value = (this.defaultUserScope || "/").replace(/\/+$/, "") || "/";
      return value !== "/";
    },
    bindingTableColumns() {
      return [
        { key: "groupLabel", label: this.$t("general.group"), sortable: true },
        { key: "root", label: this.$t("general.path"), sortable: true },
        { key: "actionsSummary", label: this.$t("general.permissions"), sortable: true },
        { key: "edit", label: this.$t("general.edit"), narrow: true, align: "right" },
        { key: "delete", label: this.$t("general.delete"), narrow: true, align: "right" },
      ];
    },
    accessTableRows() {
      return Object.entries(this.rules).map(([path, rule]) => ({
        path,
        rule,
        denyTotal:
          rule.deny.users.length + rule.deny.groups.length + (rule.denyAll ? 1 : 0),
        allowTotal: rule.allow.users.length + rule.allow.groups.length,
      }));
    },
    accessTableColumns() {
      return [
        { key: "path", label: this.$t("general.path"), sortable: true },
        {
          key: "denyTotal",
          label: this.$t("access.totalDenied"),
          sortable: true,
          sortFn: (a, b) => (a.denyTotal ?? 0) - (b.denyTotal ?? 0),
        },
        {
          key: "allowTotal",
          label: this.$t("access.totalAllowed"),
          sortable: true,
          sortFn: (a, b) => (a.allowTotal ?? 0) - (b.allowTotal ?? 0),
        },
        { key: "warning", label: "", narrow: true },
        {
          key: "edit",
          label: this.$t("general.edit"),
          narrow: true,
          align: "right",
        },
      ];
    },
    activityViewerHref() {
      return activityViewerPresets.access(this.selectedSource, "/");
    },
    homeExample() {
      return "/username";
    },
  },
  methods: {
    async retryCatalog() {
      this.catalogError = "";
      this.error = null;
      await this.fetchCatalog();
      if (this.catalogError || !this.selectedSource) {
        return;
      }
      await Promise.all([this.fetchBindings(), this.fetchRules()]);
    },
    async fetchCatalog() {
      const gen = ++this.loadGen;
      this.loading = true;
      this.catalogError = "";
      try {
        const catalog = await getSources();
        if (gen !== this.loadGen) {
          return;
        }
        this.catalogSources = catalog.sources || [];
        const names = this.catalogSources.map((s) => s.name);
        if (!names.includes(this.selectedSource)) {
          this.selectedSource = names.includes(state.sources.current)
            ? state.sources.current
            : names[0] || "";
        }
        void this.fetchHomeSettings();
      } catch (e) {
        if (gen !== this.loadGen) {
          return;
        }
        this.catalogSources = [];
        this.catalogError = e?.message || String(e);
        notify.showError(e);
      } finally {
        if (gen === this.loadGen) {
          this.loading = false;
        }
      }
    },
    async fetchBindings() {
      const source = this.selectedSource;
      const gen = this.loadGen;
      this.bindingsLoaded = false;
      if (!source) {
        this.bindings = [];
        return;
      }
      this.loading = true;
      try {
        const resp = await getSourceBindings(source);
        if (source !== this.selectedSource || gen !== this.loadGen) {
          return;
        }
        this.bindings = resp.bindings || [];
        this.bindingsLoaded = true;
      } catch (e) {
        if (source !== this.selectedSource || gen !== this.loadGen) {
          return;
        }
        this.bindings = [];
        this.error = e;
        notify.showError(e);
      } finally {
        if (source === this.selectedSource && gen === this.loadGen) {
          this.loading = false;
        }
      }
    },
    async onBindingsChanged() {
      await this.fetchCatalog();
      await this.fetchBindings();
    },
    onSourceChanged() {
      this.loadGen += 1;
      this.bindings = [];
      this.rules = {};
      this.bindingsLoaded = false;
      this.homeLoaded = false;
      void this.fetchHomeSettings();
      void this.fetchBindings();
      void this.fetchRules();
    },
    async fetchHomeSettings() {
      const source = this.selectedSource;
      this.homeLoaded = false;
      if (!source) {
        this.createUserDir = false;
        this.defaultUserScope = "/";
        return;
      }
      try {
        const home = await getSourceHome(source);
        if (source !== this.selectedSource) {
          return;
        }
        this.createUserDir = !!home.createUserDir;
        this.defaultUserScope = home.defaultUserScope || "/";
        this.homeLoaded = true;
      } catch (e) {
        if (source !== this.selectedSource) {
          return;
        }
        notify.showError(e);
      }
    },
    async onCreateUserDirChange(value) {
      this.createUserDir = !!value;
      await this.saveHomeSettings();
    },
    async saveHomeSettings() {
      const source = this.selectedSource;
      if (!source || this.homeSaving) {
        return;
      }
      this.homeSaving = true;
      try {
        const saved = await patchSourceHome(source, {
          createUserDir: this.createUserDir,
          defaultUserScope: this.defaultUserScope || "/",
        });
        if (source !== this.selectedSource) {
          return;
        }
        this.createUserDir = !!saved.createUserDir;
        this.defaultUserScope = saved.defaultUserScope || "/";
        const entry = this.catalogSources.find((s) => s.name === source);
        if (entry) {
          entry.createUserDir = this.createUserDir;
          entry.defaultUserScope = this.defaultUserScope;
        }
      } catch (e) {
        notify.showError(e);
        await this.fetchHomeSettings();
      } finally {
        this.homeSaving = false;
      }
    },
    formatActions(actions) {
      if (!actions) {
        return this.$t("access.browseOnly");
      }
      const labels = [];
      if (actions.read) labels.push(this.$t("general.readFiles"));
      if (actions.download) labels.push(this.$t("general.downloadFiles"));
      if (actions.create) labels.push(this.$t("general.createFiles"));
      if (actions.modify) labels.push(this.$t("general.editFiles"));
      if (actions.delete) labels.push(this.$t("general.deleteFiles"));
      return labels.length ? labels.join(", ") : this.$t("access.browseOnly");
    },
    addBinding() {
      mutations.showPrompt({
        name: "source-binding",
        props: {
          initialSource: this.selectedSource,
          suggestedGroup: this.selectedSource,
        },
      });
    },
    editBinding(row) {
      mutations.showPrompt({
        name: "source-binding",
        props: {
          initialSource: this.selectedSource,
          group: row.group,
          groupId: row.groupId,
          bindingId: row.id,
          origin: row.origin,
          root: row.root,
          actions: row.actions,
          lockedFromConfig: !!row.lockedFromConfig,
        },
      });
    },
    async removeBinding(row) {
      if (!window.confirm(this.$t("access.deleteBindingConfirm", { group: row.group }))) {
        return;
      }
      try {
        await deleteSourceBinding(this.selectedSource, row.group, row.id);
        eventBus.emit("accessBindingsChanged");
      } catch (e) {
        notify.showError(e);
      }
    },
    async fetchRules() {
      const source = this.selectedSource;
      if (!source) {
        this.rules = {};
        this.rulesLoading = false;
        return;
      }
      this.rulesLoading = true;
      this.error = null;
      this.accessPath = state.req.path || '/';
      try {
        const rules = await getAllAccessRules(source);
        if (source !== this.selectedSource) {
          return;
        }
        this.rules = rules;
      } catch (e) {
        if (source !== this.selectedSource) {
          return;
        }
        this.error = e;
      } finally {
        if (source === this.selectedSource) {
          this.rulesLoading = false;
        }
      }
    },
    addAccess() {
      mutations.showPrompt({
        name: "access",
        props: {
          sourceName: this.selectedSource,
          path: "/"
        }
      });
    },
    editAccess(path) {
      mutations.showPrompt({
        name: "access",
        props: {
          sourceName: this.selectedSource,
          path: path
        }
      });
    },
  },
};
</script>
<style scoped>
.card-title .form-flex-group {
  width: 100%;
  margin-bottom: 0.5em;
}

.card-content.full {
  display: flex;
  flex-direction: column;
  align-items: stretch;
  width: 100%;
  box-sizing: border-box;
}

.card-content.full :deep(.settings-group) {
  width: 100%;
  max-width: 100%;
  margin-bottom: 0.75rem;
  margin-top: 0.5em;
}

.card-content.full :deep(.settings-table-wrapper) {
  width: 100%;
  max-width: 100%;
  margin-top: 0.75rem;
  align-self: stretch;
}

.settings-items {
  width: 100%;
}

.settings-number-input {
  display: flex;
  align-items: center;
  justify-content: space-between;
  width: 100%;
  padding: 1em;
  gap: 1em;
}

.settings-number-input div {
  display: flex;
  align-items: center;
}

.settings-number-input .input {
  min-width: 12em;
}

.empty-bindings {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 0.5em;
  padding: 1em;
}

.binding-group-cell {
  display: inline-flex;
  align-items: center;
  gap: 0.35em;
}

.note,
.small {
  opacity: 0.8;
}
</style>
