import { beforeEach, describe, expect, it, vi } from 'vitest';

type StateMock = {
  shareInfo: { allowModify: boolean; allowCreate: boolean; allowDelete: boolean } | null;
  route: { path: string };
  req: Record<string, never>;
  user: { username: string; scopes: { name: string; permissions: Record<string, boolean> }[] } | null;
  sources: { current: string; info: Record<string, { name: string; readOnly: boolean }> };
};

const { stateMock } = vi.hoisted(() => ({
  stateMock: {
    shareInfo: null,
    route: { path: '/files/' },
    req: {},
    user: null,
    sources: { current: '', info: {} },
  } as StateMock,
}));

vi.mock('../state', () => ({ state: stateMock }));
vi.mock('../mutations', () => ({ mutations: {} }));
vi.mock('@/utils/config/constants', () => ({ globalVars: {}, previewViews: [], tools: () => [] }));
vi.mock('@/i18n', () => ({ detectLocale: () => 'en' }));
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
vi.mock('@/utils/ui/theme', () => ({ defaultDarkMode: vi.fn() }));
vi.mock('@/utils/browser/viewport.ts', () => ({ isMobileLayout: vi.fn() }));
vi.mock('@/utils/users/toolAccess.ts', () => ({ hasToolAccess: vi.fn(), toolIdFromPath: vi.fn() }));

import { getters } from '../getters.ts';

const allowAll = { view: true, download: true, modify: true, create: true, delete: true };

describe('getters.sourcePermissions on read-only sources', () => {
  beforeEach(() => {
    stateMock.shareInfo = null;
    stateMock.route = { path: '/files/' };
    stateMock.req = {};
    stateMock.user = {
      username: 'admin',
      scopes: [
        { name: 'archive', permissions: { ...allowAll } },
        { name: 'inbox', permissions: { ...allowAll } },
      ],
    };
    stateMock.sources = {
      current: 'archive',
      info: {
        archive: { name: 'archive', readOnly: true },
        inbox: { name: 'inbox', readOnly: false },
      },
    };
  });

  it('withholds modify, create and delete in a read-only source', () => {
    expect(getters.sourcePermissions('archive')).toEqual({
      view: true,
      download: true,
      modify: false,
      create: false,
      delete: false,
    });
    expect(getters.canCreateInSource('archive')).toBe(false);
  });

  it('uses the current source when none is given', () => {
    expect(getters.sourcePermissions().create).toBe(false);
    stateMock.sources.current = 'inbox';
    expect(getters.sourcePermissions().create).toBe(true);
  });

  it('keeps the scope permissions of a writable source', () => {
    expect(getters.sourcePermissions('inbox')).toEqual(allowAll);
  });

  it('does not mutate the stored scope permissions', () => {
    getters.sourcePermissions('archive');
    expect(stateMock.user?.scopes[0]?.permissions).toEqual(allowAll);
  });

  it('falls back to scope permissions when source info is missing', () => {
    stateMock.sources.info = {};
    expect(getters.sourcePermissions('archive')).toEqual(allowAll);
  });

  it('leaves share permissions to the share, even over a read-only source', () => {
    stateMock.route = { path: '/public/share/abc/' };
    stateMock.shareInfo = { allowModify: true, allowCreate: true, allowDelete: true };
    expect(getters.sourcePermissions('archive')).toEqual(allowAll);
  });
});
