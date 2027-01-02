import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

type UserMock = { username: string; darkMode?: boolean | string | null; locale?: string };

const { stateMock, globalVarsMock } = vi.hoisted(() => ({
  stateMock: {
    user: { username: '', darkMode: true } as UserMock | null,
    shareInfo: null as { enforceDarkLightMode: string } | null,
    disableEventThemes: false,
    systemDark: false,
    route: { path: '/login' },
  },
  globalVarsMock: { darkMode: false as boolean | string, noAuth: false, eventBasedThemes: false },
}));

vi.mock('../state', () => ({ state: stateMock }));
vi.mock('../mutations', () => ({
  mutations: {
    updateCurrentUser: vi.fn(),
  },
}));
vi.mock('@/utils/config/constants', () => ({ globalVars: globalVarsMock, previewViews: [], tools: () => [] }));
vi.mock('@/i18n', () => ({
  default: { global: { t: (key: string) => key } },
  detectLocale: () => 'en',
}));
vi.mock('@/utils/files/url.ts', () => ({
  buildItemUrl: vi.fn(),
  removeLeadingSlash: vi.fn((value) => value),
  removePrefix: vi.fn((value) => value),
}));
vi.mock('@/utils/files/files.ts', () => ({ getFileExtension: vi.fn() }));
vi.mock('@/utils/files/mimetype', () => ({
  getTypeInfo: vi.fn(),
  isHtmlMimeType: vi.fn(),
  isRichTextPreviewMimeType: vi.fn(),
}));
vi.mock('@/utils/listing/moment', () => ({ fromNow: vi.fn() }));
vi.mock('@/utils/browser/object.ts', () => ({
  getNestedProperty: vi.fn(),
  getObjectProperty: vi.fn(),
}));

import { getters } from '../getters.ts';

describe('getters.isDarkMode logged-out behavior', () => {
  beforeEach(() => {
    stateMock.user = { username: '', darkMode: true, locale: 'en' };
    stateMock.shareInfo = null;
    stateMock.disableEventThemes = false;
    stateMock.route = { path: '/login' };
    globalVarsMock.darkMode = false;
    globalVarsMock.noAuth = false;
    globalVarsMock.eventBasedThemes = false;
  });

  afterEach(() => {
    vi.useRealTimers();
  });

  it('uses userDefaults (globalVars.darkMode) when not logged in', () => {
    globalVarsMock.darkMode = false;
    expect(getters.isDarkMode()).toBe(false);

    globalVarsMock.darkMode = true;
    expect(getters.isDarkMode()).toBe(true);
  });

  it('uses user preference when logged in', () => {
    stateMock.user = { username: 'alice', darkMode: false, locale: 'en' };
    globalVarsMock.darkMode = true;
    expect(getters.isDarkMode()).toBe(false);

    stateMock.user.darkMode = true;
    expect(getters.isDarkMode()).toBe(true);
  });

  it('anonymous user on a non-share page follows userDefaults', () => {
    stateMock.user = { username: 'anonymous', darkMode: true, locale: 'en' };
    globalVarsMock.darkMode = false;
    expect(getters.isDarkMode()).toBe(false);

    stateMock.user.darkMode = false;
    globalVarsMock.darkMode = true;
    expect(getters.isDarkMode()).toBe(true);
  });

  it('anonymous public share initialized light follows preference changes against a dark server default', () => {
    stateMock.route = { path: '/public/share/hash/testdata/' };
    stateMock.shareInfo = { enforceDarkLightMode: '' };
    stateMock.user = { username: 'anonymous', darkMode: false, locale: 'en' };
    globalVarsMock.darkMode = true;
    expect(getters.isDarkMode()).toBe(false);

    stateMock.user.darkMode = true;
    expect(getters.isDarkMode()).toBe(true);
  });

  it('anonymous public share initialized dark follows preference changes against a light server default', () => {
    stateMock.route = { path: '/public/share/hash/1file1.txt' };
    stateMock.shareInfo = { enforceDarkLightMode: '' };
    stateMock.user = { username: 'anonymous', darkMode: true, locale: 'en' };
    globalVarsMock.darkMode = false;
    expect(getters.isDarkMode()).toBe(true);

    stateMock.user.darkMode = false;
    expect(getters.isDarkMode()).toBe(false);
  });

  it('enforced share dark and light settings override the opposite anonymous preference', () => {
    stateMock.route = { path: '/public/share/hash/testdata/' };
    stateMock.user = { username: 'anonymous', darkMode: false, locale: 'en' };
    globalVarsMock.darkMode = false;
    stateMock.shareInfo = { enforceDarkLightMode: 'dark' };
    expect(getters.isDarkMode()).toBe(true);

    stateMock.user.darkMode = true;
    globalVarsMock.darkMode = true;
    stateMock.shareInfo = { enforceDarkLightMode: 'light' };
    expect(getters.isDarkMode()).toBe(false);
  });

  it('an unenforced share follows the anonymous preference', () => {
    stateMock.route = { path: '/public/share/hash/' };
    stateMock.user = { username: 'anonymous', darkMode: true, locale: 'en' };
    globalVarsMock.darkMode = false;
    stateMock.shareInfo = null;
    expect(getters.isDarkMode()).toBe(true);

    stateMock.shareInfo = { enforceDarkLightMode: '' };
    stateMock.user.darkMode = false;
    globalVarsMock.darkMode = true;
    expect(getters.isDarkMode()).toBe(false);
  });

  it('uses the server default until a share user has a boolean darkMode preference', () => {
    stateMock.route = { path: '/public/share/hash/testdata/' };
    globalVarsMock.darkMode = true;
    stateMock.user = null;
    expect(getters.isDarkMode()).toBe(true);

    globalVarsMock.darkMode = false;
    expect(getters.isDarkMode()).toBe(false);

    stateMock.user = { username: 'anonymous', locale: 'en' };
    globalVarsMock.darkMode = true;
    expect(getters.isDarkMode()).toBe(true);

    stateMock.user.darkMode = null;
    expect(getters.isDarkMode()).toBe(true);

    stateMock.user.darkMode = 'true';
    globalVarsMock.darkMode = false;
    expect(getters.isDarkMode()).toBe(false);
  });

  it('does not force dark mode during seasonal themes; the preference still applies', () => {
    vi.useFakeTimers();
    vi.setSystemTime(new Date(2026, 9, 31, 12, 0, 0));
    globalVarsMock.eventBasedThemes = true;
    globalVarsMock.darkMode = false;
    stateMock.disableEventThemes = false;
    stateMock.user = { username: 'alice', darkMode: false, locale: 'en' };
    expect(getters.isDarkMode()).toBe(false);

    stateMock.user.darkMode = true;
    expect(getters.isDarkMode()).toBe(true);

    stateMock.user = { username: '', darkMode: true, locale: 'en' };
    expect(getters.isDarkMode()).toBe(false);

    globalVarsMock.darkMode = true;
    expect(getters.isDarkMode()).toBe(true);

    globalVarsMock.darkMode = false;
    stateMock.user = { username: 'alice', darkMode: false, locale: 'en' };
    stateMock.disableEventThemes = true;
    expect(getters.isDarkMode()).toBe(false);

    stateMock.disableEventThemes = false;
    stateMock.route = { path: '/public/share/hash/testdata/' };
    stateMock.user = { username: 'anonymous', darkMode: false, locale: 'en' };
    expect(getters.isDarkMode()).toBe(false);

    stateMock.user.darkMode = true;
    expect(getters.isDarkMode()).toBe(true);
  });
});

