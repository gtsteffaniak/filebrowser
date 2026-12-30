<template>
  <div class="card-content">
    <!-- Warning banner for missing path when editing a share -->
    <div v-if="!pathExists && isEditMode && !isEditingPath" class="warning-banner">
      <i class="material-symbols">warning</i>
      <span>{{ $t("messages.pathNotFoundMessage") }}</span>
      <button
        type="button"
        class="button button--flat button--blue"
        @click="startPathReassignment"
      >
        {{ $t("messages.reassignPath") }}
      </button>
    </div>

    <div v-if="isEditingPath">
      <file-list @update:selected="updateTempPath" :browse-source="displaySource"></file-list>
      <div class="card-actions">
        <button
          type="button"
          class="button button--flat"
          @click="cancelPathChange"
          :aria-label="$t('general.cancel')"
          :title="$t('general.cancel')"
        >
          {{ $t("general.cancel") }}
        </button>
        <button
          type="button"
          class="button button--flat button--blue"
          @click="confirmPathChange"
          :aria-label="$t('general.ok')"
          :title="$t('general.ok')"
        >
          {{ $t("general.ok") }}
        </button>
      </div>
    </div>

    <div v-else>
      <div v-if="isFiles" aria-label="share-path" class="searchContext button"> {{ $t('general.path', { suffix: ':' }) }} {{
        displayPath }}</div>
      <div v-else>
        <a :href="link.sourceURL" class="button button--block">
          {{ $t('buttons.goToSource') }}
        </a>
      </div>
      <p> {{ $t('share.notice') }} </p>
      <p v-if="sourceReadOnly" class="read-only-notice">{{ $t('share.readOnlySourceNotice') }}</p>

      <div class="settings-items">
        <ActivityViewerButton
          v-if="!isEditingPath"
          :href="activityViewerHref"
        />
      </div>
      <div v-if="listing">
        <settings-table
          :columns="sharePromptTableColumns"
          :items="links"
          item-key="hash"
          :aria-label="shareManagementLabel()"
          :loading="linksLoading"
        >
          <template #cell-expire="{ row }">
            <template v-if="row.expire === 0">{{ $t("general.permanent") }}</template>
            <template v-else>{{ humanTime(row.expire) }}</template>
          </template>
          <template #cell-editShare="{ row }">
            <button
              type="button"
              class="action"
              @click="editLink(row)"
              :aria-label="$t('general.edit')"
              :title="$t('general.edit')"
            >
              <i class="material-symbols">edit</i>
            </button>
          </template>
          <template #cell-copyShare="{ row }">
            <button
              type="button"
              class="action"
              @click.stop="copyToClipboard(row.shareURL)"
              :aria-label="$t('buttons.copyToClipboard')"
              :title="$t('buttons.copyToClipboard')"
            >
              <i class="material-symbols">content_paste</i>
            </button>
          </template>
          <template #cell-downloadShare="{ row }">
            <button
              type="button"
              :disabled="row.shareType === 'upload'"
              class="action"
              v-if="row.downloadURL"
              @click.stop="copyToClipboard(row.downloadURL)"
              :aria-label="$t('buttons.copyDownloadLinkToClipboard')"
              :title="$t('buttons.copyDownloadLinkToClipboard')"
            >
              <i class="material-symbols">content_paste_go</i>
            </button>
          </template>
          <template #cell-deleteShare="{ row }">
            <button
              type="button"
              class="action"
              @click="deleteLink($event, row)"
              :aria-label="$t('general.delete')"
              :title="$t('general.delete')"
            >
              <i class="material-symbols">delete</i>
            </button>
          </template>
        </settings-table>
      </div>
      <div v-else>
        <p>
          {{ $t("files.duration") }}
          <HelpTooltipIcon :text="$t('share.shareDurationDescription')" />
        </p>
        <div class="form-flex-group">
          <input class="form-grow input flat-right" v-focus type="number" max="2147483647" min="0"
            @keyup.enter="submit" v-model.trim="time" />
          <ExpandDropdown
            v-model="unit"
            class="flat-left form-compact form-dropdown"
            :options="timeUnitOptions"
            :aria-label="timeUnitLabel()"
          />
        </div>
        <p>
          {{ $t("prompts.optionalPassword") }}
          <HelpTooltipIcon :text="$t('share.passwordDescription')" />
        </p>
        <div v-if="hasExistingPassword && !isChangingPassword" class="password-change-section">
          <button
            type="button"
            class="button button--flat button--blue"
            @click="isChangingPassword = true; showPassword = false" style="width: 100%;"
          >
            <i class="material-symbols">lock_reset</i>
            {{ $t("general.change") }}
          </button>
        </div>
        <div v-else class="form-flex-group">
          <input
            class="input form-grow flat-right"
            :type="showPassword ? 'text' : 'password'"
            autocomplete="new-password"
            v-model.trim="password"
          />
          <button
            type="button"
            class="button form-button flat-left"
            @click="showPassword = !showPassword"
            :aria-label="showPassword ? $t('general.hide') : $t('general.show')"
            :title="showPassword ? $t('general.hide') : $t('general.show')"
            :aria-pressed="showPassword"
          >
            <i class="material-symbols">{{ showPassword ? 'visibility_off' : 'visibility' }}</i>
          </button>
        </div>
        <ShareOptionsForm
          v-model="shareForm"
          :advanced-expanded="!!(link?.customHash || editingLink?.customHash)"
          :enforced="shareEnforced"
          :read-only-source="sourceReadOnly"
          :show-quota-usage="showShareQuotaUsage"
          :quota-used-bytes="quotaUsedBytes"
          :quota-reserved-bytes="quotaReservedBytes"
          @customize-sidebar-links="openSidebarLinksCustomization"
          @pick-banner="openBannerPicker"
          @pick-favicon="openFaviconPicker"
        >
          <template #advanced-start>
            <div class="custom-hash-field">
              <p>
                {{ $t("share.customHash") }}
                <HelpTooltipIcon :text="$t('share.customHashDescription')" />
              </p>
              <div v-if="customHash && canSetCustomHash" class="warning-banner custom-hash-warning">
                <i class="material-symbols">warning</i>
                <span>{{ $t('share.customHashWarning') }}</span>
              </div>
              <input class="input" :class="{ 'form-invalid': canSetCustomHash && customHash && !customHashValid }" type="text"
                autocomplete="off" maxlength="512" aria-label="Custom-Share-URL" :disabled="!canSetCustomHash"
                :placeholder="$t('share.customHashPlaceholder')" v-model.trim="customHash" />
              <p v-if="canSetCustomHash && customHash && !customHashValid" class="read-only-notice">{{ $t('share.customHashInvalid') }}</p>
            </div>
          </template>
        </ShareOptionsForm>
      </div>
    </div>
  </div>

  <div v-if="!isEditingPath" class="card-actions">
    <button
      type="button"
      v-if="listing"
      class="button button--flat button--blue"
      @click="() => switchListing()"
      :aria-label="$t('general.new')"
      :title="$t('general.new')"
    >
      {{ $t("general.new") }}
    </button>
    <button
      type="button"
      v-if="!listing"
      class="button button--flat button--blue"
      @click="submit"
      aria-label="Share-Confirm"
      :title="$t('general.share')"
    >
      {{ $t("general.share") }}
    </button>
  </div>
