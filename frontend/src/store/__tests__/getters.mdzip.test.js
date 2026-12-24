import { beforeEach, describe, expect, it, vi } from 'vitest';

const { stateMock, globalVarsMock } = vi.hoisted(() => ({
  stateMock: {
    user: { username: 'alice', disableOnlyOfficeExt: '' },
    route: { path: '/files/srv/docs' },
  },
  globalVarsMock: {},
}));

vi.mock('../state', () => ({ state: stateMock }));
vi.mock('../mutations', () => ({ mutations: {} }));
vi.mock('@/utils/config/constants', () => ({ globalVars: globalVarsMock, previewViews: [], tools: () => [] }));
vi.mock('@/i18n', () => ({
  default: { global: { t: (key) => key } },
  detectLocale: () => 'en',
}));
vi.mock('@/utils/files/url.js', () => ({
  buildItemUrl: vi.fn(),
  removeLeadingSlash: vi.fn((value) => value),
  removePrefix: vi.fn((value) => value),
}));
vi.mock('@/utils/files/files.js', () => ({
  getFileExtension: (name) => name.slice(name.lastIndexOf('.')),
}));
vi.mock('@/utils/files/mimetype', () => ({
  getTypeInfo: () => ({ simpleType: 'archive' }),
  isHtmlMimeType: vi.fn(),
  isRichTextPreviewMimeType: vi.fn(),
}));
vi.mock('@/utils/listing/moment', () => ({ fromNow: vi.fn() }));
vi.mock('@/utils/browser/object.js', () => ({
  getNestedProperty: vi.fn(),
  getObjectProperty: vi.fn(),
}));

import { getters } from '../getters.ts';

describe('MDZip viewer routing', () => {
  beforeEach(() => {
    stateMock.user = { username: 'alice', disableViewingExt: '' };
    stateMock.navigation = { isTransitioning: false };
    stateMock.req = { name: 'guide.mdz', path: '/guide.mdz', type: 'application/zip' };
    globalVarsMock.officeProduct = '';
  });

  it('recognizes the extension when the backend reports ZIP', () => {
    expect(getters.currentView()).toBe('mdzipViewer');
    stateMock.req.name = 'GUIDE.MDZ';
    expect(getters.currentView()).toBe('mdzipViewer');
  });

  it.each(['application/vnd.mdzip+zip', 'application/vnd.mdzip'])('recognizes %s', (type) => {
    stateMock.req = { name: 'guide', type };
    expect(getters.currentView()).toBe('mdzipViewer');
  });

  it('respects disabled viewer extensions', () => {
    stateMock.user.disableViewingExt = '.mdz';
    expect(getters.currentView()).toBe('preview');
  });

  it('leaves ordinary ZIPs to the existing preview', () => {
    stateMock.req.name = 'guide.zip';
    expect(getters.currentView()).toBe('preview');
  });
});
