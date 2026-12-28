<template>
  <div class="settings-items source-file-permissions">
    <ToggleSwitch
      class="item"
      :modelValue="permissions.view"
      @update:model-value="(v) => setPermission('view', v)"
      :enforceable="enforceable"
      :enforced="!!enforcedPermissions.view"
      @update:enforced="(v) => $emit('enforced-change', { field: 'view', value: v })"
      :disabled="isValueDisabled('view')"
      :value-tooltip="configLockTooltip('view')"
      :name="viewPermissionName"
    />
    <ToggleSwitch
      class="item"
      :modelValue="permissions.download"
      @update:model-value="(v) => setPermission('download', v)"
      :enforceable="enforceable"
      :enforced="!!enforcedPermissions.download"
      @update:enforced="(v) => $emit('enforced-change', { field: 'download', value: v })"
      :disabled="isValueDisabled('download')"
      :value-tooltip="configLockTooltip('download')"
      :name="downloadPermissionName"
    />
    <ToggleSwitch
      class="item"
      :modelValue="permissions.modify"
      @update:model-value="(v) => setPermission('modify', v)"
      :enforceable="enforceable"
      :enforced="!!enforcedPermissions.modify"
      @update:enforced="(v) => $emit('enforced-change', { field: 'modify', value: v })"
      :disabled="isValueDisabled('modify')"
      :value-tooltip="configLockTooltip('modify')"
      :name="modifyPermissionName"
    />
    <ToggleSwitch
      class="item"
      :modelValue="permissions.create"
      @update:model-value="(v) => setPermission('create', v)"
      :enforceable="enforceable"
      :enforced="!!enforcedPermissions.create"
      @update:enforced="(v) => $emit('enforced-change', { field: 'create', value: v })"
      :disabled="isValueDisabled('create')"
      :value-tooltip="configLockTooltip('create')"
      :name="createPermissionName"
    />
    <ToggleSwitch
      class="item"
      :modelValue="permissions.delete"
      @update:model-value="(v) => setPermission('delete', v)"
      :enforceable="enforceable"
      :enforced="!!enforcedPermissions.delete"
      @update:enforced="(v) => $emit('enforced-change', { field: 'delete', value: v })"
      :disabled="isValueDisabled('delete')"
      :value-tooltip="configLockTooltip('delete')"
      :name="deletePermissionName"
    />
  </div>
</template>

<script>
import ToggleSwitch from "@/components/ui/controls/ToggleSwitch.vue";

export default {
  name: "source-file-permissions",
  emits: {
    changed: (change) => typeof change?.key === "string",
    "enforced-change": (change) => typeof change?.field === "string",
  },
  props: {
    permissions: {
      type: Object,
      required: true,
    },
    enforceable: {
      type: Boolean,
      default: false,
    },
    enforcedPermissions: {
      type: Object,
      default: () => ({}),
    },
    configLockedPaths: {
      type: Array,
      default: () => [],
    },
    readOnly: {
      type: Boolean,
      default: false,
    },
  },
  components: {
    ToggleSwitch,
  },
  data() {
    return {
      emitChanges: false,
    };
  },
  async mounted() {
    await this.$nextTick();
    this.emitChanges = true;
  },
  methods: {
    isConfigLocked(flag) {
      return this.configLockedPaths.includes(`defaultPermissions.${flag}`);
    },
    isEnforced(flag) {
      switch (flag) {
        case "view":
          return !!this.enforcedPermissions.view;
        case "download":
          return !!this.enforcedPermissions.download;
        case "modify":
          return !!this.enforcedPermissions.modify;
        case "create":
          return !!this.enforcedPermissions.create;
        case "delete":
          return !!this.enforcedPermissions.delete;
        default:
          return false;
      }
    },
    isValueDisabled(flag) {
      return this.readOnly || this.isEnforced(flag) || this.isConfigLocked(flag);
    },
    configLockTooltip(flag) {
      if (this.isConfigLocked(flag)) {
        return this.$t("settings.lockedFromConfig");
      }
      return "";
    },
    setPermission(key, value) {
      const current = this.permissionValue(key);
      if (current === undefined || current === value) {
        return;
      }
      if (this.emitChanges) {
        this.$emit("changed", { key, value });
      }
    },
    permissionValue(key) {
      switch (key) {
        case "view":
          return this.permissions.view;
        case "download":
          return this.permissions.download;
        case "modify":
          return this.permissions.modify;
        case "create":
          return this.permissions.create;
        case "delete":
          return this.permissions.delete;
        default:
          return undefined;
      }
    },
  },
  computed: {
    viewPermissionName() {
      return this.$t("general.readFiles");
    },
    downloadPermissionName() {
      return this.$t("general.downloadFiles");
    },
    modifyPermissionName() {
      return this.$t("general.editFiles");
    },
    createPermissionName() {
      return this.$t("general.createFiles");
    },
    deletePermissionName() {
      return this.$t("general.deleteFiles");
    },
  },
};
</script>

<style scoped>
.source-file-permissions {
  margin-top: 0.5em;
  padding-left: 0.5em;
}
</style>
