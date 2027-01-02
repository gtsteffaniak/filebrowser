import type { JsonValue } from "@/types/settings.ts";
import { reactive } from 'vue';
import { getObjectProperty } from "../browser/object.ts";

const STORAGE_KEY = 'editorConfig';

export interface EditorConfig {
  wrapEditorContent: boolean;
  wrapIndent: 'none' | 'aligned' | 'extra';
  keybinding: string;
  tabSize: number;
  overscroll: number;
  showIndentGuides: boolean;
  showGutter: boolean;
  fixedGutterWidth: boolean;
  showLineNumbers: boolean;
  relativeLineNumbers: boolean;
  customScrollbar: boolean;
  enableAutocompletion: boolean;
  enableLiveAutocompletion: boolean;
}

const DEFAULTS: EditorConfig = {
  wrapEditorContent: false,
  wrapIndent: 'none',
  keybinding: '',
  tabSize: 4,
  overscroll: 0,
  showIndentGuides: true,
  showGutter: true,
  fixedGutterWidth: true,
  showLineNumbers: true,
  relativeLineNumbers: false,
  customScrollbar: false,
  enableAutocompletion: true,
  enableLiveAutocompletion: false,
};

function load(): EditorConfig {
  try {
    const stored = localStorage.getItem(STORAGE_KEY);
    if (!stored) return { ...DEFAULTS };
    const parsed: JsonValue = JSON.parse(stored);
    if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) return { ...DEFAULTS };

    const validEntries = Object.entries(parsed).filter(
      ([key, value]) => Object.hasOwn(DEFAULTS, key) && typeof value === typeof getObjectProperty(DEFAULTS, key),
    );
    return { ...DEFAULTS, ...Object.fromEntries(validEntries) } as EditorConfig;
  } catch (_) {
    return { ...DEFAULTS };
  }
}

function persist(): void {
  try {
    localStorage.setItem(STORAGE_KEY, JSON.stringify(editorConfig));
  } catch (_) { /* ignore */ }
}

export const editorConfig: EditorConfig = reactive(load());

export function saveEditorConfig(partial: Partial<EditorConfig>): void {
  Object.assign(editorConfig, partial);
  persist();
}

export function resetEditorConfig(): void {
  Object.assign(editorConfig, DEFAULTS);
  persist();
}
