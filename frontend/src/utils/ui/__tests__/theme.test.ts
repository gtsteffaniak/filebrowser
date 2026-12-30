import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { DarkMode } from '@/types/settings.ts';
import { hasBlockedThemeCss } from "../theme.ts";

const { globalVarsMock } = vi.hoisted(() => ({
  globalVarsMock: { darkMode: false as DarkMode | boolean | null },
}));

vi.mock('@/utils/config/constants', () => ({
  globalVars: globalVarsMock,
}));

import { applyUserThemeCSS, defaultDarkMode, normalizeDarkMode, syncDocumentTheme, systemPrefersDark } from '../theme.ts';

describe('theme utils', () => {
  beforeEach(() => {
    globalVarsMock.darkMode = false;
    document.documentElement.className = '';
    document.documentElement.style.setProperty('--background', '#f5f5f5');
    document.head.innerHTML = '<meta name="theme-color" content="#000000">';
  });

  afterEach(() => {
    document.documentElement.className = '';
    document.head.innerHTML = '';
  });

  it('defaultDarkMode returns true only when globalVars.darkMode is true', () => {
    globalVarsMock.darkMode = false;
    expect(defaultDarkMode()).toBe(false);

    globalVarsMock.darkMode = true;
    expect(defaultDarkMode()).toBe(true);

    globalVarsMock.darkMode = null;
    expect(defaultDarkMode()).toBe(false);
  });

  it('applyUserThemeCSS writes textContent instead of interpolating HTML', () => {
    document.body.innerHTML = '<style id="user-selected-theme"></style>';
    applyUserThemeCSS('body { color: red; } </style><script>');
    expect(document.querySelector('#user-selected-theme')?.textContent).toBe('body { color: red; } </style><script>');
  });

  it('syncDocumentTheme toggles html class and updates theme-color from --background', () => {
    document.documentElement.style.setProperty('--background', '#141D24');

    syncDocumentTheme(true);
    expect(document.documentElement.classList.contains('dark-mode')).toBe(true);
    expect(document.querySelector('meta[name="theme-color"]')?.getAttribute('content')).toBe('#141D24');

    document.documentElement.style.setProperty('--background', '#f5f5f5');
    syncDocumentTheme(false);
    expect(document.documentElement.classList.contains('dark-mode')).toBe(false);
    expect(document.querySelector('meta[name="theme-color"]')?.getAttribute('content')).toBe('#f5f5f5');
  });
});

describe('auto dark mode support', () => {
  beforeEach(() => {
    globalVarsMock.darkMode = false;
  });

  afterEach(() => {
  });

  it('defaultDarkMode resolves string values from globalVars', () => {
    globalVarsMock.darkMode = 'dark';
    expect(defaultDarkMode()).toBe(true);

    globalVarsMock.darkMode = 'light';
    expect(defaultDarkMode()).toBe(false);

    globalVarsMock.darkMode = true;
    expect(defaultDarkMode()).toBe(true);

    globalVarsMock.darkMode = false;
    expect(defaultDarkMode()).toBe(false);
  });

  it('defaultDarkMode with "auto" follows matchMedia', () => {
    vi.stubGlobal('matchMedia', vi.fn(() => ({ matches: true })));
    globalVarsMock.darkMode = 'auto';
    expect(defaultDarkMode()).toBe(true);

    vi.stubGlobal('matchMedia', vi.fn(() => ({ matches: false })));
    expect(defaultDarkMode()).toBe(false);

    expect(systemPrefersDark()).toBe(false);
  });

  it('systemPrefersDark returns false when matchMedia is unavailable', () => {
    vi.stubGlobal('matchMedia', undefined);
    expect(systemPrefersDark()).toBe(false);
  });

  it('normalizeDarkMode maps legacy booleans and passes through strings', () => {
    expect(normalizeDarkMode(true)).toBe('dark');
    expect(normalizeDarkMode(false)).toBe('light');
    expect(normalizeDarkMode('auto')).toBe('auto');
    expect(normalizeDarkMode('dark')).toBe('dark');
    expect(normalizeDarkMode('light')).toBe('light');
    expect(normalizeDarkMode(undefined)).toBe('dark');
  });
});

const background = `#main { background: url('https://example.com/a.jpg?x=%2F') center/cover }`;

describe(hasBlockedThemeCss, () => {
  it("allows quoted https URLs only when URLs are allowed", () => {
    expect(hasBlockedThemeCss(background, true)).toBe(false);
    expect(hasBlockedThemeCss(background, false)).toBe(true);
  });

  it.each([
    `.a { background: url(https://example.com/a.png) }`,
    `.a { background: url("http://example.com/a.png") }`,
    `.a { background: image-set("https://example.com/a.png" 1x) }`,
    `@import "https://example.com/a.css";`,
    `.a { background: u\\72l("https://example.com/a.png") }`,
    `.a::after { content: "</style>" }`,
  ])("blocks %s", (source) => {
    expect(hasBlockedThemeCss(source, true)).toBe(true);
  });

  it("ignores comments and strings", () => {
    const source = `/* url(x) */ @media (width < 768px) { .a::after { content: "url( \\e5cd" } }`;
    expect(hasBlockedThemeCss(source, false)).toBe(false);
  });
});
