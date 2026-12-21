<template>
  <div class="card-content">
    <ToolsAccessEditor
      embedded
      :prompt-shell="false"
      mode="user"
      :model-value="policyItems"
      :user-tool-access="toolAccess"
      :show-prompt-actions="false"
      @update:user-tool-access="onToolAccessChange"
    />
  </div>
  <div class="card-actions">
    <button
      type="button"
      class="button button--flat button--grey"
      @click="closeTopPrompt"
    >
      {{ $t("general.cancel") }}
    </button>
    <button
      type="button"
      class="button button--flat button--blue"
      @click="save"
    >
      {{ $t("general.save") }}
    </button>
  </div>
</template>

<script>
import { mutations, state } from "@/store/index.ts";
import { getToolAccessDefaults } from "@/api/settings.ts";
import ToolsAccessEditor from "@/components/tools/ToolsAccessEditor.vue";
import {
  getUserEditSession,
  subscribeUserEditSession,
  updateUserEditSession,
} from "@/utils/users/userEditSession.js";
import { normalizeUserToolAccess } from "@/utils/users/toolAccess.js";

export default {
  name: "user-edit-tools",
  components: {
    ToolsAccessEditor,
  },
  data() {
    return {
      /** @type {NonNullable<import("@/types/settings.ts").ToolAccessDefaults["items"]>} */
      defaultItems: [],
      session: null,
      sessionUnsubscribe: null,
    };
  },
  computed: {
    toolAccess() {
      const raw = this.session?.user?.toolAccess || {};
      return normalizeUserToolAccess(raw, this.policyItems);
    },
    policyItems() {
      if (this.defaultItems.length > 0) {
        return this.defaultItems;
      }
      return state.toolAccessDefaultsPolicy?.items || [];
    },
  },
  mounted() {
    this.session = getUserEditSession();
    this.sessionUnsubscribe = subscribeUserEditSession((session) => {
      this.session = session;
    });
    this.loadDefaults();
  },
  beforeUnmount() {
    if (this.sessionUnsubscribe) {
      this.sessionUnsubscribe();
      this.sessionUnsubscribe = null;
    }
  },
  methods: {
    async loadDefaults() {
      try {
        await mutations.syncToolAccessDefaultsPolicy();
        const data = await getToolAccessDefaults();
        this.defaultItems = Array.isArray(data?.items) ? data.items : [];
      } catch {
        this.defaultItems = [];
      }
    },
    onToolAccessChange(toolAccess) {
      if (!this.session?.user) {
        return;
      }
      updateUserEditSession({
        user: {
          ...this.session.user,
          toolAccess: normalizeUserToolAccess(toolAccess, this.policyItems),
        },
      });
    },
    closeTopPrompt() {
      mutations.closeTopPrompt();
    },
    save() {
      this.closeTopPrompt();
    },
  },
};
</script>
