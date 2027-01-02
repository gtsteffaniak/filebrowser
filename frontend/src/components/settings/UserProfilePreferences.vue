<template>
  <div v-if="mode === 'basic'" class="settings-items user-profile-preferences-basic">
    <ProfilePreferenceToggle
      field="showHidden"
      section="listing"
      :name="$t('profileSettings.showHiddenFiles')"
      :description="$t('profileSettings.showHiddenFilesDescription')"
    />
    <ToggleSwitch
      v-if="showThumbnailMaster"
      class="item"
      :enforceable="enforceable"
      :enforced="enforcedFlag('preview', 'image')"
      v-model="showThumbnailsForPreviews"
      @change="onThumbnailMasterChange"
      @update:enforced="(v) => emitEnforced('preview', 'image', v)"
      :disabled="valueDisabled('preview', 'image')"
      :enforcement-disabled="enforcementDisabled('preview', 'image')"
      :enforcement-locked="isEnforcementLocked('preview', 'image')"
      :value-tooltip="configLockTooltip('preview', 'image')"
      :name="$t('profileSettings.showThumbnails')"
      :description="$t('profileSettings.showThumbnailsDescription')"
    />
    <ProfilePreferenceToggle
      field="disableHideOnPreview"
      section="sidebar"
      :name="$t('profileSettings.disableHideSidebar')"
      :description="$t('profileSettings.disableHideSidebarDescription')"
    />
    <ProfileEnforceableField :enforceable="enforceable">
      <h4>{{ $t('profileSettings.darkMode') }}</h4>
      <div
        class="form-flex-group"
        @mouseenter="showEnforcedTooltipIfLocked($event, 'ui', 'darkMode')"
        @mouseleave="hideTooltip"
      >
        <ExpandDropdown
          v-model="darkMode"
          :options="darkModeChoices"
          :aria-label="$t('profileSettings.darkMode')"
          :disabled="fieldDisabled('ui', 'darkMode')"
        />
      </div>
      <template #enforce>
        <ProfileEnforceSwitch
          :visible="enforceable"
          :enforced="enforcedFlag('ui', 'darkMode')"
          :disabled="disabled"
          @update:enforced="(v) => emitEnforced('ui', 'darkMode', v)"
        />
      </template>
    </ProfileEnforceableField>
    <ProfileEnforceableField :enforceable="enforceable">
      <h4>{{ $t("settings.themeColor") }}</h4>
      <div
        class="theme-color-group"
        @mouseenter="showEnforcedTooltipIfLocked($event, 'ui', 'themeColor')"
        @mouseleave="hideTooltip"
      >
        <ButtonGroup
          :buttons="colorChoices"
          @button-clicked="setColor"
          :initialActive="themeColorValue"
          :is-disabled="fieldDisabled('ui', 'themeColor') || halloweenActive"
        />
      </div>
      <template #enforce>
        <ProfileEnforceSwitch
          :visible="enforceable"
          :enforced="enforcedFlag('ui', 'themeColor')"
          :disabled="disabled"
          @update:enforced="(v) => emitEnforced('ui', 'themeColor', v)"
        />
      </template>
    </ProfileEnforceableField>
    <ProfileEnforceableField
      v-if="showThemePicker"
      :enforceable="enforceable"
    >
      <h4>{{ $t("profileSettings.customTheme") }}</h4>
      <div
        class="form-flex-group"
        @mouseenter="showEnforcedTooltipIfLocked($event, 'ui', 'customTheme')"
        @mouseleave="hideTooltip"
      >
        <ExpandDropdown
          v-model="selectedTheme"
          :options="themeOptions"
          :default-placeholder-if-empty="$t('general.default')"
          :aria-label="$t('general.theme')"
          :disabled="fieldDisabled('ui', 'customTheme')"
          @update:model-value="onThemeChange"
        />
      </div>
      <template #enforce>
        <ProfileEnforceSwitch
          :visible="enforceable"
          :enforced="enforcedFlag('ui', 'customTheme')"
          :disabled="disabled"
          @update:enforced="(v) => emitEnforced('ui', 'customTheme', v)"
        />
      </template>
    </ProfileEnforceableField>
    <SettingsButton
      v-if="showThemePicker && showStudioLink"
      :name="$t('tools.themeStudio.openStudio')"
      :description="$t('tools.themeStudio.description')"
      @activate="openThemeStudio"
    />
    <ProfileEnforceableField :enforceable="enforceable">
      <h4>{{ $t("general.language") }}</h4>
      <div
        class="form-flex-group"
        @mouseenter="showEnforcedTooltipIfLocked($event, 'ui', 'locale')"
        @mouseleave="hideTooltip"
      >
        <Languages
          :locale="localeValue"
          :disabled="fieldDisabled('ui', 'locale')"
          @update:locale="onLocaleChange"
        />
      </div>
      <template #enforce>
        <ProfileEnforceSwitch
          :visible="enforceable"
          :enforced="enforcedFlag('ui', 'locale')"
          :disabled="disabled"
          @update:enforced="(v) => emitEnforced('ui', 'locale', v)"
        />
      </template>
    </ProfileEnforceableField>
    <div v-if="!hideAccountOptions" class="preference-field-block">
      <h4>{{ $t("profileSettings.accountOptions") }}</h4>
      <div class="settings-items">
        <ProfilePreferenceToggle
          field="showAdvancedProfile"
          section="account"
          :name="$t('profileSettings.showAdvancedProfile')"
          :description="$t('profileSettings.showAdvancedProfileDescription')"
        />
      </div>
    </div>
  </div>
  <template v-else>
  <SettingsAccordion v-model="expandedSection" class="user-profile-preferences">
    <SettingsItem
      v-if="sectionVisible('listingOptions')"
      aria-label="listingOptions"
      name="listingOptions"
      :accordion="!sectionKey"
      :title="$t('settings.listingOptions')"
      :collapsable="!sectionKey"
      :hidden="!!sectionKey"
      :start-collapsed="sectionStartsCollapsed('listingOptions')"
    >
      <div class="settings-items">
        <ProfilePreferenceToggle
          field="deleteWithoutConfirming"
          section="listing"
          :name="$t('profileSettings.deleteWithoutConfirming')"
          :description="$t('profileSettings.deleteWithoutConfirmingDescription')"
        />
        <ProfilePreferenceToggle
          field="promptRightCloseButton"
          section="listing"
          :name="$t('profileSettings.promptRightCloseButton')"
          :description="$t('profileSettings.promptRightCloseButtonDescription')"
        />
        <ProfilePreferenceToggle
          field="dateFormat"
          section="listing"
          :name="$t('profileSettings.setDateFormat')"
        />
        <ProfilePreferenceToggle
          field="showHidden"
          section="listing"
          :name="$t('profileSettings.showHiddenFiles')"
          :description="$t('profileSettings.showHiddenFilesDescription')"
        />
        <ProfilePreferenceToggle
          field="quickDownload"
          section="listing"
          :name="$t('profileSettings.showQuickDownload')"
          :description="$t('profileSettings.showQuickDownloadDescription')"
        />
        <ProfilePreferenceToggle
          field="showSelectMultiple"
          section="listing"
          :name="$t('profileSettings.showSelectMultiple')"
          :description="$t('profileSettings.showSelectMultipleDescription')"
        />
        <ProfilePreferenceToggle
          field="singleClick"
          section="listing"
          :name="$t('profileSettings.singleClick')"
          :description="$t('index.toggleClick')"
        />
        <ProfilePreferenceToggle
          field="showCopyPath"
          section="listing"
          :name="$t('profileSettings.showCopyPath')"
          :description="$t('profileSettings.showCopyPathDescription')"
        />
        <ProfilePreferenceToggle
          field="showTypeColumn"
          section="listing"
          :name="$t('profileSettings.showTypeColumn')"
          :description="$t('profileSettings.showTypeColumnDescription')"
        />
        <ProfilePreferenceToggle
          field="showCreationDateColumn"
          section="listing"
          :name="$t('profileSettings.showCreationDateColumn')"
          :description="$t('profileSettings.showCreationDateColumnDescription')"
        />
        <ProfilePreferenceToggle
          field="deleteAfterArchive"
          section="listing"
          :name="$t('profileSettings.deleteAfterArchive')"
          :description="$t('profileSettings.deleteAfterArchiveDescription')"
        />
        <ProfileEnforceableField
          :enforceable="enforceable"
          :stacked="false"
        >
          <div class="settings-items">
            <SettingsButton
              value-row
              :name="$t('profileSettings.defaultViewMode')"
              :description="$t('profileSettings.defaultViewModeDescription')"
              :disabled="fieldDisabled('listing', 'viewMode') && fieldDisabled('listing', 'gallerySize')"
              @activate="openDefaultViewPref"
              @mouseenter="showEnforcedTooltipIfLocked($event, 'listing', 'viewMode')"
              @mouseleave="hideTooltip"
            />
          </div>
          <template #enforce>
            <ProfileEnforceSwitch
              :visible="enforceable"
              :enforced="enforcedFlag('listing', 'viewMode')"
              :disabled="disabled"
              @update:enforced="(v) => emitEnforced('listing', 'viewMode', v)"
            />
          </template>
        </ProfileEnforceableField>
        <ProfileEnforceableField
          :enforceable="enforceable"
          :stacked="false"
        >
          <div class="settings-items">
            <SettingsButton
              value-row
              :name="$t('prompts.newFileTemplate')"
              :description="$t('prompts.newFileTemplateMessage')"
              :disabled="fieldDisabled('listing', 'newFileTemplate')"
              @activate="openNewFileTemplateEditor"
              @mouseenter="showEnforcedTooltipIfLocked($event, 'listing', 'newFileTemplate')"
              @mouseleave="hideTooltip"
            />
          </div>
          <template #enforce>
            <ProfileEnforceSwitch
              :visible="enforceable"
              :enforced="enforcedFlag('listing', 'newFileTemplate')"
              :disabled="disabled"
              @update:enforced="(v) => emitEnforced('listing', 'newFileTemplate', v)"
            />
          </template>
        </ProfileEnforceableField>
        <ProfileEnforceableField v-if="showExtensionInputs" :enforceable="enforceable">
          <div class="centered-with-tooltip">
            <h3>{{ $t("profileSettings.hideFileExt") }}</h3>
            <HelpTooltipIcon :text="$t('profileSettings.hideFileExtDescription')" />
          </div>
          <div
            class="form-flex-group"
            @mouseenter="showEnforcedTooltipIfLocked($event, 'listing', 'hideFileExt')"
            @mouseleave="hideTooltip"
          >
            <input
              class="input form-form flat-right disable-viewing"
              :class="{ 'form-invalid': !validateExtensions(formHideExt) }"
              type="text"
              :placeholder="$t('profileSettings.disableFileExtensions')"
              v-model="formHideExt"
              :disabled="fieldDisabled('listing', 'hideFileExt')"
            />
            <button
              type="button"
              class="button form-button flat-left"
              :disabled="fieldDisabled('listing', 'hideFileExt')"
              @click="submitHideExtChange"
            >
              {{ $t("general.save") }}
            </button>
          </div>
          <template #enforce>
            <ProfileEnforceSwitch
              :visible="enforceable"
              :enforced="enforcedFlag('listing', 'hideFileExt')"
              :disabled="disabled"
              @update:enforced="(v) => emitEnforced('listing', 'hideFileExt', v)"
            />
          </template>
        </ProfileEnforceableField>
      </div>
    </SettingsItem>

    <SettingsItem
      v-if="sectionVisible('thumbnailOptions')"
      aria-label="thumbnailOptions"
      name="thumbnailOptions"
      :accordion="!sectionKey"
      :title="$t('profileSettings.thumbnailOptions')"
      :collapsable="!sectionKey"
      :hidden="!!sectionKey"
      :start-collapsed="sectionStartsCollapsed('thumbnailOptions')"
    >
      <div class="settings-items">
        <ToggleSwitch
          v-if="showThumbnailMaster"
          class="item"
          :enforceable="enforceable"
          :enforced="enforcedFlag('preview', 'image')"
          v-model="showThumbnailsForPreviews"
          @change="onThumbnailMasterChange"
          @update:enforced="(v) => emitEnforced('preview', 'image', v)"
          :disabled="valueDisabled('preview', 'image')"
          :enforcement-disabled="enforcementDisabled('preview', 'image')"
          :enforcement-locked="isEnforcementLocked('preview', 'image')"
          :value-tooltip="configLockTooltip('preview', 'image')"
          :name="$t('profileSettings.showThumbnails')"
          :description="$t('profileSettings.showThumbnailsDescription')"
        />
        <template v-if="!showThumbnailMaster || showThumbnailsForPreviews">
          <ProfilePreferenceToggle
            field="image"
            section="preview"
            :name="$t('general.images')"
            :description="$t('profileSettings.previewDescription', { filetype: $t('general.images') })"
          />
          <ProfilePreferenceToggle
            field="video"
            section="preview"
            :name="$t('general.videos')"
            :description="$t('profileSettings.previewDescription', { filetype: $t('general.videos') })"
          />
          <ProfilePreferenceToggle
            field="audio"
            section="preview"
            :name="$t('general.audio')"
            :description="$t('profileSettings.previewDescription', { filetype: $t('general.audio') })"
          />
          <ProfilePreferenceToggle
            field="office"
            section="preview"
            :name="$t('general.office')"
            :description="$t('profileSettings.previewOfficeDescription')"
          />
          <ProfilePreferenceToggle
            field="folder"
            section="preview"
            :name="$t('general.folders')"
            :description="$t('profileSettings.previewFolderDescription')"
          />
          <ProfilePreferenceToggle
            field="models"
            section="preview"
            :name="$t('general.models')"
            :description="$t('profileSettings.previewDescription', { filetype: $t('general.models') })"
          />
          <ProfilePreferenceToggle
            field="popup"
            section="preview"
            :name="$t('profileSettings.popupPreview')"
            :description="$t('profileSettings.popupPreviewDescription')"
          />
          <ProfilePreferenceToggle
            v-if="motionPreviewVisible"
            field="motionVideoPreview"
            section="preview"
            :name="$t('profileSettings.previewMotion')"
            :description="$t('profileSettings.previewMotionVideosDescription')"
          />
        </template>
        <template v-if="showExtensionInputs && (!showThumbnailMaster || showThumbnailsForPreviews)">
          <ProfileEnforceableField :enforceable="enforceable">
            <div class="centered-with-tooltip">
              <h3>{{ $t("profileSettings.disableThumbnailPreviews") }}</h3>
              <HelpTooltipIcon :text="$t('profileSettings.disableThumbnailPreviewsDescription')" />
            </div>
            <div
              class="form-flex-group"
              @mouseenter="showEnforcedTooltipIfLocked($event, 'preview', 'disablePreviewExt')"
              @mouseleave="hideTooltip"
            >
              <input
                class="input form-form flat-right disable-viewing"
                :class="{ 'form-invalid': !validateExtensions(formDisablePreviews) }"
                type="text"
                :placeholder="$t('profileSettings.disableFileExtensions')"
                v-model="formDisablePreviews"
                :disabled="fieldDisabled('preview', 'disablePreviewExt')"
              />
              <button
                type="button"
                class="button form-button flat-left"
                :disabled="fieldDisabled('preview', 'disablePreviewExt')"
                @click="submitDisablePreviewsChange"
              >
                {{ $t("general.save") }}
              </button>
            </div>
            <template #enforce>
              <ProfileEnforceSwitch
                :visible="enforceable"
                :enforced="enforcedFlag('preview', 'disablePreviewExt')"
                :disabled="disabled"
                @update:enforced="(v) => emitEnforced('preview', 'disablePreviewExt', v)"
              />
            </template>
          </ProfileEnforceableField>
        </template>
      </div>
    </SettingsItem>

    <SettingsItem
      v-if="sectionVisible('sidebarOptions')"
      aria-label="sidebarOptions"
      name="sidebarOptions"
      :accordion="!sectionKey"
      :title="$t('profileSettings.sidebarOptions')"
      :collapsable="!sectionKey"
      :hidden="!!sectionKey"
      :start-collapsed="sectionStartsCollapsed('sidebarOptions')"
    >
      <div class="settings-items">
        <ProfilePreferenceToggle
          field="disableQuickToggles"
          section="sidebar"
          :name="$t('profileSettings.disableQuickToggles')"
          :description="$t('profileSettings.disableQuickTogglesDescription')"
        />
        <ProfilePreferenceToggle
          field="disableHideOnPreview"
          section="sidebar"
          :name="$t('profileSettings.disableHideSidebar')"
          :description="$t('profileSettings.disableHideSidebarDescription')"
        />
        <ProfilePreferenceToggle
          field="hideFileActions"
          section="sidebar"
          :name="$t('profileSettings.hideSidebarFileActions')"
        />
        <ProfilePreferenceToggle
          field="sticky"
          section="sidebar"
          :name="$t('profileSettings.stickySidebar')"
          :description="$t('index.toggleSticky')"
        />
        <ProfilePreferenceToggle
          field="hideFiles"
          section="sidebar"
          :name="$t('profileSettings.hideFilesInTree')"
          :description="$t('profileSettings.hideFilesInTreeDescription')"
        />
        <ToggleSwitch
          class="item"
          :enforceable="enforceable"
          :enforced="enforcedFlag('sidebar', 'showTools')"
          v-model="showToolsInSidebar"
          @change="() => emitSectionChange('sidebar', 'showTools')"
          @update:enforced="(v) => emitEnforced('sidebar', 'showTools', v)"
          :disabled="fieldDisabled('sidebar', 'showTools')"
          :enforcement-locked="isEnforcementLocked('sidebar', 'showTools')"
          :name="$t('profileSettings.showToolsInSidebar')"
          :description="helpText('sidebar', 'showTools', $t('profileSettings.showToolsInSidebarDescription'))"
        />
      </div>
    </SettingsItem>

    <SettingsItem
      v-if="sectionVisible('searchOptions')"
      aria-label="searchOptions"
      name="searchOptions"
      :accordion="!sectionKey"
      :title="$t('settings.searchOptions')"
      :collapsable="!sectionKey"
      :hidden="!!sectionKey"
      :start-collapsed="sectionStartsCollapsed('searchOptions')"
    >
      <div class="settings-items">
        <ProfilePreferenceToggle
          field="disableOptions"
          section="search"
          :name="$t('profileSettings.disableSearchOptions')"
          :description="$t('profileSettings.disableSearchOptionsDescription')"
        />
      </div>
    </SettingsItem>

    <SettingsItem
      v-if="sectionVisible('fileViewerOptions')"
      aria-label="fileViewerOptions"
      name="fileViewerOptions"
      :accordion="!sectionKey"
      :title="$t('profileSettings.fileViewerOptions')"
      :collapsable="!sectionKey"
      :hidden="!!sectionKey"
      :start-collapsed="sectionStartsCollapsed('fileViewerOptions')"
    >
      <div class="settings-items">
        <ToggleSwitch
          class="item"
          :enforceable="enforceable"
          :enforced="enforcedFlag('fileViewer', 'autoplayMedia')"
          v-model="autoplayMedia"
          @change="() => emitSectionChange('fileViewer', 'autoplayMedia')"
          @update:enforced="(v) => emitEnforced('fileViewer', 'autoplayMedia', v)"
          :disabled="fieldDisabled('fileViewer', 'autoplayMedia')"
          :enforcement-locked="isEnforcementLocked('fileViewer', 'autoplayMedia')"
          :name="$t('profileSettings.autoplayMedia')"
          :description="helpText('fileViewer', 'autoplayMedia', $t('profileSettings.autoplayMediaDescription'))"
        />
        <ProfilePreferenceToggle
          v-for="viewer in preferEditorViewers"
          :key="viewer.field"
          :field="viewer.field"
          section="fileViewer"
          :name="$t('profileSettings.preferEditor', { filetype: viewer.filetype })"
          :description="$t('profileSettings.preferEditorDescription', { filetype: viewer.filetype })"
        />
      </div>
      <template v-if="showExtensionInputs">
        <ProfileEnforceableField :enforceable="enforceable">
          <div class="centered-with-tooltip">
            <h3>{{ $t("profileSettings.disableViewingFiles") }}</h3>
            <HelpTooltipIcon :text="$t('profileSettings.disableViewingFilesDescription')" />
          </div>
          <div
            class="form-flex-group"
            @mouseenter="showEnforcedTooltipIfLocked($event, 'fileViewer', 'disableViewingExt')"
            @mouseleave="hideTooltip"
          >
            <input
              class="input form-form flat-right disable-viewing"
              :class="{ 'form-invalid': !validateExtensions(formDisabledViewing) }"
              type="text"
              :placeholder="$t('profileSettings.disableFileExtensions')"
              v-model="formDisabledViewing"
              :disabled="fieldDisabled('fileViewer', 'disableViewingExt')"
            />
            <button
              type="button"
              class="button form-button flat-left"
              :disabled="fieldDisabled('fileViewer', 'disableViewingExt')"
              @click="submitDisabledViewingChange"
            >
              {{ $t("general.save") }}
            </button>
          </div>
          <template #enforce>
            <ProfileEnforceSwitch
              :visible="enforceable"
              :enforced="enforcedFlag('fileViewer', 'disableViewingExt')"
              :disabled="disabled"
              @update:enforced="(v) => emitEnforced('fileViewer', 'disableViewingExt', v)"
            />
          </template>
        </ProfileEnforceableField>
        <div v-if="onlyOfficeAvailable">
          <ProfileEnforceableField :enforceable="enforceable">
            <div class="centered-with-tooltip">
              <h3>{{ $t("profileSettings.disableOfficeEditor") }}</h3>
              <HelpTooltipIcon :text="$t('profileSettings.disableOfficeEditorDescription')" />
            </div>
            <div
              class="form-flex-group"
              @mouseenter="showEnforcedTooltipIfLocked($event, 'fileViewer', 'disableOnlyOfficeExt')"
              @mouseleave="hideTooltip"
            >
              <input
                class="input form-form flat-right"
                :class="{ 'form-invalid': !validateExtensions(formDisableOfficeViewing) }"
                type="text"
                :placeholder="$t('profileSettings.disableFileExtensions')"
                v-model="formDisableOfficeViewing"
                :disabled="fieldDisabled('fileViewer', 'disableOnlyOfficeExt')"
              />
              <button
                type="button"
                class="button form-button flat-left"
                :disabled="fieldDisabled('fileViewer', 'disableOnlyOfficeExt')"
                @click="submitDisableOfficeViewingChange"
              >
                {{ $t("general.save") }}
              </button>
            </div>
            <template #enforce>
              <ProfileEnforceSwitch
                :visible="enforceable"
                :enforced="enforcedFlag('fileViewer', 'disableOnlyOfficeExt')"
                :disabled="disabled"
                @update:enforced="(v) => emitEnforced('fileViewer', 'disableOnlyOfficeExt', v)"
              />
            </template>
          </ProfileEnforceableField>
          <div class="settings-items file-viewer-debug-office">
            <ProfilePreferenceToggle
              field="debugOffice"
              section="fileViewer"
              :name="$t('profileSettings.debugOfficeEditor')"
              :description="$t('profileSettings.debugOfficeEditorDescription')"
            />
          </div>
        </div>
        <div v-else class="settings-items file-viewer-debug-office">
          <ProfilePreferenceToggle
            field="debugOffice"
            section="fileViewer"
            :name="$t('profileSettings.debugOfficeEditor')"
            :description="$t('profileSettings.debugOfficeEditorDescription')"
          />
        </div>
      </template>
      <template v-else>
        <div class="settings-items file-viewer-debug-office">
          <ProfilePreferenceToggle
            field="debugOffice"
            section="fileViewer"
            :name="$t('profileSettings.debugOfficeEditor')"
            :description="$t('profileSettings.debugOfficeEditorDescription')"
          />
        </div>
      </template>
    </SettingsItem>

    <SettingsItem
      v-if="sectionVisible('themeLanguage')"
      aria-label="themeLanguage"
      name="themeLanguage"
      :accordion="!sectionKey"
      :title="$t('profileSettings.themeAndLanguage')"
      :collapsable="!sectionKey"
      :hidden="!!sectionKey"
      :start-collapsed="sectionStartsCollapsed('themeLanguage')"
    >
      <div class="settings-items">
        <ProfileEnforceableField :enforceable="enforceable">
          <h4>{{ $t('profileSettings.darkMode') }}</h4>
          <div
            class="form-flex-group"
            @mouseenter="showEnforcedTooltipIfLocked($event, 'ui', 'darkMode')"
            @mouseleave="hideTooltip"
          >
            <ExpandDropdown
              v-model="darkMode"
              :options="darkModeChoices"
              :aria-label="$t('profileSettings.darkMode')"
              :disabled="fieldDisabled('ui', 'darkMode')"
            />
          </div>
          <template #enforce>
            <ProfileEnforceSwitch
              :visible="enforceable"
              :enforced="enforcedFlag('ui', 'darkMode')"
              :disabled="disabled"
              @update:enforced="(v) => emitEnforced('ui', 'darkMode', v)"
            />
          </template>
        </ProfileEnforceableField>
        <ProfileEnforceableField :enforceable="enforceable">
          <h4>{{ $t("settings.themeColor") }}</h4>
          <div
            class="theme-color-group"
            @mouseenter="showEnforcedTooltipIfLocked($event, 'ui', 'themeColor')"
            @mouseleave="hideTooltip"
          >
            <ButtonGroup
              :buttons="colorChoices"
              @button-clicked="setColor"
              :initialActive="themeColorValue"
              :is-disabled="fieldDisabled('ui', 'themeColor') || halloweenActive"
            />
          </div>
          <template #enforce>
            <ProfileEnforceSwitch
              :visible="enforceable"
              :enforced="enforcedFlag('ui', 'themeColor')"
              :disabled="disabled"
              @update:enforced="(v) => emitEnforced('ui', 'themeColor', v)"
            />
          </template>
        </ProfileEnforceableField>
        <ProfileEnforceableField
          v-if="showThemePicker"
          :enforceable="enforceable"
        >
          <h4>{{ $t("profileSettings.customTheme") }}</h4>
          <div
            class="form-flex-group"
            @mouseenter="showEnforcedTooltipIfLocked($event, 'ui', 'customTheme')"
            @mouseleave="hideTooltip"
          >
            <ExpandDropdown
              v-model="selectedTheme"
              :options="themeOptions"
              :default-placeholder-if-empty="$t('general.default')"
              :aria-label="$t('general.theme')"
              :disabled="fieldDisabled('ui', 'customTheme')"
              @update:model-value="onThemeChange"
            />
          </div>
          <template #enforce>
            <ProfileEnforceSwitch
              :visible="enforceable"
              :enforced="enforcedFlag('ui', 'customTheme')"
              :disabled="disabled"
              @update:enforced="(v) => emitEnforced('ui', 'customTheme', v)"
            />
          </template>
        </ProfileEnforceableField>
        <SettingsButton
          v-if="showThemePicker && showStudioLink"
          :name="$t('tools.themeStudio.openStudio')"
          :description="$t('tools.themeStudio.description')"
          @activate="openThemeStudio"
        />
        <ProfileEnforceableField :enforceable="enforceable">
          <h4>{{ $t("general.language") }}</h4>
          <div
            class="form-flex-group"
            @mouseenter="showEnforcedTooltipIfLocked($event, 'ui', 'locale')"
            @mouseleave="hideTooltip"
          >
            <Languages
              :locale="localeValue"
              :disabled="fieldDisabled('ui', 'locale')"
              @update:locale="onLocaleChange"
            />
          </div>
          <template #enforce>
            <ProfileEnforceSwitch
              :visible="enforceable"
              :enforced="enforcedFlag('ui', 'locale')"
              :disabled="disabled"
              @update:enforced="(v) => emitEnforced('ui', 'locale', v)"
            />
          </template>
        </ProfileEnforceableField>
      </div>
    </SettingsItem>

    <SettingsItem
      v-if="sectionVisible('accountOptions') && !hideAccountOptions"
      aria-label="accountOptions"
      name="accountOptions"
      :accordion="!sectionKey"
      :title="$t('profileSettings.accountOptions')"
      :collapsable="!sectionKey"
      :hidden="!!sectionKey"
      :start-collapsed="sectionStartsCollapsed('accountOptions')"
    >
      <div class="settings-items">
        <ProfilePreferenceToggle
          field="showAdvancedProfile"
          section="account"
          :name="$t('profileSettings.showAdvancedProfile')"
          :description="$t('profileSettings.showAdvancedProfileDescription')"
        />
      </div>
    </SettingsItem>
  </SettingsAccordion>
  </template>
