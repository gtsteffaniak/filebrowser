import { beforeEach, describe, expect, it, vi } from 'vitest';

const { stateMock, globalVarsMock } = vi.hoisted(() => ({
  stateMock: {},
  globalVarsMock: {},
}));

vi.mock('./state', () => ({ state: stateMock }));
vi.mock('./mutations', () => ({ mutations: {} }));
vi.mock('@/utils/constants', () => ({ globalVars: globalVarsMock, previewViews: [], tools: () => [] }));
vi.mock('@/i18n', () => ({
  default: { global: { t: (key) => key } },
  detectLocale: () => 'en',
}));
vi.mock('@/utils/url.js', () => ({
  buildItemUrl: vi.fn(),
  removeLeadingSlash: vi.fn((value) => value),
  removePrefix: vi.fn((value, prefix) => (prefix && value.startsWith(prefix) ? value.slice(prefix.length) : value)),
}));
vi.mock('@/utils', () => ({}));
vi.mock('@/utils/files.js', () => ({
  getFileExtension: (name) => name.slice(name.lastIndexOf('.')),
}));
vi.mock('@/utils/mimetype', () => ({
  getTypeInfo: vi.fn(() => ({})),
  isHtmlMimeType: vi.fn(),
  isRichTextPreviewMimeType: vi.fn(),
}));
vi.mock('@/utils/moment', () => ({ fromNow: vi.fn() }));
vi.mock('@/utils/object.js', () => ({
  getNestedProperty: vi.fn(),
  getObjectProperty: vi.fn(),
}));

import { getters } from './getters.ts';

describe('getters.isSidebarVisible on a public share', () => {
  beforeEach(() => {
    globalVarsMock.disableSidebar = false;
    globalVarsMock.shareHash = 'abc123';
    Object.assign(stateMock, {
      user: { username: 'anonymous', stickySidebar: true },
      route: { path: '/public/share/abc123/', query: {} },
      navigation: { isTransitioning: false },
      req: {},
      loading: [],
      prompts: [],
      showSidebar: false,
      shareInfo: { isShare: true, hash: '' },
    });
  });

  it('stays hidden until the share has loaded', () => {
    expect(getters.isSidebarVisible()).toBe(false);
  });

  it('stays hidden behind the password prompt of a single-file share', () => {
    stateMock.shareInfo = { isShare: true, hash: 'abc123', hasPassword: true, singleFileShare: true };
    stateMock.prompts = [{ name: 'password', pinned: true }];
    expect(getters.isSidebarVisible()).toBe(false);
  });

  it('stays hidden behind the password prompt of a folder share', () => {
    stateMock.shareInfo = { isShare: true, hash: 'abc123', hasPassword: true };
    stateMock.prompts = [{ name: 'password', pinned: true }];
    expect(getters.isSidebarVisible()).toBe(false);
  });

  it('stays hidden while a submitted password is checked', () => {
    stateMock.shareInfo = { isShare: true, hash: 'abc123', hasPassword: true, passwordValid: false };
    expect(getters.isSidebarVisible()).toBe(false);
  });

  it('stays shown while an unlocked share checks its password again for another folder', () => {
    stateMock.shareInfo = { isShare: true, hash: 'abc123', hasPassword: true, passwordValid: false };
    stateMock.req = { type: 'directory', name: 'docs', items: [] };
    stateMock.route = { path: '/public/share/abc123/docs', query: {} };
    expect(getters.isSidebarVisible()).toBe(true);
  });

  it('leaves pages outside shares alone', () => {
    globalVarsMock.shareHash = '';
    stateMock.route = { path: '/files/srv/', query: {} };
    stateMock.user = { username: 'alice', stickySidebar: true };
    expect(getters.isSidebarVisible()).toBe(true);
  });

  it('shows once the share has loaded and no password prompt is open', () => {
    stateMock.shareInfo = { isShare: true, hash: 'abc123', hasPassword: true, passwordValid: true };
    expect(getters.isSidebarVisible()).toBe(true);
  });
});