describe('getters.isDarkMode auto (follow system) behavior', () => {
  beforeEach(() => {
    stateMock.shareInfo = null;
    stateMock.disableEventThemes = false;
    stateMock.route = { path: '/files/' };
    globalVarsMock.darkMode = false;
  });

  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it('resolves "auto" to the system snapshot when logged in', () => {
    stateMock.user = { username: 'alice', darkMode: 'auto', locale: 'en' };
    stateMock.systemDark = true;
    expect(getters.isDarkMode()).toBe(true);

    stateMock.systemDark = false;
    expect(getters.isDarkMode()).toBe(false);
  });

  it('resolves "auto" on a public share too', () => {
    stateMock.route = { path: '/public/share/hash/testdata/' };
    stateMock.shareInfo = { enforceDarkLightMode: '' };
    stateMock.user = { username: 'anonymous', darkMode: 'auto', locale: 'en' };
    stateMock.systemDark = true;
    expect(getters.isDarkMode()).toBe(true);
  });

  it('resolves string "dark" and "light" values', () => {
    stateMock.user = { username: 'alice', darkMode: 'dark', locale: 'en' };
    expect(getters.isDarkMode()).toBe(true);

    stateMock.user.darkMode = 'light';
    expect(getters.isDarkMode()).toBe(false);
  });
});

describe('anonymous share keeps "auto" unresolved', () => {
  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it('stores the raw preference instead of the resolved boolean', () => {
    globalVarsMock.darkMode = 'auto';
    expect(getters.anonymous().darkMode).toBe('auto');

    globalVarsMock.darkMode = 'light';
    expect(getters.anonymous().darkMode).toBe('light');

    globalVarsMock.darkMode = true;
    expect(getters.anonymous().darkMode).toBe('dark');
  });

  it('re-resolves the reactive system snapshot on every read', () => {
    stateMock.route = { path: '/public/share/hash/testdata/' };
    stateMock.shareInfo = { enforceDarkLightMode: '' };
    globalVarsMock.darkMode = 'auto';
    stateMock.user = getters.anonymous();

    stateMock.systemDark = true;
    expect(getters.isDarkMode()).toBe(true);

    // The OS switched appearance while the share page stayed open.
    stateMock.systemDark = false;
    expect(getters.isDarkMode()).toBe(false);
  });

  it('re-resolves the logged-in user the same way', () => {
    stateMock.route = { path: '/files/' };
    stateMock.shareInfo = null;
    globalVarsMock.darkMode = 'dark';
    stateMock.user = { username: 'alice', darkMode: 'auto', locale: 'en' };

    stateMock.systemDark = false;
    expect(getters.isDarkMode()).toBe(false);

    stateMock.systemDark = true;
    expect(getters.isDarkMode()).toBe(true);
  });
});