</template>

<script>
import { notify } from "@/notify/index.ts";
import { globalVars } from "@/utils/config/constants.ts";
import {
  hideInteractiveTooltip,
  showHoverTooltip,
} from "@/utils/ui/tooltipHelp.ts";
import { getters, mutations, state } from "@/store/index.ts";
import { hasToolAccess } from "@/utils/users/toolAccess.ts";
import { getObjectProperty, setObjectProperty } from "@/utils/browser/object.ts";
import { normalizeDarkMode } from "@/utils/ui/theme.ts";
import HelpTooltipIcon from "@/components/ui/tooltip/HelpTooltipIcon.vue";
import ProfilePreferenceToggle from "@/components/settings/ProfilePreferenceToggle.vue";
import ProfileEnforceSwitch from "@/components/settings/ProfileEnforceSwitch.vue";
import ProfileEnforceableField from "@/components/settings/ProfileEnforceableField.vue";
import ToggleSwitch from "@/components/ui/controls/ToggleSwitch.vue";
import SettingsItem from "@/components/settings/SettingsItem.vue";
import SettingsAccordion from "@/components/settings/SettingsAccordion.vue";
import Languages from "@/components/settings/Languages.vue";
import ExpandDropdown from "@/components/ui/controls/ExpandDropdown.vue";
import ButtonGroup from "@/components/ui/controls/ButtonGroup.vue";
import SettingsButton from "@/components/settings/SettingsButton.vue";

