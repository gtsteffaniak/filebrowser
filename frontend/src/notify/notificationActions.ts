import type { NotificationButton, NotificationHistoryButton } from "@/notify/message.ts";
import { getters } from "@/store/index.ts";
import { getObjectProperty } from "@/utils/browser/object.ts";
import { goToItem } from "@/utils/files/url.ts";

export const GO_TO_ITEM_ACTION = "goToItem";

export function goToItemNotificationButton(
  label: string,
  source: string | null | undefined,
  path: string,
  isShare?: boolean | null,
): NotificationButton {
  const share = isShare ?? getters.isShare();
  const resolvedSource = source ?? null;
  return {
    label,
    primary: true,
    actionType: GO_TO_ITEM_ACTION,
    actionData: { source: resolvedSource, path, isShare: share },
    action: () => goToItem(resolvedSource, path, {}, false, share),
  };
}

type RestorableButton = NotificationHistoryButton & { action?: () => void };

export function restoreNotificationButtonAction(button: RestorableButton): (() => void) | null {
  if (typeof button._action === "function") {
    return button._action;
  }
  if (typeof button.action === "function") {
    return button.action;
  }
  if (button.actionType === GO_TO_ITEM_ACTION && button.actionData?.path) {
    const { source, path, isShare } = button.actionData;
    return () => goToItem(source ?? null, path, {}, false, isShare ?? getters.isShare());
  }
  return null;
}

export function resolveHistoryNotificationButtons(
  buttons: NotificationHistoryButton[] | null | undefined,
  activeButtons?: NotificationButton[] | null,
): NotificationHistoryButton[] | null {
  if (!buttons?.length) {
    return null;
  }

  const resolved = buttons.flatMap((button, index): NotificationHistoryButton[] => {
    const action = getObjectProperty(activeButtons, index)?.action ?? restoreNotificationButtonAction(button);
    return action ? [{ ...button, _action: action }] : [];
  });

  return resolved.length ? resolved : null;
}
