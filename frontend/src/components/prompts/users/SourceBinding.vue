<template>
  <div class="card-content">
    <p>
      <label for="binding-source">{{ $t("general.source") }}</label>
      <ExpandDropdown
        input-id="binding-source"
        v-model="sourceName"
        :options="sourceOptions"
        :disabled="isEdit"
        :aria-label="$t('general.source')"
      />
    </p>
    <span class="members-label">{{ $t("access.selectGroup") }}</span>
    <p v-if="isEdit" class="note">{{ selectedGroup }}</p>
    <EntityPickerList
      v-else
      kind="group"
      :multiple="false"
      allow-create
      :lock-protected-groups="false"
      v-model="selectedGroups"
      :extra-options="groupExtras"
    />
    <span class="members-label">
      {{ membersLabel }}
      <HelpTooltipIcon
        v-if="!showMembers"
        :text="$t('access.administratorsMembersNote')"
      />
    </span>
    <EntityPickerList
      v-if="showMembers"
      kind="user"
      multiple
      v-model="selectedMembers"
      :extra-options="selectedMembers"
    />
    <span class="members-label">{{ $t("general.permissions") }}</span>
    <SourceFilePermissions
      :permissions="permissions"
      @changed="onPermissionChanged"
    />
  </div>
  <div class="card-actions">
    <button
      type="button"
      class="button button--flat button--grey"
      @click="closeTopPrompt"
      :aria-label="$t('general.cancel')"
    >
      {{ $t("general.cancel") }}
    </button>
    <button
      type="button"
      class="button button--flat"
      :disabled="!canSave"
      @click="submit"
      :aria-label="$t('general.save')"
    >
      {{ $t("general.save") }}
    </button>
  </div>
</template>

<script>
import { accessApi, settingsApi } from "@/api/index.js";
import { mutations } from "@/store/index.ts";
import { notify } from "@/notify/index.ts";
import { eventBus } from "@/store/eventBus.ts";
import EntityPickerList from "./EntityPickerList.vue";
import ExpandDropdown from "@/components/ui/controls/ExpandDropdown.vue";
import SourceFilePermissions from "@/components/settings/SourceFilePermissions.vue";
import HelpTooltipIcon from "@/components/ui/tooltip/HelpTooltipIcon.vue";

export default {
  name: "source-binding",
  components: { EntityPickerList, ExpandDropdown, SourceFilePermissions, HelpTooltipIcon },
  props: {
    promptId: { type: [String, Number], default: null },
    initialSource: { type: String, default: "" },
    suggestedGroup: { type: String, default: "" },
    group: { type: String, default: "" },
    actions: { type: Object, default: null },
    members: { type: Array, default: () => [] },
  },
  data() {
    return {
      sourceName: this.initialSource,
      selectedGroups: this.group ? [this.group] : this.suggestedGroup ? [this.suggestedGroup] : [],
      selectedMembers: [...this.members],
      permissions: {
        view: !!this.actions?.read,
        download: !!this.actions?.download,
        create: !!this.actions?.create,
        modify: !!this.actions?.modify,
        delete: !!this.actions?.delete,
      },
      catalogSources: [],
      saving: false,
      membersLoading: false,
    };
  },
  computed: {
    isEdit() {
      return !!this.group;
    },
    sourceOptions() {
      return this.catalogSources.map((source) => ({
        value: source.name,
        label: source.name,
      }));
    },
    groupExtras() {
      const extras = ["Administrators"];
      if (this.suggestedGroup) {
        extras.push(this.suggestedGroup);
      }
      if (this.group) {
        extras.push(this.group);
      }
      return extras;
    },
    selectedGroup() {
      return this.selectedGroups[0] || "";
    },
    showMembers() {
      return !this.isEdit && this.selectedGroup !== "Administrators";
    },
    membersLabel() {
      return `${this.$t("access.groupMembers")} (${this.selectedMembers.length})`;
    },
    canSave() {
      return !!this.sourceName && !!this.selectedGroup && !this.saving && !this.membersLoading;
    },
  },
  watch: {
    selectedGroup: {
      immediate: true,
      async handler(name) {
        if (!name || name === "Administrators" || this.isEdit) {
          this.membersLoading = false;
          return;
        }
        const requested = name;
        this.membersLoading = true;
        try {
          const data = await accessApi.getGroupsWithMembers();
          if (this.selectedGroup !== requested) {
            return;
          }
          const list = data?.members?.[name];
          this.selectedMembers = Array.isArray(list) ? [...list] : [];
        } catch {
          if (this.selectedGroup !== requested) {
            return;
          }
        } finally {
          if (this.selectedGroup === requested) {
            this.membersLoading = false;
          }
        }
      },
    },
  },
  async mounted() {
    try {
      const catalog = await accessApi.getSources();
      this.catalogSources = catalog.sources || [];
      if (!this.sourceName && this.catalogSources.length) {
        this.sourceName = this.catalogSources[0].name;
      }
    } catch (e) {
      notify.showError(e);
    }
  },
  methods: {
    closeTopPrompt() {
      mutations.closeTopPrompt(this.promptId ?? undefined);
    },
    onPermissionChanged({ key, value }) {
      this.permissions = { ...this.permissions, [key]: value };
    },
    async submit() {
      if (!this.canSave || this.saving) {
        return;
      }
      this.saving = true;
      try {
        const body = {
          group: this.selectedGroup,
          root: "/",
          actions: {
            read: !!this.permissions.view,
            download: !!this.permissions.download,
            create: !!this.permissions.create,
            modify: !!this.permissions.modify,
            delete: !!this.permissions.delete,
          },
        };
        if (this.showMembers && !this.isEdit) {
          body.members = this.selectedMembers;
        }
        await accessApi.putSourceBinding(this.sourceName, body);
        eventBus.emit("accessBindingsChanged");
        eventBus.emit("groupsChanged");
        try {
          const sourceinfo = await settingsApi.sources();
          mutations.updateSourceInfo(sourceinfo);
        } catch {
          // Browse catalog may still be empty if this admin is not in the bound group.
        }
        mutations.closeTopPrompt(this.promptId ?? undefined);
      } catch (e) {
        notify.showError(e);
      } finally {
        this.saving = false;
      }
    },
  },
};
</script>

<style scoped>
.members-label {
  display: flex;
  align-items: center;
  gap: 0.25em;
  margin-bottom: 0.5em;
}
.note {
  opacity: 0.8;
  margin-bottom: 1em;
}
</style>
