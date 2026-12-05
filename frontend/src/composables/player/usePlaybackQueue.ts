import { computed, onBeforeUnmount, ref, watch } from "vue";
import { useI18n } from "@/i18n/index.ts";
import { getters, mutations, state } from "@/store/index.ts";
import type { FileListItem } from "@/types/files.ts";
import {
  buildPlaybackQueue,
  clearPlaybackQueue,
  cyclePlaybackModes as cycleMode,
  getLoopIcon,
  getLoopLabel,
  getModeIcon,
  getModeLabel,
  toggleSingleLoop as nextSingleLoop,
} from "@/player/playback/playbackQueue.ts";

type ToastType = "mode" | "loop" | "cleared";
/** The fields the queue identifies items by */
type QueueItem = Pick<Partial<FileListItem>, "name" | "path" | "type">;

interface PlaybackQueueOptions {
  /** The file being played. */
  getReq: () => QueueItem;
  /** The listing of the folder the file lives in. */
  getListing: () => FileListItem[] | null | undefined;
  onQueueChange: () => void;
}

/** Queue, loop and playback modes, and the mode/loop toast. */
export function usePlaybackQueue({ getReq, getListing, onQueueChange }: PlaybackQueueOptions) {
  const { t } = useI18n();

  const queueCount = computed(() => state.playbackQueue.queue.length || 0);
  const playbackQueue = computed(() => state.playbackQueue.queue);
  const currentQueueIndex = computed(() => state.playbackQueue.currentIndex ?? -1);
  const playbackMode = computed(() => state.playbackQueue.mode);
  const loop = computed(() => state.playbackQueue.loop || "off");

  // --- Toast ---
  const toastVisible = ref(false);
  const toastCount = ref(0);
  /** 'mode' for the playback modes, 'loop' for loop, 'cleared' when the queue is cleared. */
  const toastType = ref<ToastType>("mode");
  let toastTimeout: ReturnType<typeof setTimeout> | null = null;

  function showToast(): void {
    if (toastTimeout) {
      clearTimeout(toastTimeout);
    }
    toastVisible.value = true;
    toastCount.value++;
    toastTimeout = setTimeout(() => {
      toastVisible.value = false;
    }, 1500);
  }

  const playbackModeMessage = computed(() => {
    if (toastType.value === "loop") {
      return getLoopLabel(loop.value);
    }
    if (toastType.value === "cleared") {
      return t("player.queueCleared");
    }
    return getModeLabel(playbackMode.value);
  });

  const toastIcon = computed(() => {
    if (toastType.value === "loop") {
      return getLoopIcon(loop.value);
    }
    if (toastType.value === "cleared") {
      return "delete";
    }
    return getModeIcon(playbackMode.value);
  });

  onBeforeUnmount(() => {
    if (toastTimeout) {
      clearTimeout(toastTimeout);
    }
  });

  // --- Queue actions ---
  function showQueuePrompt(): void {
    mutations.showPrompt({ name: "PlaybackQueue" });
  }

  function toggleSingleLoop(): void {
    mutations.setPlaybackQueue({
      queue: playbackQueue.value,
      currentIndex: currentQueueIndex.value,
      mode: playbackMode.value,
      loop: nextSingleLoop(loop.value),
    });
  }

  function cyclePlaybackModes(): void {
    const listing = getListing();
    if (!listing) return;
    cycleMode(playbackMode.value, {
      listing,
      currentItem: getReq(),
      isShare: getters.isShare(),
    });
  }

  function setupPlaybackQueue(): void {
    const listing = getListing();
    const req = getReq();
    if (!listing || !req) return;
    const mode = state.playbackQueue.mode || "single";
    const { queue, currentIndex } = buildPlaybackQueue(listing, req, mode, getters.isShare());
    mutations.setPlaybackQueue({ queue, currentIndex, mode, loop: loop.value });
  }

  const getCurrentItemId = (): string | undefined => {
    const item = getReq();
    return getters.isShare() ? item?.name : item?.path;
  };

  // Keep the queue in sync with the listing: refresh matching items in place, otherwise rebuild.
  watch(
    [getListing, getCurrentItemId],
    ([newListing]) => {
      if (!newListing?.length) return;
      const isShare = getters.isShare();
      const getId = (item: Partial<FileListItem>): string | undefined => (isShare ? item.name : item.path);
      const mediaFiles = newListing.filter((item) => /^(audio|video)\//.test(item.type || ""));
      const queue = state.playbackQueue.queue;
      const mode = state.playbackQueue.mode;

      if (queue.length && mediaFiles.length === queue.length) {
        const currIds = mediaFiles.map(getId);
        const queIds = queue.map(getId);
        let match: boolean;
        if (mode === "shuffle") {
          const set = new Set(queIds);
          match = currIds.every((id) => set.has(id));
        } else {
          match = currIds.every((id, i) => id === queIds.at(i));
        }
        if (match) {
          const byId = new Map(mediaFiles.map((item) => [getId(item), item]));
          const refreshed = queue.map((item) => byId.get(getId(item)) || item);
          const currentItemId = getId(getReq());
          const newIndex = refreshed.findIndex((item) => getId(item) === currentItemId);
          mutations.setPlaybackQueue({
            queue: refreshed,
            currentIndex: newIndex !== -1 ? newIndex : state.playbackQueue.currentIndex,
            mode,
            loop: loop.value,
          });
          onQueueChange();
          return;
        }
      }
      setupPlaybackQueue();
      onQueueChange();
    },
    { immediate: true },
  );

  watch(playbackMode, (newMode, oldMode) => {
    if (newMode === oldMode) return;
    if (oldMode !== undefined) {
      toastType.value = newMode === "single" ? "cleared" : "mode";
      showToast();
    }
    onQueueChange();
  });
  watch(loop, (newVal, oldVal) => {
    if (newVal === oldVal) return;
    toastType.value = "loop";
    showToast();
    onQueueChange();
  });
  watch(currentQueueIndex, onQueueChange);

  function setPlaybackMode(value: "single" | "sequential" | "shuffle"): void {
    if (value === "single") {
      clearPlaybackQueue();
      return;
    }
    const listing = getListing();
    if (!listing) return;
    cycleMode(playbackMode.value, {
      listing,
      currentItem: getReq(),
      isShare: getters.isShare(),
      targetMode: value,
    });
  }

  function setLoop(value: "off" | "all" | "single"): void {
    if (value === loop.value) return;
    mutations.setPlaybackQueue({
      queue: playbackQueue.value,
      currentIndex: currentQueueIndex.value,
      mode: playbackMode.value,
      loop: value,
    });
  }

  return {
    queueCount,
    playbackQueue,
    currentQueueIndex,
    playbackMode,
    loop,
    toastVisible,
    toastCount,
    toastType,
    toastIcon,
    playbackModeMessage,
    showQueuePrompt,
    toggleSingleLoop,
    cyclePlaybackModes,
    setupPlaybackQueue,
    setPlaybackMode,
    setLoop,
  };
}
