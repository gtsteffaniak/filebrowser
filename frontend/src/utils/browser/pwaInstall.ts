import { ref } from "vue";

export interface BeforeInstallPromptEvent extends Event {
  prompt(): Promise<void>;
  readonly userChoice: Promise<{ outcome: "accepted" | "dismissed" }>;
}

declare global {
  interface Window {
    /** Captured by the inline script in index.html. */
    __pwaDeferredPrompt?: BeforeInstallPromptEvent | null;
  }
  interface WindowEventMap {
    beforeinstallprompt: BeforeInstallPromptEvent;
  }
  interface Navigator {
    /** iOS Safari only. */
    readonly standalone?: boolean;
  }
}

let deferredPrompt: BeforeInstallPromptEvent | null = null;
let initialized = false;

/** Reactive flag for Vue components. */
export const installAvailable = ref(false);

function syncAvailability(): void {
  installAvailable.value = deferredPrompt !== null && !isStandalone();
}

export function isStandalone(): boolean {
  if (typeof window === "undefined") {
    return false;
  }
  return (
    window.matchMedia("(display-mode: standalone)").matches ||
    window.navigator.standalone === true
  );
}

function storeDeferredPrompt(event: BeforeInstallPromptEvent): void {
  event.preventDefault();
  deferredPrompt = event;
  window.__pwaDeferredPrompt = event;
  syncAvailability();
}

export function initPwaInstall(): void {
  if (initialized || typeof window === "undefined") {
    return;
  }
  initialized = true;

  const recoverCapturedPrompt = () => {
    if (window.__pwaDeferredPrompt) {
      storeDeferredPrompt(window.__pwaDeferredPrompt);
    }
  };

  // The prompt may have fired before the bundle loaded.
  recoverCapturedPrompt();

  window.addEventListener("beforeinstallprompt", storeDeferredPrompt);

  window.addEventListener("pwa-install-available", recoverCapturedPrompt);

  window.addEventListener("appinstalled", () => {
    deferredPrompt = null;
    window.__pwaDeferredPrompt = null;
    syncAvailability();
  });

  syncAvailability();
}

export async function promptInstall(): Promise<boolean> {
  if (!deferredPrompt) {
    return false;
  }

  const promptEvent = deferredPrompt;
  deferredPrompt = null;
  window.__pwaDeferredPrompt = null;
  syncAvailability();

  await promptEvent.prompt();
  const { outcome } = await promptEvent.userChoice;
  return outcome === "accepted";
}
