/** Chromium/Android OOPIF PDF behavior (#2081); Firefox/Safari excluded. */
export function isChromiumBasedBrowser(): boolean {
  const ua = navigator.userAgent;
  if (/Firefox|FxiOS/i.test(ua)) {
    return false;
  }
  if (/Safari/i.test(ua) && !/Chrome|CriOS|Chromium|EdgA|EdgiOS/i.test(ua)) {
    return false;
  }
  return /Chrome|Chromium|EdgA|EdgiOS|OPR|SamsungBrowser/i.test(ua);
}
