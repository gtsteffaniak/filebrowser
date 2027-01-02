import { onBeforeUnmount, onMounted, ref, toRaw } from "vue";
import { fetchFiles, getPreviewURL } from "@/api/resources.ts";
import { ensureViewToken, requestViewIdentity } from "@/api/viewToken.ts";
import { router } from "@/router/index.ts";
import { getters, mutations, state } from "@/store/index.ts";
import type { FileListItem, ReqObject } from "@/types/files.ts";
import { navigatePlaybackQueue } from "@/player/playback/playbackQueue.ts";
import { goToItem, removeLastDir } from "@/utils/files/url.ts";

interface PreviewNavigationOptions {
  onBeforeTeardown?: () => void;
  canDelete?: () => boolean;
}

/** Listing context, prev/next nav, close and key handling */
export function usePreviewNavigation(options: PreviewNavigationOptions = {}) {
  const listing = ref<FileListItem[] | null>(null);
  const listingKey = ref<string | null>(null);
  const listingIsFailureFallback = ref(false);
  let adoptedParentItems: FileListItem[] | null = null;
  let unmounted = false;
  let previewGeneration = 0;

  function listingContextKey(directoryPath: string): string {
    return getters.isShare()
      ? `share:${state.shareInfo?.hash || ""}:${directoryPath}`
      : `source:${state.req?.source || ""}:${directoryPath}`;
  }

  /**
   * Prepares the listing for the current request: drops it when the directory
   * context changed, refreshes the view token, then adopts the listing that
   * came with the request, if any.
   */
  async function loadListingContext(isStale?: () => boolean) {
    if (!state.req) return;
    const currentDirectoryPath = removeLastDir(state.req.path) || "/";
    const currentListingKey = listingContextKey(currentDirectoryPath);
    if (listingKey.value !== currentListingKey) {
      listing.value = null;
      listingIsFailureFallback.value = false;
    }

    if (state.req.type !== "directory" && !getters.fileViewingDisabled(state.req.name ?? "")) {
      const viewIdentity = requestViewIdentity(state.req);
      try {
        const viewToken = await ensureViewToken(state.req.source);
        if (viewToken && state.req && requestViewIdentity(state.req) === viewIdentity) {
          mutations.setRequestViewToken(viewToken);
        }
      } catch (err) {
        console.warn("Failed to refresh view token for preview:", err);
      }
    }
    if (unmounted || isStale?.() || !state.req) return;
    const parentItems = state.req.parentDirItems;
    const hasNewParentItems = Boolean(parentItems) && toRaw(parentItems) !== adoptedParentItems;
    if (!listing.value || listingIsFailureFallback.value || hasNewParentItems) {
      // The request may have moved to another directory while the token refresh was pending.
      if (listingContextKey(removeLastDir(state.req.path) || "/") !== currentListingKey) {
        return;
      }
      if (parentItems) {
        listing.value = parentItems;
        adoptedParentItems = toRaw(parentItems);
        listingKey.value = currentListingKey;
        listingIsFailureFallback.value = false;
      } else if (!listing.value && state.req.items) {
        listing.value = state.req.items;
        listingKey.value = currentListingKey;
      }
    }
  }

  /** Loads the folder listing if needed and sets up prev/next navigation for the current file. */
  async function updatePreview(isStale?: () => boolean) {
    if (!state.req) return;
    const generation = ++previewGeneration;
    const isInactive = () => unmounted || generation !== previewGeneration || !!isStale?.();
    const expectedPath = state.req.path;
    let directoryPath = removeLastDir(state.req.path);

    if (!directoryPath || directoryPath === "") {
      directoryPath = "/";
    }
    const expectedListingKey = listingContextKey(directoryPath);

    if (!listing.value || listingIsFailureFallback.value) {
      // Try to use pre-fetched parent directory items first
      if (state.req.parentDirItems) {
        listing.value = state.req.parentDirItems;
        listingIsFailureFallback.value = false;
      } else if (directoryPath !== state.req.path) {
        try {
          const res: { items?: FileListItem[] } = await fetchFiles(state.req.source, directoryPath);
          if (
            isInactive() ||
            !state.req ||
            state.req.path !== expectedPath ||
            listingContextKey(directoryPath) !== expectedListingKey
          ) {
            return;
          }
          listing.value = res.items ?? [];
          listingIsFailureFallback.value = false;
        } catch (error) {
          if (
            isInactive() ||
            !state.req ||
            state.req.path !== expectedPath ||
            listingContextKey(directoryPath) !== expectedListingKey
          ) {
            return;
          }
          console.error("error Preview.vue", error);
          listing.value = [state.req as FileListItem];
          listingIsFailureFallback.value = true;
        }
      } else {
        listing.value = [state.req as FileListItem];
        listingIsFailureFallback.value = false;
      }
    }
    if (isInactive()) return;
    if (!listing.value) {
      listing.value = [state.req as FileListItem];
    }
    listingKey.value = listingContextKey(directoryPath);

    // Setup navigation using the new state management
    mutations.setupNavigation({
      listing: listing.value,
      currentItem: state.req,
      directoryPath: directoryPath,
    });
  }

  function selectCurrentItem() {
    mutations.resetSelected();
    if (!state.req) return;
    mutations.addSelected({
      name: state.req.name,
      path: state.req.path,
      size: state.req.size,
      type: state.req.type,
      source: state.req.source,
      modified: state.req.modified,
      created: state.req.created,
      hasPreview: state.req.hasPreview,
    } as FileListItem);
  }

  function navigatePrevious() {
    if (getters.isPreviewPlaybackQueueNavMode()) {
      if (!getters.playbackQueueCanGoPrevious()) {
        return;
      }
      navigatePlaybackQueue(-1);
      return;
    }
    if (state.navigation.previousLink) {
      mutations.setNavigationTransitioning(true);
      router.replace({ path: state.navigation.previousLink });
    }
  }

  function navigateNext() {
    if (getters.isPreviewPlaybackQueueNavMode()) {
      if (!getters.playbackQueueCanGoNext()) {
        return;
      }
      navigatePlaybackQueue(1);
      return;
    }
    if (state.navigation.nextLink) {
      mutations.setNavigationTransitioning(true);
      router.replace({ path: state.navigation.nextLink });
    }
  }

  function isCurrentPreviewItem(item: { source?: string; path?: string; returnTo?: string }) {
    const current = state.req;
    if (!item?.path || !current?.path || item.returnTo) return false;
    return item.source === current.source && item.path === current.path;
  }

  function exitPreviewFromImageGesture() {
    mutations.closeHovers();
    const prev = state.previousHistoryItem;
    mutations.setPreviousHistoryItem(null);
    if (prev?.name && !isCurrentPreviewItem(prev)) {
      goToItem(prev.source, prev.path, prev, false, prev.isShare);
      return;
    }
    const parentPath = removeLastDir(state.route.path);
    router.push({ path: parentPath });
  }

  function close() {
    if (state.previousHistoryItem?.name) {
      exitPreviewFromImageGesture();
      return;
    }
    mutations.replaceRequest({} as ReqObject); // Reset request data
    const uri = `${removeLastDir(state.route.path)}/`;
    router.push({ path: uri });
  }

  function showDeletePrompt() {
    const item = state.req;
    if (!item) return;
    const previewUrl = item.hasPreview
      ? getPreviewURL(item.source, item.path ?? "", { modified: item.modified })
      : null;
    mutations.showPrompt({
      name: "delete",
      props: {
        items: [
          {
            source: item.source,
            path: item.path,
            type: item.type,
            size: item.size,
            modified: item.modified,
            created: item.created,
            hasPreview: item.hasPreview,
            previewUrl: previewUrl,
          },
        ],
      },
    });
  }

  function keyEvent(event: KeyboardEvent) {
    if (getters.currentPromptName() || event.repeat) {
      return;
    }
    const { key, altKey } = event;

    let shortcut = key;
    if (altKey) shortcut = `Alt+${key}`;

    switch (shortcut) {
      case "Alt+ArrowUp":
        event.preventDefault();
        close();
        break;
      case "Escape":
      case "Backspace":
        close();
        break;
      case "Delete":
        if (options.canDelete && !options.canDelete()) {
          break;
        }
        showDeletePrompt();
        break;
    }
  }

  onMounted(() => {
    window.addEventListener("keydown", keyEvent);
  });

  onBeforeUnmount(() => {
    unmounted = true;
    window.removeEventListener("keydown", keyEvent);
    options.onBeforeTeardown?.();
    mutations.clearNavigation();
  });

  return {
    listing,
    listingKey,
    listingContextKey,
    loadListingContext,
    updatePreview,
    selectCurrentItem,
    navigatePrevious,
    navigateNext,
    exitPreviewFromImageGesture,
    close,
    showDeletePrompt,
  };
}
