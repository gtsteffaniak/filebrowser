import { computed, onScopeDispose, reactive, ref, watch } from "vue";
import { useI18n } from "@/i18n/index.ts";
import { getters, mutations, state } from "@/store/index.ts";
import { notify } from "@/notify/index.ts";
import { formatHttpError } from "@/api/utils.ts";
import { copyThemeToPrivate, copyThemeToSystem, createTheme, deleteTheme, getTheme, updateTheme } from "@/api/themes.ts";
import type { ThemeDetail } from "@/types/themes.ts";
import { hasBlockedThemeCss } from "@/utils/ui/theme.ts";

const EXAMPLE = `:root {
  --primaryColor: #00796b;
}
`;

export type ThemeAction = "open" | "new" | "copy" | "save" | "rename" | "publish" | "delete" | "discard";

export function useThemeDraft() {
  const { t } = useI18n();
  const openTheme = ref<ThemeDetail>();
  const draftSource = ref("");
  const busy = ref(false);
  const error = ref("");
  const quota = computed(() => state.themeCatalog.quota);
  const catalog = computed(() => [
    ...state.themeCatalog.system.filter(theme => theme.id !== "thm_bundled_default"),
    ...state.themeCatalog.mine,
  ]);
  const readOnly = computed(() => openTheme.value?.readOnly ?? true);
  const dirty = computed(() => !!openTheme.value && draftSource.value !== openTheme.value.source);
  const sourceBytes = computed(() => new TextEncoder().encode(draftSource.value).length);
  const canCopyToSystem = computed(() => getters.isAdmin() && openTheme.value?.scope === "private");
  const invalid = computed(() => hasBlockedThemeCss(draftSource.value, getters.isAdmin() || openTheme.value?.scope === "system"));

  // A reload replaces the Ace buffer, while saving preserves its undo stack.
  const bufferVersion = ref(0);
  let disposed = false;
  let generation = 0;

  function confirmDiscard() {
    return !dirty.value || window.confirm(t("tools.themeStudio.discard"));
  }

  function load(theme?: ThemeDetail) {
    if (disposed) return;
    generation++;
    openTheme.value = theme;
    draftSource.value = theme?.source || "";
    bufferVersion.value++;
    error.value = "";
    mutations.setThemeStudioActiveThemeId(theme?.id ?? null);
    mutations.setThemeStudioDirty(false);
  }

  watch(dirty, value => mutations.setThemeStudioDirty(value), { immediate: true });
  onScopeDispose(() => {
    disposed = true;
    mutations.setThemeStudioActiveThemeId(null);
    mutations.setThemeStudioDirty(false);
  });

  async function initialize() {
    busy.value = true;
    try {
      await mutations.syncThemeCatalog();
    } catch (e) {
      notify.showError(formatHttpError(e));
    } finally {
      busy.value = false;
    }
  }

  // Toolbar saves and prompt actions share revision and dirty-buffer checks.
  async function apply(action: ThemeAction, id: string, name: string) {
    if (busy.value) return false;
    const current = openTheme.value;
    const deletingCurrent = action === "delete" && id === current?.id;
    if ((deletingCurrent || ["open", "copy", "new"].includes(action)) && !confirmDiscard()) return false;
    busy.value = true;
    const started = generation;
    const loadIfCurrent = (theme?: ThemeDetail) => {
      if (started === generation) load(theme);
    };
    let reopenGeneration: number | undefined;
    try {
      switch (action) {
        case "open":
          loadIfCurrent(await getTheme(id));
          return true;
        case "discard":
          load(current);
          return true;
        case "new":
          loadIfCurrent(await createTheme(name, EXAMPLE));
          break;
        case "copy":
          loadIfCurrent(await copyThemeToPrivate(id, name));
          break;
        case "save": {
          if (!current || current.readOnly || invalid.value) return false;
          const saved = await updateTheme(current.id, name, draftSource.value, current.revision);
          if (openTheme.value === current) openTheme.value = saved;
          error.value = "";
          break;
        }
        case "rename": {
          const detail = current?.id === id ? current : await getTheme(id);
          if (!detail || detail.readOnly || !name.trim()) return false;
          const source = current?.id === id ? draftSource.value : detail.source;
          const updated = await updateTheme(detail.id, name.trim(), source, detail.revision);
          if (current?.id === id && openTheme.value === current) openTheme.value = updated;
          break;
        }
        case "publish": {
          const detail = current?.id === id ? current : await getTheme(id);
          if (!detail || !getters.isAdmin() || detail.scope !== "private" || (current?.id === id && dirty.value)) return false;
          await copyThemeToSystem(detail.id, name, detail.revision);
          break;
        }
        case "delete": {
          const target = catalog.value.find(theme => theme.id === id);
          if (!target || target.bundled || (target.scope === "system" && !getters.isAdmin())) return false;
          await deleteTheme(id, deletingCurrent && current ? current.revision : target.revision);
          if (deletingCurrent && started === generation) {
            load();
            reopenGeneration = generation;
          }
          break;
        }
      }
      await mutations.syncThemeCatalog();
      if ((action === "save" || action === "rename" || action === "delete") && id === state.user.customThemeId) {
        await mutations.syncAppliedTheme();
      }
      if (reopenGeneration === generation) {
        const next = catalog.value.find(theme => theme.id !== current?.id);
        if (next) {
          const theme = await getTheme(next.id);
          if (reopenGeneration === generation) load(theme);
        }
      }
      notify.showSuccessToast(t("settings.settingsUpdated"));
      return true;
    } catch (e) {
      notify.showError(formatHttpError(e));
      return false;
    } finally {
      busy.value = false;
    }
  }
  return reactive({
    openTheme, catalog, quota, draftSource, sourceBytes, busy, dirty, invalid, error,
    canCopyToSystem, readOnly, bufferVersion, initialize, apply, confirmDiscard, load,
  });
}

export type ThemeDraft = ReturnType<typeof useThemeDraft>;
