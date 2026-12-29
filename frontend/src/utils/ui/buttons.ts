const FADE_MS = 100;
const SUCCESS_MS = 500;

function findIcon(button: string): HTMLElement | null {
  return document.querySelector<HTMLElement>(`#${button}-button > i`);
}

/** Fades the icon out, applies the change, then fades it back in. */
function swapIcon(el: HTMLElement, change: () => void, then?: () => void): void {
  el.style.opacity = "0";
  setTimeout(() => {
    change();
    el.style.opacity = "1";
    then?.();
  }, FADE_MS);
}

function restoreIcon(el: HTMLElement): void {
  const { icon } = el.dataset;
  if (icon !== undefined) {
    el.textContent = icon;
  }
}

function loading(button: string): void {
  const el = findIcon(button);
  if (!el || el.textContent === "autorenew" || el.textContent === "done") {
    return;
  }

  el.dataset.icon = el.textContent ?? "";
  swapIcon(el, () => {
    el.classList.add("spin");
    el.textContent = "autorenew";
  });
}

function done(button: string): void {
  const el = findIcon(button);
  if (!el) {
    return;
  }

  swapIcon(el, () => {
    el.classList.remove("spin");
    restoreIcon(el);
  });
}

function success(button: string): void {
  const el = findIcon(button);
  if (!el) {
    return;
  }

  swapIcon(
    el,
    () => {
      el.classList.remove("spin");
      el.textContent = "done";
    },
    () => setTimeout(() => swapIcon(el, () => restoreIcon(el)), SUCCESS_MS),
  );
}

export default {
  loading,
  done,
  success,
};
