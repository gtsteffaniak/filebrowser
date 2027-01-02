import { beforeEach, describe, expect, it, vi } from 'vitest';

const { stateMock, globalVarsMock } = vi.hoisted(() => ({
  stateMock: {
    user: { username: 'alice', disableOnlyOfficeExt: '' },
    route: { path: '/files/srv/docs' },
  },
  globalVarsMock: {} as { officeProduct?: string; officeExtensions?: Record<string, string> },
}));

vi.mock('../state', () => ({ state: stateMock }));
vi.mock('../mutations', () => ({ mutations: {} }));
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
vi.mock('@/utils/files/files.ts', () => ({
  getFileExtension: (name: string) => name.slice(name.lastIndexOf('.')),
}));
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

describe('getters.isWopiFile', () => {
  beforeEach(() => {
    stateMock.user = { username: 'alice', disableOnlyOfficeExt: '' };
    globalVarsMock.officeProduct = 'collabora';
    globalVarsMock.officeExtensions = { docx: 'edit', xlsx: 'edit', sxw: 'view' };
  });

  it('routes extensions the editor declares, whatever their case', () => {
    expect(getters.isWopiFile('report.docx')).toBe(true);
    expect(getters.isWopiFile('Budget.XLSX')).toBe(true);
    expect(getters.isWopiFile('legacy.sxw')).toBe(true);
  });

  it('leaves other files to their usual viewer', () => {
    expect(getters.isWopiFile('photo.png')).toBe(false);
    expect(getters.isWopiFile('README')).toBe(false);
  });

  it('ignores names that match inherited object properties', () => {
    expect(getters.isWopiFile('report.constructor')).toBe(false);
    expect(getters.isWopiFile('notes.toString')).toBe(false);
    expect(getters.isWopiFile('x.__proto__')).toBe(false);
  });

  it('is off unless the office editor is Collabora', () => {
    globalVarsMock.officeProduct = '';
    expect(getters.isWopiFile('report.docx')).toBe(false);
    globalVarsMock.officeProduct = 'onlyoffice';
    expect(getters.isWopiFile('report.docx')).toBe(false);
  });

  it('respects the user disabling office viewing for an extension', () => {
    stateMock.user.disableOnlyOfficeExt = '.docx';
    expect(getters.isWopiFile('report.docx')).toBe(false);
    expect(getters.isWopiFile('budget.xlsx')).toBe(true);
    stateMock.user.disableOnlyOfficeExt = '*';
    expect(getters.isWopiFile('budget.xlsx')).toBe(false);
  });
});