/** @typedef {import("@/utils/ui/tooltipHelp.ts").TooltipEventSource} TooltipEventSource */

export default {
  name: "UserProfilePreferences",
  components: {
    HelpTooltipIcon,
    ToggleSwitch,
    SettingsItem,
    SettingsAccordion,
    Languages,
    ExpandDropdown,
    ButtonGroup,
    ProfilePreferenceToggle,
    ProfileEnforceSwitch,
    ProfileEnforceableField,
    SettingsButton,
  },
  provide() {
    return { profilePrefs: this };
  },
  props: {
    modelValue: {
      type: Object,
      required: true,
    },
    enforced: {
      type: Object,
      default: () => ({}),
    },
    enforceable: {
      type: Boolean,
      default: false,
    },
    disabled: {
      type: Boolean,
      default: false,
    },
    configLockedPaths: {
      type: Array,
      default: () => [],
    },
    showExtensionInputs: {
      type: Boolean,
      default: false,
    },
    showThumbnailMaster: {
      type: Boolean,
      default: false,
    },
    /** When true, enforced policy disables fields even for admin actors (e.g. admin user edit). */
    respectEnforcedPolicy: {
      type: Boolean,
      default: false,
    },
    /** Which settings group is expanded initially; null collapses all. */
    defaultExpandedSection: {
      type: String,
      default: "listingOptions",
    },
    /** `basic` shows a flat list of common options; `full` shows all categorized settings. */
    mode: {
      type: String,
      default: "full",
      validator: (value) => value === "basic" || value === "full",
    },
    sectionKey: {
      type: String,
      default: null,
    },
    /** Suppress the account options block when a parent renders UserDefaultsAccountSection alongside this component. */
    hideAccountOptions: {
      type: Boolean,
      default: false,
    },
  },
  emits: {
    "update:modelValue": (sections) => typeof sections === "object" && sections !== null,
    changed: (change) => typeof change?.section === "string",
    "enforced-change": (change) => typeof change?.section === "string",
    "theme-color": (color) => typeof color === "string",
    "locale-change": (locale) => typeof locale === "string",
  },
  data() {
    return {
      expandedSection: null,
      formDisablePreviews: "",
      formDisabledViewing: "",
      formDisableOfficeViewing: "",
      formHideExt: "",
      // one toggle per rich-text viewer; to cover another viewer add its field here
      preferEditorViewers: [
        { field: "preferEditorForMarkdown", filetype: "Markdown" },
        { field: "preferEditorForHtml", filetype: "HTML" },
      ],
    };
  },
  computed: {
    sections: {
      get() {
        return this.modelValue;
      },
      set(val) {
        this.$emit("update:modelValue", val);
      },
    },
    halloweenSeason() {
      return getters.eventThemeAvailable() === "halloween";
    },
    halloweenActive() {
      return getters.eventTheme() === "halloween";
    },
    editingOwnProfile() {
      return this.enforceable || !this.respectEnforcedPolicy;
    },
    onlyOfficeAvailable() {
      return globalVars.onlyOfficeUrl !== "";
    },
    showThemePicker() {
      if (state.themeCatalog.quota.disabled && !this.enforceable) {
        return false;
      }
      return this.themeOptions.length > 0;
    },
    showStudioLink() {
      return hasToolAccess("themeStudio") && !state.themeCatalog.quota.disabled;
    },
    colorChoices() {
      return [
        { label: this.$t("colors.blue"), value: "var(--blue)" },
        { label: this.$t("colors.red"), value: "var(--red)" },
        { label: this.$t("colors.green"), value: "var(--icon-green)" },
        { label: this.$t("colors.violet"), value: "var(--icon-violet)" },
        { label: this.$t("colors.yellow"), value: "var(--icon-yellow)" },
        { label: this.$t("colors.orange"), value: "var(--icon-orange)" },
      ];
    },
    themeOptions() {
      const catalog = state.themeCatalog;
      const options = [];
      for (const theme of catalog.system || []) {
        options.push({
          value: theme.id,
          label: `${this.$t("tools.themeStudio.systemThemes")}: ${theme.name}`,
        });
      }
      if (this.editingOwnProfile) {
        for (const theme of catalog.mine || []) {
          options.push({
            value: theme.id,
            label: `${this.$t("tools.themeStudio.myThemes")}: ${theme.name}`,
          });
        }
      }
      if (this.halloweenSeason) {
        options.push({
          value: "halloween",
          label: `halloween - ${this.$t("prompts.halloweenTitle")}`,
        });
      }
      return options;
    },
    motionPreviewVisible() {
      const p = this.sections.preview || {};
      return !!p.popup && (p.video || p.folder);
    },
    showThumbnailsForPreviews: {
      get() {
        const p = this.sections.preview || {};
        return !!(p.image || p.audio || p.video || p.motionVideoPreview || p.office || p.popup || p.folder || p.models);
      },
      set(enabled) {
        const next = { ...this.sections, preview: { ...(this.sections.preview || {}) } };
        if (enabled) {
          next.preview.image = true;
        } else {
          next.preview.image = false;
          next.preview.audio = false;
          next.preview.video = false;
          next.preview.motionVideoPreview = false;
          next.preview.office = false;
          next.preview.popup = false;
          next.preview.folder = false;
          next.preview.models = false;
        }
        this.sections = next;
      },
    },
    showToolsInSidebar: {
      get() {
        const v = this.sections.sidebar?.showTools;
        return v === undefined || v === null ? true : !!v;
      },
      set(val) {
        const next = { ...this.sections, sidebar: { ...(this.sections.sidebar || {}), showTools: val } };
        this.sections = next;
      },
    },
    darkMode: {
      get() {
        return normalizeDarkMode(this.sections.ui?.darkMode);
      },
      set(val) {
        const next = { ...this.sections, ui: { ...(this.sections.ui || {}), darkMode: val } };
        this.sections = next;
        this.emitSectionChange("ui", "darkMode");
      },
    },
    darkModeChoices() {
      return [
        { value: "auto", label: this.$t("profileSettings.darkModeSystem") },
        { value: "light", label: this.$t("profileSettings.darkModeLight") },
        { value: "dark", label: this.$t("profileSettings.darkModeDark") },
      ];
    },
    autoplayMedia: {
      get() {
        const v = this.sections.fileViewer?.autoplayMedia;
        return v === undefined || v === null ? true : !!v;
      },
      set(val) {
        const next = { ...this.sections, fileViewer: { ...(this.sections.fileViewer || {}), autoplayMedia: val } };
        this.sections = next;
      },
    },
    themeColorValue() {
      // halloween forces orange and we also block the theme buttons to prevent misleading indicator
      if (this.halloweenActive) {
        return "var(--icon-orange)";
      }
      return this.sections.ui?.themeColor || "";
    },
    localeValue() {
      return this.sections.ui?.locale || "";
    },
    selectedTheme: {
      get() {
        if (this.halloweenSeason && getters.eventTheme() === "halloween") {
          return "halloween";
        }
        return this.sections.ui?.customThemeId || "";
      },
      set(value) {
        if (value === "halloween") {
          mutations.enableEventThemes();
          return;
        }
        if (getters.eventTheme() === "halloween") {
          mutations.disableEventThemes();
        }
        const next = { ...this.sections, ui: { ...(this.sections.ui || {}), customThemeId: value } };
        this.sections = next;
      },
    },
    listingViewMode() {
      return this.sections.listing?.viewMode || "normal";
    },
    listingGallerySize() {
      const size = this.sections.listing?.gallerySize;
      return typeof size === "number" ? size : 3;
    },
  },
  watch: {
    modelValue: {
      deep: true,
      handler() {
        this.syncExtensionFormsFromSections();
      },
    },
  },
  created() {
    this.expandedSection = this.defaultExpandedSection || null;
  },
  mounted() {
    this.syncExtensionFormsFromSections();
    void mutations.syncThemeCatalog();
  },
  methods: {
    openThemeStudio() {
      mutations.setPreviousHistoryItem({
        name: "",
        source: "",
        path: "",
        returnTo: state.route.fullPath,
      });
      void this.$router.push("/tools/themeStudio");
    },
    syncExtensionFormsFromSections() {
      this.formHideExt = this.sections.listing?.hideFileExt || "";
      this.formDisablePreviews = this.sections.preview?.disablePreviewExt || "";
      this.formDisabledViewing = this.sections.fileViewer?.disableViewingExt || "";
      this.formDisableOfficeViewing = this.sections.fileViewer?.disableOnlyOfficeExt || "";
    },
    sectionStartsCollapsed(key) {
      if (this.sectionKey) {
        return this.sectionKey !== key;
      }
      return true;
    },
    sectionVisible(key) {
      if (!this.sectionKey) {
        return true;
      }
      return this.sectionKey === key;
    },
    enforcedFlag(section, field) {
      if (section === "account" && field.includes(".")) {
        const [head, ...rest] = field.split(".");
        if (head === "permissions") {
          const key = rest.join(".");
          const perms = getObjectProperty(getObjectProperty(this.enforced, "account"), "permissions");
          return !!getObjectProperty(perms, key);
        }
      }
      const sectionEnforced = getObjectProperty(this.enforced, section);
      return !!getObjectProperty(sectionEnforced, field);
    },
    configLockedPath(section, field) {
      return `${section}.${field}`;
    },
    isConfigLocked(section, field) {
      if (!this.configLockedPaths?.length) {
        return false;
      }
      return this.configLockedPaths.includes(this.configLockedPath(section, field));
    },
    fieldLocked(section, field) {
      if (getters.isAdmin() && !this.respectEnforcedPolicy) {
        return false;
      }
      if (this.isConfigLocked(section, field)) {
        return true;
      }
      return !this.enforceable && this.enforcedFlag(section, field);
    },
    valueDisabled(section, field) {
      if (this.disabled) {
        return true;
      }
      if (this.isConfigLocked(section, field)) {
        return true;
      }
      return this.fieldLocked(section, field);
    },
    enforcementDisabled(section, field) {
      if (this.disabled) {
        return true;
      }
      return this.isEnforcementLocked(section, field);
    },
    fieldDisabled(section, field) {
      return this.valueDisabled(section, field);
    },
    helpText(_section, _field, description) {
      return description || "";
    },
    configLockTooltip(section, field) {
      if (this.isConfigLocked(section, field)) {
        return this.$t("settings.lockedFromConfig");
      }
      return "";
    },
    isEnforcementLocked(section, field) {
      if (this.enforceable) {
        return false;
      }
      if (this.isConfigLocked(section, field)) {
        return false;
      }
      if (this.respectEnforcedPolicy && this.enforcedFlag(section, field)) {
        return true;
      }
      if (getters.isAdmin()) {
        return false;
      }
      return this.enforcedFlag(section, field);
    },
    /**
     * @param {TooltipEventSource} event
     * @param {string} section
     * @param {string} field
     * @returns {void}
     */
    showEnforcedTooltipIfLocked(event, section, field) {
      if (!this.fieldDisabled(section, field) || !this.isEnforcementLocked(section, field)) {
        return;
      }
      showHoverTooltip(this.$t("profileSettings.enforcedByAdmin"), event);
    },
    sectionBool(section, field) {
      if (section === "account" && field.includes(".")) {
        const [head, ...rest] = field.split(".");
        if (head === "permissions") {
          const key = rest.join(".");
          const perms = getObjectProperty(getObjectProperty(this.sections, "account"), "permissions");
          const val = getObjectProperty(perms, key);
          if (val === undefined || val === null) {
            return key === "download";
          }
          return !!val;
        }
      }
      const sectionData = getObjectProperty(this.sections, section);
      const val = getObjectProperty(sectionData, field);
      if (val === undefined || val === null) {
        return section === "preview";
      }
      return !!val;
    },
    setSectionBool(section, field, value) {
      if (section === "account" && field.includes(".")) {
        const [head, ...rest] = field.split(".");
        if (head === "permissions") {
          const key = rest.join(".");
          const next = {
            ...this.sections,
            account: {
              ...(this.sections.account || {}),
              permissions: {
                ...(this.sections.account?.permissions || {}),
                [key]: value,
              },
            },
          };
          this.sections = next;
          return;
        }
      }
      const sectionSnapshot = getObjectProperty(this.sections, section) || {};
      const updatedSection = setObjectProperty(sectionSnapshot, field, value);
      this.sections = setObjectProperty(this.sections, section, updatedSection);
    },
    emitSectionChange(section, field) {
      this.$emit("changed", { section, field });
    },
    emitEnforced(section, field, value) {
      this.$emit("enforced-change", { section, field, value });
    },
    onThumbnailMasterChange() {
      if (this.showThumbnailsForPreviews) {
        this.emitSectionChange("preview", "image");
        return;
      }
      const previewFields = [
        "image",
        "audio",
        "video",
        "motionVideoPreview",
        "office",
        "popup",
        "folder",
        "models",
      ];
      for (const field of previewFields) {
        this.emitSectionChange("preview", field);
      }
    },
    setColor(color) {
      const next = { ...this.sections, ui: { ...(this.sections.ui || {}), themeColor: color } };
      this.sections = next;
      this.$emit("theme-color", color);
      this.emitSectionChange("ui", "themeColor");
    },
    onThemeChange(value) {
      if (value === "halloween") {
        return;
      }
      this.emitSectionChange("ui", "customThemeId");
    },
    onLocaleChange(locale) {
      const next = { ...this.sections, ui: { ...(this.sections.ui || {}), locale } };
      this.sections = next;
      this.$emit("locale-change", locale);
      this.emitSectionChange("ui", "locale");
    },
    openDefaultViewPref() {
      const viewModeDisabled = this.fieldDisabled('listing', 'viewMode');
      const gallerySizeDisabled = this.fieldDisabled('listing', 'gallerySize');
      if (viewModeDisabled && gallerySizeDisabled) return;
      mutations.showPrompt({
        name: "default-view-prefs",
        props: {
          viewMode: this.listingViewMode,
          gallerySize: this.listingGallerySize,
          viewModeDisabled,
          gallerySizeDisabled,
        },
        confirm: ({ viewMode, gallerySize }) => {
          const nextListing = { ...(this.sections.listing || {}) };
          if (!viewModeDisabled) {
            nextListing.viewMode = viewMode;
          }
          if (!gallerySizeDisabled) {
            nextListing.gallerySize = gallerySize;
          }
          this.sections = { ...this.sections, listing: nextListing };
          if (!viewModeDisabled) {
            this.emitSectionChange("listing", "viewMode");
          }
          if (!gallerySizeDisabled) {
            this.emitSectionChange("listing", "gallerySize");
          }
        },
      });
    },
    hideTooltip() {
      hideInteractiveTooltip();
    },
    validateExtensions(value) {
      const normalized = String(value ?? "").trim();
      if (normalized === "" || normalized === "*") {
        return true;
      }
      const parts = normalized.split(/\s+/);
      const extensionRegex = /^\.\w+$/;
      return parts.every((part) => extensionRegex.test(part));
    },
    submitDisablePreviewsChange() {
      if (!this.validateExtensions(this.formDisablePreviews)) {
        notify.showError("Invalid input, does not match requirement.");
        return;
      }
      const next = {
        ...this.sections,
        preview: { ...(this.sections.preview || {}), disablePreviewExt: this.formDisablePreviews },
      };
      this.sections = next;
      this.emitSectionChange("preview", "disablePreviewExt");
    },
    submitDisabledViewingChange() {
      if (!this.validateExtensions(this.formDisabledViewing)) {
        notify.showError("Invalid input, does not match requirement.");
        return;
      }
      const next = {
        ...this.sections,
        fileViewer: { ...(this.sections.fileViewer || {}), disableViewingExt: this.formDisabledViewing },
      };
      this.sections = next;
      this.emitSectionChange("fileViewer", "disableViewingExt");
    },
    openNewFileTemplateEditor() {
      if (this.fieldDisabled('listing', 'newFileTemplate')) return;
      const current = getObjectProperty(getObjectProperty(this.sections, 'listing'), 'newFileTemplate') || [];
      mutations.showPrompt({
        name: "new-file-template",
        props: {
          items: [...current],
        },
        confirm: (updated) => {
          const next = {
            ...this.sections,
            listing: { ...(this.sections.listing || {}), newFileTemplate: updated },
          };
          this.sections = next;
          this.emitSectionChange("listing", "newFileTemplate");
        },
      });
    },
    submitHideExtChange() {
      if (!this.validateExtensions(this.formHideExt)) {
        notify.showError("Invalid input, does not match requirement.");
        return;
      }
      const next = {
        ...this.sections,
        listing: { ...(this.sections.listing || {}), hideFileExt: this.formHideExt },
      };
      this.sections = next;
      this.emitSectionChange("listing", "hideFileExt");
    },
    submitDisableOfficeViewingChange() {
      if (!this.validateExtensions(this.formDisableOfficeViewing)) {
        notify.showError("Invalid input, does not match requirement.");
        return;
      }
      const next = {
        ...this.sections,
        fileViewer: {
          ...(this.sections.fileViewer || {}),
          disableOnlyOfficeExt: this.formDisableOfficeViewing,
        },
      };
      this.sections = next;
      this.emitSectionChange("fileViewer", "disableOnlyOfficeExt");
    },
  },
};
</script>

<style scoped>
.disable-viewing {
  width: 100%;
}

.centered-with-tooltip {
  display: flex;
  justify-content: center;
  align-items: center;
}

.file-viewer-debug-office {
  margin-top: 0.5em;
}

.theme-color-group :deep(.button-group) {
  margin-left: 0;
  margin-right: 0;
}
</style>
