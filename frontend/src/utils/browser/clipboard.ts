import i18n from "@/i18n/index.ts";
import { notify } from "@/notify/index.ts";

/** execCommand is deprecated, but still works on insecure connections. */
function copyWithExecCommand(text: string): void {
  const textArea = document.createElement("textarea");
  textArea.value = text;
  textArea.style.position = "fixed";
  textArea.style.opacity = "0";
  document.body.appendChild(textArea);
  try {
    textArea.focus();
    textArea.select();
    if (!document.execCommand("copy")) {
      throw new Error("execCommand returned false");
    }
  } finally {
    textArea.remove();
  }
}

/** Copies text to the clipboard and reports whether it succeeded. */
export async function copyToClipboard(text: string): Promise<boolean> {
  const successMessage = i18n.global.t("buttons.copySuccess");

  if (navigator.clipboard) {
    try {
      await navigator.clipboard.writeText(text);
      notify.showSuccessToast(successMessage);
      return true;
    } catch {
      // Fall back to execCommand.
    }
  }

  try {
    copyWithExecCommand(text);
    notify.showSuccessToast(successMessage);
    return true;
  } catch (err) {
    // Shows the text so it can be copied by hand. Not an error toast, to keep the console clean.
    notify.showSuccess(`${i18n.global.t("buttons.copyFailed")}:\n\n${text}`);
    console.error("Copy failed:", err);
    return false;
  }
}