</template>
<script>
import { notify } from "@/notify/index.ts";
import { state, getters, mutations } from "@/store/index.ts";
import { shareApi } from "@/api/index.js";
import { copyToClipboard } from "@/utils/browser/clipboard.ts";
import { fromNowSeconds } from "@/utils/listing/moment.ts";
import { buildItemUrl } from "@/utils/files/url.ts";
import HelpTooltipIcon from "@/components/ui/tooltip/HelpTooltipIcon.vue";
import SettingsTable from "@/components/ui/Table.vue";
import ActivityViewerButton from "@/components/settings/ActivityViewerButton.vue";
import ShareOptionsForm from "@/components/share/ShareOptionsForm.vue";
import { activityViewerPresets } from "@/utils/activity/activityViewerLink.ts";
import FileList from "@/components/files/listing/FileList.vue";
import { eventBus } from "@/store/eventBus.ts";
import {
  bytesFromCustomAmount,
  customAmountFromBytes,
} from "@/utils/users/quotaUnits.ts";
import { applyShareDefaultsToForm } from "@/utils/users/shareDefaultsForm.ts";
import ExpandDropdown from "@/components/ui/controls/ExpandDropdown.vue";
//import ViewMode from "@/components/settings/ViewMode.vue";

export default {
  name: "share",
  components: {
    HelpTooltipIcon,
    SettingsTable,
    FileList,
    ExpandDropdown,
    ActivityViewerButton,
    ShareOptionsForm,
    //ViewMode,
  },
  props: {
    promptId: {
      type: [String, Number],
      default: null,
    },
    editing: {
      type: Boolean,
      default: false,
    },
    link: {
      type: Object,
      default: () => ({}),
    },
    item: {
      type: Object,
      default: () => ({
        path: "",
        source: "",
        isDir: false,
        type: "",
      }),
    },
  },
  data() {
    return {
      time: "",
      unit: "hours",
      /** @type {Share[]} */
      links: [],
      password: "",
      customHash: "",
      originalCustomHash: "",
      pendingRefresh: false,
      listing: true,
      allowModify: false,
      disableDownload: false,
      allowDelete: false,
      allowCreate: false,
      allowReplacements: false,
      downloadsLimit: "",
      perUserDownloadLimit: false,
      shareTheme: "",
      disableAnonymous: false,
      maxBandwidth: "",
      disableFileViewer: false,
      disableThumbnails: false,
      showHidden: false,
      hideFileExt: "",
      enableAllowedUsernames: false,
      allowedUsernames: "",
      keepAfterExpiration: false,
      themeColor: "",
      banner: "",
      title: "",
      description: "",
      favicon: "",
      quickDownload: false,
      disableNavButtons: false,
      disableShareCard: false,
      disableSidebar: false,
      enforceDarkLightMode: "default",
      viewMode: "normal",
      enableOnlyOffice: false,
      shareType: "normal",
      disableLoginOption: false,
      sidebarLinks: [],
      quotaEnabled: false,
      quotaCustomAmount: 10,
      quotaCustomUnit: "gb",
      quotaUsedBytes: 0,
      quotaReservedBytes: 0,
      /** @type {Share | null} */
      editingLink: null,
      isEditingPath: false,
      isReassigningPath: false,
      tempPath: "",
      tempSource: "",
      savedPath: null,
      pathExists: true,
      isChangingPassword: false,
      showPassword: false,
      /** Set while a pathPicker for banner/favicon is open; cleared on select/cancel. */
      pendingBannerFaviconContextId: null,
      filePickerField: null, // 'banner' or 'favicon'
      /** True while fetching existing shares for the path (create flow); table uses its placeholder spinner. */
      linksLoading: true,
      //viewMode: "normal",
    };
  },
  created() {
    if (this.isEditMode) {
      this.linksLoading = false;
    }
  },
  computed: {
    quotaLimitBytes() {
      if (!this.quotaEnabled) return 0;
      return bytesFromCustomAmount(this.quotaCustomAmount, this.quotaCustomUnit);
    },
    shareEnforced() {
      return state.shareDefaultsPolicy?.enforced || {};
    },
    showShareQuotaUsage() {
      return (this.isEditMode || !!this.editingLink) && this.quotaLimitBytes > 0;
    },
    shareForm: {
      get() {
        return {
          shareType: this.shareType,
          allowModify: this.allowModify,
          allowCreate: this.allowCreate,
          allowDelete: this.allowDelete,
          allowReplacements: this.allowReplacements,
          shareTheme: this.shareTheme,
          viewMode: this.viewMode,
          disableDownload: this.disableDownload,
          disableFileViewer: this.disableFileViewer,
          quickDownload: this.quickDownload,
          disableAnonymous: this.disableAnonymous,
          enableAllowedUsernames: this.enableAllowedUsernames,
          allowedUsernames: this.allowedUsernames,
          enableOnlyOffice: this.enableOnlyOffice,
          enforceDarkLightMode: this.enforceDarkLightMode,
          keepAfterExpiration: this.keepAfterExpiration,
          disableThumbnails: this.disableThumbnails,
          showHidden: this.showHidden,
          hideFileExt: this.hideFileExt,
          hideNavButtons: this.disableNavButtons,
          disableShareCard: this.disableShareCard,
          disableSidebar: this.disableSidebar,
          perUserDownloadLimit: this.perUserDownloadLimit,
          disableLoginOption: this.disableLoginOption,
          downloadsLimit: this.downloadsLimit,
          maxBandwidth: this.maxBandwidth,
          quotaEnabled: this.quotaEnabled,
          quotaCustomAmount: this.quotaCustomAmount,
          quotaCustomUnit: this.quotaCustomUnit,
          themeColor: this.themeColor,
          title: this.title,
          description: this.description,
          banner: this.banner,
          favicon: this.favicon,
          sidebarLinks: this.sidebarLinks,
        };
      },
      set(form) {
        this.shareType = form.shareType;
        this.allowModify = form.allowModify;
        this.allowCreate = form.allowCreate;
        this.allowDelete = form.allowDelete;
        this.allowReplacements = form.allowReplacements;
        this.shareTheme = form.shareTheme;
        this.viewMode = form.viewMode;
        this.disableDownload = form.disableDownload;
        this.disableFileViewer = form.disableFileViewer;
        this.quickDownload = form.quickDownload;
        this.disableAnonymous = form.disableAnonymous;
        this.enableAllowedUsernames = form.enableAllowedUsernames;
        this.allowedUsernames = form.allowedUsernames;
        this.enableOnlyOffice = form.enableOnlyOffice;
        this.enforceDarkLightMode = form.enforceDarkLightMode;
        this.keepAfterExpiration = form.keepAfterExpiration;
        this.disableThumbnails = form.disableThumbnails;
        this.showHidden = form.showHidden;
        this.hideFileExt = form.hideFileExt;
        this.disableNavButtons = form.hideNavButtons;
        this.disableShareCard = form.disableShareCard;
        this.disableSidebar = form.disableSidebar;
        this.perUserDownloadLimit = form.perUserDownloadLimit;
        this.disableLoginOption = form.disableLoginOption;
        this.downloadsLimit = form.downloadsLimit;
        this.maxBandwidth = form.maxBandwidth;
        this.quotaEnabled = form.quotaEnabled;
        this.quotaCustomAmount = form.quotaCustomAmount;
        this.quotaCustomUnit = form.quotaCustomUnit;
        this.themeColor = form.themeColor;
        this.title = form.title;
        this.description = form.description;
        this.banner = form.banner;
        this.favicon = form.favicon;
        this.sidebarLinks = form.sidebarLinks;
      },
    },
    displayPath() {
      // When editing, use the link's path; otherwise use the item's path
      if (this.savedPath !== null) return this.savedPath;
      return this.isEditMode ? this.link.path : this.item.path;
    },
    displaySource() {
      // When editing, use the link's source; otherwise use the item's source
      return this.isEditMode ? this.link.source : this.item.source;
    },
    activityViewerHref() {
      if (this.isEditMode && this.link?.hash) {
        return activityViewerPresets.shareHash(this.link.hash);
      }
      if (this.editingLink?.hash) {
        return activityViewerPresets.shareHash(this.editingLink.hash);
      }
      if (this.displaySource) {
        return activityViewerPresets.sharePath(this.displaySource, this.displayPath);
      }
      return activityViewerPresets.shares();
    },
    sourceReadOnly() {
      const info = state.sources.info?.[this.displaySource];
      return info?.readOnly === true;
    },
    timeUnitOptions() {
      return [
        { value: "minutes", label: this.$t("time.minutes") },
        { value: "hours", label: this.$t("time.hours") },
        { value: "days", label: this.$t("time.days") },
      ];
    },
    req() {
      return /** @type {FilebrowserRequest} */ (/** @type {unknown} */ (state.req));
    },
    selected() {
      return /** @type {(number | FilebrowserFile)[]} */ (state.selected);
    },
    selectedCount() {
      return state.selected.length; // Compute selectedCount directly from state
    },
    isListing() {
      return getters.isListing(); // Access getter directly from the store
    },
    isFiles() {
      return getters.isFiles(); // Access getter directly from the store
    },
    sharePromptTableColumns() {
      return [
        {
          key: "hash",
          label: this.$t("general.hash"),
          sortable: true,
          align: "center",
        },
        {
          key: "expire",
          label: this.$t("general.expiration"),
          sortable: true,
          sortFn: (a, b) => (a.expire ?? 0) - (b.expire ?? 0),
          align: "center",
        },
        { key: "editShare", label: "", narrow: true, align: "center" },
        { key: "copyShare", label: "", narrow: true, align: "center" },
        { key: "downloadShare", label: "", narrow: true, align: "center" },
        { key: "deleteShare", label: "", narrow: true, align: "center" },
      ];
    },
    url() {
      if (state.isSearchActive) {
        const file = /** @type {FilebrowserFile} */ (this.selected[0]);
        return buildItemUrl(file.source, file.path);
      }
      if (!this.isListing) {
        return this.req.path;
      }
      if (this.selectedCount !== 1) {
        // selecting current view image
        return this.req.path;
      }
      const index = /** @type {number} */ (this.selected[0]);
      const item = this.req.items.at(index);
      if (!item) return this.req.path;
      return buildItemUrl(item.source, item.path);
    },
    isEditMode() {
      return this.editing && this.link && Object.keys(this.link).length > 0;
    },
    hasExistingPassword() {
      // Check if we're editing a link and it has a password
      const currentLink = this.isEditMode ? this.link : this.editingLink;
      return currentLink?.hasPassword;
    },
    canSetCustomHash() {
      return !!state.user?.allowCustomShareURL;
    },
    customHashValid() {
      return /^[A-Z0-9_-]{16,512}$/i.test(this.customHash);
    },
  },
  watch: {
    link() {
      this.savedPath = null;
      this.showPassword = false;
    },
    listing(isListing) {
      this.showPassword = false;
      if (!isListing) {
        this.password = "";
        this.isChangingPassword = false;
      }
    },
    shareType(newType) {
      if (this.sourceReadOnly && newType === 'upload') {
        this.shareType = 'normal';
        return;
      }
      if (newType === 'upload') {
        this.description = this.$t("share.descriptionUploadDefault");
      } else {
        this.description = this.$t("share.descriptionDefault");
      }
    },
    sourceReadOnly: {
      immediate: true,
      handler(readOnly) {
        if (readOnly) {
          this.applyReadOnlyConstraints();
        }
      },
    },
    isEditMode: {
      immediate: true,
      handler(isEditMode) {
        if (isEditMode) {
          this.listing = false;
          // Check if path exists
          this.pathExists = this.link.pathExists !== false;
          this.time = this.link.expire
            ? String(Math.round((new Date(this.link.expire * 1000).getTime() - Date.now()) / 3600000))
            : "0";
          this.unit = "hours";
          this.password = "";
          this.isChangingPassword = false;
          this.showPassword = false;
          this.disableDownload = this.link.disableDownload || false;
          this.allowModify = this.link.allowModify || false;
          this.allowDelete = this.link.allowDelete || false;
          this.allowCreate = this.link.allowCreate || false;
          this.allowReplacements = this.link.allowReplacements || false;
          this.downloadsLimit = this.link.downloadsLimit ? String(this.link.downloadsLimit) : "";
          this.perUserDownloadLimit = this.link.perUserDownloadLimit || false;
          this.maxBandwidth = this.link.maxBandwidth ? String(this.link.maxBandwidth) : "";
          this.shareTheme = this.link.shareTheme === "default" ? "" : (this.link.shareTheme || "");
          this.disableAnonymous = this.link.disableAnonymous || false;
          this.disableThumbnails = this.link.disableThumbnails || false;
          this.disableFileViewer = this.link.disableFileViewer || false;
          this.showHidden = this.link.showHidden || false;
          this.hideFileExt = this.link.hideFileExt || "";
          this.enableAllowedUsernames = Array.isArray(this.link.allowedUsernames) && this.link.allowedUsernames.length > 0;
          this.allowedUsernames = this.enableAllowedUsernames ? this.link.allowedUsernames.join(", ") : "";
          this.keepAfterExpiration = this.link.keepAfterExpiration || false;
          this.themeColor = this.link.themeColor || "";
          this.banner = this.link.banner || "";
          this.title = this.link.title || "";
          this.description = this.link.description || "";
          this.favicon = this.link.favicon || "";
          this.quickDownload = this.link.quickDownload || false;
          this.disableNavButtons = this.link.hideNavButtons || false;
          this.disableShareCard = this.link.disableShareCard || false;
          this.disableSidebar = this.link.disableSidebar || false;
          this.enforceDarkLightMode = this.link.enforceDarkLightMode || "default";
          this.viewMode = this.link.viewMode || "normal";
          this.enableOnlyOffice = this.link.enableOnlyOffice || false;
          this.shareType = this.link.shareType || "normal";
          this.disableLoginOption = this.link.disableLoginOption || false;
          this.applyQuotaFromLink(this.link);
          this.customHash = this.link.customHash || "";
          this.originalCustomHash = this.customHash;
          this.sidebarLinks = Array.isArray(this.link.sidebarLinks) ? [...this.link.sidebarLinks] : [];
          //this.viewMode = this.link.viewMode || "normal";
          if (this.sourceReadOnly) {
            this.applyReadOnlyConstraints();
          }
        }
      },
    },
  },
  async beforeMount() {
    if (this.isEditMode) {
      this.linksLoading = false;
      return;
    }
    this.linksLoading = true;
    try {
      const links = await shareApi.get(this.item.path, this.item.source);
      this.links = links;
    } catch (err) {
      console.error(err);
      return;
    } finally {
      this.linksLoading = false;
    }
    this.sort();

    if (this.links.length === 0) {
      this.listing = false;
      // Set default sidebar links for new shares
      this.setDefaultSidebarLinks();
      this.populateDefaults();
    }
  },
  mounted() {
    // Listen for sidebar links updates from the SidebarLinks prompt
    eventBus.on('shareSidebarLinksUpdated', this.handleSidebarLinksUpdate);
    eventBus.on('pathSelected', this.onBannerFaviconPathSelected);
    eventBus.on('pathPickerCancelled', this.onBannerFaviconPathPickerCancelled);
  },
  beforeUnmount() {
    // Clean up event listeners
    eventBus.off('shareSidebarLinksUpdated', this.handleSidebarLinksUpdate);
    eventBus.off('pathSelected', this.onBannerFaviconPathSelected);
    eventBus.off('pathPickerCancelled', this.onBannerFaviconPathPickerCancelled);
  },
  methods: {
    applyQuotaFromLink(link) {
      const limit = link?.quotaLimitBytes || 0;
      this.quotaEnabled = limit > 0;
      this.quotaUsedBytes = link?.quotaUsedBytes || 0;
      this.quotaReservedBytes = link?.quotaReservedBytes || 0;
      if (limit > 0) {
        const { amount, unit } = customAmountFromBytes(limit);
        this.quotaCustomAmount = amount;
        this.quotaCustomUnit = unit;
      }
    },
    resetQuotaForm() {
      this.quotaEnabled = false;
      this.quotaCustomAmount = 1;
      this.quotaCustomUnit = "gb";
      this.quotaUsedBytes = 0;
      this.quotaReservedBytes = 0;
    },
    shareManagementLabel() {
      return this.$t("general.shareManagement");
    },
    timeUnitLabel() {
      return this.$t("time.timeUnit");
    },
    applyReadOnlyConstraints() {
      if (this.shareType === 'upload') {
        this.shareType = 'normal';
      }
      this.allowModify = false;
      this.allowDelete = false;
      this.allowCreate = false;
      this.allowReplacements = false;
      this.enableOnlyOffice = false;
    },
    async copyToClipboard(text) {
      await copyToClipboard(text);
    },
    async submit() {
      if (this.pendingRefresh) {
        if (await this.completeCreate()) {
          this.resetAfterCreate();
        }
        return;
      }
      if (this.hideFileExt !== "" && !this.validateExtensions(this.hideFileExt)) {
        notify.showError("Invalid input, does not match requirement.");
        return;
      }
      try {
        if (!this.description) {
          if (this.shareType === 'upload') {
            this.description = this.$t("share.descriptionUploadDefault");
          } else {
            this.description = this.$t("share.descriptionDefault");
          }
        }
        if (!this.title) {
          this.title = this.$t("share.titleDefault", { title: this.item.name || "share" });
        }
        const isPermanent = !this.time || this.time === "0";
        const payload = {
          path: this.displayPath,
          source: this.displaySource,
          expires: isPermanent ? "" : this.time.toString(),
          unit: this.unit,
          disableAnonymous: this.disableAnonymous,
          disableDownload: this.disableDownload,
          allowModify: this.allowModify,
          allowDelete: this.allowDelete,
          allowCreate: this.allowCreate,
          allowReplacements: this.allowReplacements,
          maxBandwidth: this.maxBandwidth ? Number.parseInt(this.maxBandwidth, 10) : 0,
          downloadsLimit: this.downloadsLimit ? Number.parseInt(this.downloadsLimit, 10) : 0,
          quotaLimitBytes: this.quotaLimitBytes,
          perUserDownloadLimit: this.perUserDownloadLimit,
          shareTheme: this.shareTheme,
          disableFileViewer: this.disableFileViewer,
          disableThumbnails: this.disableThumbnails,
          showHidden: this.showHidden,
          hideFileExt: this.hideFileExt,
          allowedUsernames: this.enableAllowedUsernames ? this.allowedUsernames.split(',').map(u => u.trim()) : [],
          keepAfterExpiration: this.keepAfterExpiration,
          hash: '',
          themeColor: this.themeColor,
          banner: this.banner,
          title: this.title,
          description: this.description,
          favicon: this.favicon,
          quickDownload: this.quickDownload,
          hideNavButtons: this.disableNavButtons,
          disableShareCard: this.disableShareCard,
          disableSidebar: this.disableSidebar,
          enforceDarkLightMode: this.enforceDarkLightMode,
          viewMode: this.viewMode,
          enableOnlyOffice: this.enableOnlyOffice,
          shareType: this.shareType,
          disableLoginOption: this.disableLoginOption,
          sidebarLinks: this.sidebarLinks,
        };

        // Handle password inclusion logic:
        // - Always include for new shares
        // - For editing: only include if no existing password OR explicitly changing it
        const isEditing = this.isEditMode || this.editingLink;
        if (!isEditing || !this.hasExistingPassword || this.isChangingPassword) {
          payload.password = this.password;
        }

        if (this.isEditMode) {
          payload.hash = this.link.hash;
        } else if (this.editingLink) {
          payload.hash = this.editingLink.hash;
        }

        // Sent only when changed: on create the original is empty, on edit "" clears the alias.
        if (this.canSetCustomHash && this.customHash !== this.originalCustomHash) {
          if (this.customHash && !this.customHashValid) {
            notify.showError(this.$t("share.customHashInvalid"));
            return;
          }
          payload.customHash = this.customHash;
        }

        if (this.sourceReadOnly) {
          payload.shareType = 'normal';
          payload.allowModify = false;
          payload.allowDelete = false;
          payload.allowCreate = false;
          payload.allowReplacements = false;
          payload.enableOnlyOffice = false;
        }

        await shareApi.create(payload);

        if (this.isEditMode) {
          eventBus.emit('sharesChanged');
          mutations.closeTopPrompt();
        } else {
          // The share is committed: never resend the create request or the custom hash.
          this.customHash = "";
          this.originalCustomHash = "";
          this.pendingRefresh = true;
          if (!(await this.completeCreate())) return;
        }

        this.resetAfterCreate();
      } catch (err) {
        if (!err.message) {
          // didn't come from api, show error to user
          notify.showError(err);
        }
      }
    },
    async completeCreate() {
      const refreshed = await this.refreshShares();
      if (!refreshed) return false;
      this.pendingRefresh = false;
      this.editingLink = null;
      eventBus.emit('sharesChanged');
      return true;
    },
    resetAfterCreate() {
      this.time = "";
      this.unit = "hours";
      this.password = "";
      this.customHash = "";
          this.originalCustomHash = "";
      this.isChangingPassword = false;
      this.showPassword = false;

      this.listing = true;
    },
    async refreshShares() {
      if (this.isEditMode) return true;
      this.linksLoading = true;
      try {
        const links = await shareApi.get(this.item.path, this.item.source);
        this.links = links;
        this.sort();
        return true;
      } catch (err) {
        console.error(err);
        return false;
      } finally {
        this.linksLoading = false;
      }
    },
    /**
     * @param {Share} link
     */
    editLink(link) {
      this.listing = false;
      this.time = link.expire
        ? String(Math.round((new Date(link.expire * 1000).getTime() - Date.now()) / 3600000))
        : "0";
      this.unit = "hours";
      this.password = "";
      this.isChangingPassword = false;
      this.showPassword = false;
      this.disableDownload = link.disableDownload || false;
      this.allowModify = link.allowModify || false;
      this.allowDelete = link.allowDelete || false;
      this.allowCreate = link.allowCreate || false;
      this.allowReplacements = link.allowReplacements || false;
      this.downloadsLimit = link.downloadsLimit ? String(link.downloadsLimit) : "";
      this.perUserDownloadLimit = link.perUserDownloadLimit || false;
      this.maxBandwidth = link.maxBandwidth ? String(link.maxBandwidth) : "";
      this.shareTheme = link.shareTheme === "default" ? "" : (link.shareTheme || "");
      this.disableAnonymous = link.disableAnonymous || false;
      this.disableThumbnails = link.disableThumbnails || false;
      this.disableFileViewer = link.disableFileViewer || false;
      this.showHidden = link.showHidden || false;
      this.hideFileExt = link.hideFileExt || "";
      this.enableAllowedUsernames = Array.isArray(link.allowedUsernames) && link.allowedUsernames.length > 0;
      this.allowedUsernames = this.enableAllowedUsernames ? link.allowedUsernames.join(", ") : "";
      this.keepAfterExpiration = link.keepAfterExpiration || false;
      this.themeColor = link.themeColor || "";
      this.banner = link.banner || "";
      this.title = link.title || "";
      this.description = link.description || "";
      this.favicon = link.favicon || "";
      this.quickDownload = link.quickDownload || false;
      this.disableNavButtons = link.hideNavButtons || false;
      this.disableShareCard = link.disableShareCard || false;
      this.disableSidebar = link.disableSidebar || false;
      this.enforceDarkLightMode = link.enforceDarkLightMode || "default";
      this.viewMode = link.viewMode || "normal";
      this.enableOnlyOffice = link.enableOnlyOffice || false;
      this.shareType = link.shareType || "normal";
      this.disableLoginOption = link.disableLoginOption || false;
      this.applyQuotaFromLink(link);
      this.customHash = link.customHash || "";
      this.originalCustomHash = this.customHash;
      this.sidebarLinks = Array.isArray(link.sidebarLinks) ? [...link.sidebarLinks] : [];
      // Store the link being edited
      this.editingLink = link;
      if (this.sourceReadOnly) {
        this.applyReadOnlyConstraints();
      }
    },
    /**
     * @param {Event} event
     * @param {Share} link
     */
    async deleteLink(event, link) {
      event.preventDefault();
      try {
        await shareApi.remove(link.hash);
        this.links = this.links.filter((item) => item.hash !== link.hash);
        // emit event to reload shares in settings view
        eventBus.emit('sharesChanged');
        if (this.links.length === 0) {
          this.listing = false;
        }
      } catch (err) {
        console.error(err);
      }
    },
    /**
     * @param {number} time
     */
    humanTime(time) {
      return fromNowSeconds(time, state.user?.locale)
    },
    sort() {
      this.links = this.links.sort((a, b) => {
        if (a.expire === 0) return -1;
        if (b.expire === 0) return 1;
        return a.expire - b.expire;
      });
    },
    switchListing() {
      if (this.links.length === 0 && !this.listing) {
        // Access the store directly if needed
        mutations.closeTopPrompt();
      }

      this.listing = !this.listing;

      // Clear editing link when switching back to listing
      if (this.listing) {
        this.editingLink = null;
      } else {
        // Clear editing link when switching to create new share
        this.editingLink = null;
        this.isChangingPassword = false;
        this.showPassword = false;
        this.customHash = "";
          this.originalCustomHash = "";
        this.resetQuotaForm();
        // Set default sidebar links for new shares
        this.setDefaultSidebarLinks();
        this.populateDefaults();
      }
    },
    setDefaultSidebarLinks() {
      this.applyShareDefaultsFromPolicy();
    },
    populateDefaults() {
      this.applyShareDefaultsFromPolicy();
    },
    async applyShareDefaultsFromPolicy() {
      if (this.isEditMode || this.editingLink) {
        return;
      }
      const values = state.shareDefaultsPolicy?.values;
      const titleDefault = this.$t("share.titleDefault", { title: this.item.name || "share" });
      const descriptionDefault = this.$t("share.descriptionDefault");
      if (!values || Object.keys(values).length === 0) {
        this.title = titleDefault;
        this.description = descriptionDefault;
        if (this.sidebarLinks.length === 0) {
          const form = {};
          applyShareDefaultsToForm(form, {}, { titleDefault, descriptionDefault });
          this.sidebarLinks = form.sidebarLinks;
        }
        return;
      }
      const form = {};
      applyShareDefaultsToForm(form, values, { titleDefault, descriptionDefault });
      this.shareTheme = form.shareTheme;
      this.disableAnonymous = form.disableAnonymous;
      this.disableDownload = form.disableDownload;
      this.allowModify = form.allowModify;
      this.allowDelete = form.allowDelete;
      this.allowCreate = form.allowCreate;
      this.allowReplacements = form.allowReplacements;
      this.downloadsLimit = form.downloadsLimit;
      this.perUserDownloadLimit = form.perUserDownloadLimit;
      this.maxBandwidth = form.maxBandwidth;
      this.shareType = form.shareType;
      this.disableFileViewer = form.disableFileViewer;
      this.disableThumbnails = form.disableThumbnails;
      this.showHidden = form.showHidden;
      this.hideFileExt = form.hideFileExt;
      this.enableAllowedUsernames = form.enableAllowedUsernames;
      this.allowedUsernames = form.allowedUsernames;
      this.keepAfterExpiration = form.keepAfterExpiration;
      this.themeColor = form.themeColor;
      this.banner = form.banner;
      this.favicon = form.favicon;
      this.quickDownload = form.quickDownload;
      this.disableNavButtons = form.hideNavButtons;
      this.disableShareCard = form.disableShareCard;
      this.disableSidebar = form.disableSidebar;
      this.enforceDarkLightMode = form.enforceDarkLightMode;
      this.viewMode = form.viewMode;
      this.enableOnlyOffice = form.enableOnlyOffice;
      this.disableLoginOption = form.disableLoginOption;
      this.quotaEnabled = form.quotaEnabled;
      this.quotaCustomAmount = form.quotaCustomAmount;
      this.quotaCustomUnit = form.quotaCustomUnit;
      this.title = form.title;
      this.description = form.description;
      this.sidebarLinks = form.sidebarLinks;
      const policyDescription = form.description;
      if (policyDescription) {
        await this.$nextTick();
        this.description = policyDescription;
      }
    },
    /**
     * @param {{path: string, source: string}} pathOrData
     */
    updateTempPath(pathOrData) {
      if (pathOrData?.path) {
        this.tempPath = pathOrData.path;
        this.tempSource = pathOrData.source;
      }
    },
    async confirmPathChange() {
      if (this.isReassigningPath && this.link) {
        // Reassigning path - call API to update
        try {
          await shareApi.updatePath(this.link.hash, this.tempPath);
          notify.showSuccessToast(this.$t("messages.pathReassigned"));
          this.savedPath = this.tempPath;
          this.pathExists = true;
          this.isEditingPath = false;
          this.isReassigningPath = false;
          // Emit event to reload shares in settings view
          eventBus.emit('sharesChanged');
        } catch (e) {
          notify.showError(this.$t("messages.pathReassignFailed"));
          console.error(e);
        }
      }
    },
    cancelPathChange() {
      this.isEditingPath = false;
      this.isReassigningPath = false;
    },
    startPathReassignment() {
      this.isReassigningPath = true;
      this.tempPath = this.displayPath;
      this.tempSource = this.displaySource;
      this.isEditingPath = true;
    },
    handleSidebarLinksUpdate(data) {
      // Update local sidebarLinks when the SidebarLinks prompt saves
      if (data?.sidebarLinks) {
        this.sidebarLinks = [...data.sidebarLinks];
      }
    },
    openSidebarLinksCustomization() {
      // Prepare share data for the SidebarLinks component
      const shareData = this.isEditMode ? this.link : this.editingLink || {
        hash: this.$route.params.hash || 'new',
        sidebarLinks: this.sidebarLinks,
      };

      mutations.showPrompt({
        name: 'sidebarLinks',
        props: {
          context: 'share',
          shareData: {
            ...shareData,
            sidebarLinks: this.sidebarLinks,
          },
        },
      });
    },
    openBannerPicker() {
      const selectionContextId = `share-banner-favicon-${Date.now()}-${Math.random().toString(36).slice(2, 11)}`;
      this.pendingBannerFaviconContextId = selectionContextId;
      this.filePickerField = 'banner';
      mutations.showPrompt({
        name: 'pathPicker',
        props: {
          currentPath: this.displayPath || '/',
          currentSource: this.displaySource,
          hideDestinationSource: true,
          showFiles: true,
          showFolders: true,
          requireFileSelection: true,
          allowedFileTypes: ['image/'],
          selectionContextId,
          listTitle: this.$t('share.selectBannerImage'),
        },
      });
    },
    openFaviconPicker() {
      const selectionContextId = `share-banner-favicon-${Date.now()}-${Math.random().toString(36).slice(2, 11)}`;
      this.pendingBannerFaviconContextId = selectionContextId;
      this.filePickerField = 'favicon';
      mutations.showPrompt({
        name: 'pathPicker',
        pinned: true,
        props: {
          currentPath: this.displayPath || '/',
          currentSource: this.displaySource,
          hideDestinationSource: true,
          showFiles: true,
          showFolders: true,
          requireFileSelection: true,
          allowedFileTypes: ['image/'],
          selectionContextId,
          listTitle: this.$t('share.selectFaviconImage'),
        },
      });
    },
    /**
     * @param {{ path: string, source: string, selectionContextId?: string }} data
     */
    onBannerFaviconPathSelected(data) {
      if (!this.pendingBannerFaviconContextId || !data || data.selectionContextId !== this.pendingBannerFaviconContextId) {
        return;
      }
      const queryParams = `source=${encodeURIComponent(data.source)}&path=${encodeURIComponent(data.path)}`;
      if (this.filePickerField === 'banner') {
        this.banner = queryParams;
      } else if (this.filePickerField === 'favicon') {
        this.favicon = queryParams;
      }
      this.pendingBannerFaviconContextId = null;
      this.filePickerField = null;
    },
    /**
     * @param {{ selectionContextId?: string }} data
     */
    onBannerFaviconPathPickerCancelled(data) {
      if (!this.pendingBannerFaviconContextId || !data || data.selectionContextId !== this.pendingBannerFaviconContextId) {
        return;
      }
      this.pendingBannerFaviconContextId = null;
      this.filePickerField = null;
    },
    validateExtensions(value) {
      const normalized = value.trim();
      if (normalized === "" || normalized === "*") {
        return true;
      }
      const parts = normalized.split(/\s+/);
      const extensionRegex = /^\.\w+$/;
      return parts.every(part => extensionRegex.test(part));
    },
  },
};
</script>

