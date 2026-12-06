<template>
  <div class="card-content">
    <!-- Loading spinner overlay -->
    <div v-show="creating" class="loading-content">
      <LoadingSpinner size="small" />
      <p class="loading-text">{{ $t("prompts.operationInProgress") }}</p>
    </div>
    <div v-show="!creating">
      <!-- API Key Name Input -->
      <p>{{ $t('general.name') }}</p>
    <input v-focus class="input" type="text" v-model.trim="apiName"
      :placeholder="$t('api.keyNamePlaceholder')" />

    <!-- Duration Input -->
    <p>{{ $t('api.tokenDuration') }}</p>
    <div class="form-flex-group">
      <input
        class="input form-grow flat-right"
        v-model.number="duration"
        type="number"
        min="1"
        :placeholder="$t('api.durationNumberPlaceholder')"
      />
      <ExpandDropdown
        v-model="unit"
        class="flat-left form-compact form-dropdown"
        :options="unitOptions"
        :aria-label="$t('api.tokenDuration')"
      />
    </div>

    <!-- Customize Token Option -->
    <div class="settings-items">
      <ToggleSwitch
        v-model="customizeToken"
        :name="$t('api.customizeToken')"
        class="item"
        :description="$t('api.customizeTokenInfo')"
      />
    </div>

    <!-- Permissions Input (only shown when customizing) -->
    <div v-if="customizeToken">
      <p>{{ $t('api.permissionNote') }}</p>
      <div class="settings-items">
        <ToggleSwitch v-for="permission in Object.keys(localPerms)" :key="permission" class="item"
          v-model="localPerms[permission]" :name="permission" :disabled="!userPermissions[permission]" />
      </div>
    </div>
    </div>
  </div>

  <div class="card-actions">
    <button
      type="button"
      class="button button--flat button--blue"
      @click="createAPIKey"
      :title="$t('general.create')">
      {{ $t("general.create") }}
    </button>
  </div>
</template>

<script>
import { mutations } from "@/store/index.ts";
import { notify } from "@/notify/index.ts";
import { authApi } from "@/api/index.js";
import ToggleSwitch from "@/components/ui/controls/ToggleSwitch.vue";
import ExpandDropdown from "@/components/ui/controls/ExpandDropdown.vue";
import { eventBus } from "@/store/eventBus.ts";
import LoadingSpinner from "@/components/ui/feedback/LoadingSpinner.vue";

export default {
  name: "CreateAPI",
  data() {
    return {
      apiName: "",
      duration: 1,
      unit: "days",
      customizeToken: false, // false = minimal token (default), true = customizable/full token
      localPerms: {},
      creating: false,
    };
  },
  components: {
    ToggleSwitch,
    LoadingSpinner,
    ExpandDropdown,
  },
  props: {
    promptId: {
      type: [String, Number],
      default: null,
    },
    permissions: {
      type: Object,
      required: true,
    },
    userPermissions: {
      type: Object,
      required: true,
    },
  },
  watch: {
    // Watch prop and update localPerms when changes
    permissions: {
      immediate: true,
      handler(newVal) {
        this.localPerms = { ...newVal };
      }
    }
  },
  computed: {
    unitOptions() {
      return [
        { value: "days", label: this.$t("time.days") },
        { value: "months", label: this.$t("time.months") },
      ];
    },
    durationInDays() {
      // Calculate duration based on unit
      return this.unit === "days" ? this.duration : this.duration * 30; // assuming 30 days per month
    },
  },
  methods: {
    async createAPIKey() {
      this.creating = true;
      try {
        const params = {
          name: this.apiName,
          days: this.durationInDays,
        };

        if (this.customizeToken) {
          params.minimal = false;
          const permissionsString = Object.entries(this.localPerms)
            .filter(([, value]) => value)
            .map(([key]) => key)
            .join(",");
          if (permissionsString) {
            params.permissions = permissionsString;
          }
        } else {
          params.permissions = "minimal";
        }

        await authApi.createApiKey(params);
        // Emit event to refresh API keys list
        eventBus.emit('apiKeysChanged');
        notify.showSuccessToast(this.$t("api.createKeySuccess"));
        mutations.closeTopPrompt();
      } catch (_e) {
        notify.showError(this.$t("api.createKeyFailed"));
      } finally {
        this.creating = false;
      }
    },
  },
};
</script>
<style scoped>
.description {
  font-size: 0.9em;
  color: #666;
  margin-top: 0.5em;
}

.info-text {
  font-style: italic;
  color: #666;
  margin-top: 0.5em;
}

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
</style>