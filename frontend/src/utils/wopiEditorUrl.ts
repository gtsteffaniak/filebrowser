// Adds the parameters FileBrowser decides on the client to a WOPI editor URL
// from the backend (POST /api/wopi/session).
//
// Collabora Online takes its initial theme from `ui_defaults=UITheme=dark|light`
// (a user who picked a theme in Collabora itself keeps their choice). Not its
// `darkTheme` URL parameter: that one sets a default Collabora then ignores,
// and overrides ui_defaults when both are given. The backend can't decide the
// theme: the "auto" theme follows the browser's system preference.
export function wopiEditorUrl(actionUrl: string, product: string, dark: boolean): string {
  if (product !== "collabora") {
    return actionUrl;
  }
  const url = new URL(actionUrl);
  url.searchParams.set("ui_defaults", `UITheme=${dark ? "dark" : "light"}`);
  return url.toString();
}