<style scoped>
.customize-sidebar-links-button {
  width: 100%;
  margin-top: 0.5em;
  display: flex;
  align-items: center;
  justify-content: center;
}

.setting-item {
  display: flex;
  justify-content: space-between;
  align-items: center;
}

.description {
  font-size: 0.9em;
  color: #666;
  margin-top: 4px;
  margin-bottom: 8px;
}

/* Prevent inputs from expanding to container height during expand transition */
.input {
  height: auto;
}

.password-change-section {
  margin-bottom: 1em;
}

.password-change-section button {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 0.5em;
}

.file-picker-input-group {
  display: flex;
  gap: 0.5em;
  align-items: center;
  margin-bottom: 1em;
}

.file-picker-input {
  flex: 1;
  border-top-right-radius: 0 !important;
  border-bottom-right-radius: 0 !important;
}

.file-picker-button {
  display: flex;
  align-items: center;
  justify-content: center;
  width: 3em;
  height: 2.5em;
  background: var(--surfaceSecondary);
  border: 1px solid var(--divider);
  border-left: none;
  border-radius: 0 0.5em 0.5em 0;
  cursor: pointer;
  transition: background 0.2s ease;
}

.file-picker-button:hover {
  background: var(--hoverOverlay);
}

.file-picker-button .material-symbols {
  color: var(--primaryColor);
  font-size: 1.25em;
}

.read-only-notice {
  font-size: 0.9em;
  color: var(--textSecondary);
  margin-top: 0.25em;
}

.custom-hash-field {
  display: flex;
  flex-direction: column;
  gap: 0.5em;
}

.custom-hash-field > p {
  margin: 0;
}

.custom-hash-warning {
  margin: 0;
}

.quota-share-fields {
  margin: 0.5em 0 1em;
}

.quota-custom-row {
  margin-top: 0.5rem;
}

select.input option:disabled {
  color: var(--textSecondary)
}
</style>
