import { beforeEach, describe, expect, it, vi } from 'vitest';

const { stateMock, globalVarsMock } = vi.hoisted(() => ({
  stateMock: {
    user: { username: '', darkMode: true },
    shareInfo: null,
    disableEventThemes: false,
    route: { path: '/public/share/abc' },
    sources: {},
    req: {},
  },
  globalVarsMock: { darkMode: false, noAuth: false, eventBasedThemes: false, anonymousProfile: {} },
}));

vi.mock('./state', () => ({ state: stateMock }));
vi.mock('./mutations', () => ({
  mutations: {
    updateCurrentUser: vi.fn(),
  },
}));
vi.mock('@/utils/constants', () => ({ globalVars: globalVarsMock, previewViews: [], tools: () => [] }));
vi.mock('@/i18n', () => ({
  default: { global: { t: (key) => key } },
  detectLocale: () => 'en',
}));
vi.mock('@/utils/url.js', () => ({
  buildItemUrl: vi.fn(),
  removeLeadingSlash: vi.fn((value) => value),
  removePrefix: vi.fn((value) => value),
}));
vi.mock('@/utils', () => ({}));
vi.mock('@/utils/files.js', () => ({ getFileExtension: vi.fn() }));
vi.mock('@/utils/mimetype', () => ({
  getTypeInfo: vi.fn(),
  isHtmlMimeType: vi.fn(),
  isRichTextPreviewMimeType: vi.fn(),
}));
vi.mock('@/utils/moment', () => ({ fromNow: vi.fn() }));
vi.mock('@/utils/object.js', () => ({
  getNestedProperty: vi.fn(),
  getObjectProperty: vi.fn(),
}));

import { getters } from './getters.ts';

describe('getters.anonymous follows userDefaults', () => {
  beforeEach(() => {
    stateMock.shareInfo = null;
    globalVarsMock.anonymousProfile = {};
  });

  it('inherits every default the server sends', () => {
    const defaults = {
      singleClick: true,
      viewMode: 'list',
      gallerySize: 8,
      disablePreviewExt: '.jpg',
      preview: { image: false },
      someLaterDefault: 'value',
    };
    globalVarsMock.anonymousProfile = defaults;
    expect(getters.anonymous()).toMatchObject(defaults);
  });

  it('never takes permissions, settings access or the user name from the defaults', () => {
    globalVarsMock.anonymousProfile = {
      username: 'admin',
      disableSettings: false,
      permissions: { admin: true, api: true, share: true, realtime: true, modify: true },
    };
    const user = getters.anonymous();
    expect(user.username).toBe('anonymous');
    expect(user.disableSettings).toBe(true);
    expect(Object.values(user.permissions)).toEqual([false, false, false, false, false]);
  });

  it('keeps the browser language', () => {
    globalVarsMock.anonymousProfile = { locale: 'de' };
    expect(getters.anonymous().locale).toBe('en');
  });

  it('lets the share choose the view mode', () => {
    globalVarsMock.anonymousProfile = { viewMode: 'list' };
    stateMock.user = getters.anonymous();
    expect(getters.viewMode()).toBe('list');
    stateMock.shareInfo = { viewMode: 'gallery' };
    expect(getters.viewMode()).toBe('gallery');
  });
});
