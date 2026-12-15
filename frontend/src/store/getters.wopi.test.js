import { beforeEach, describe, expect, it, vi } from 'vitest';

const { stateMock, globalVarsMock } = vi.hoisted(() => ({
  stateMock: {
    user: { username: 'alice', disableOnlyOfficeExt: '' },
    route: { path: '/files/srv/docs' },
  },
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
  removePrefix: vi.fn((value) => value),
}));
vi.mock('@/utils', () => ({}));
vi.mock('@/utils/files.js', () => ({
  getFileExtension: (name) => name.slice(name.lastIndexOf('.')),
}));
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

import { getTypeInfo } from '@/utils/mimetype.js';
import { getters } from './getters.ts';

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

describe('getters.hasOfficeEditor', () => {
  beforeEach(() => {
    stateMock.user = { username: 'alice', disableOnlyOfficeExt: '' };
    globalVarsMock.officeProduct = 'collabora';
    globalVarsMock.officeExtensions = { docx: 'edit' };
  });

  it('is true for files Collabora opens', () => {
    expect(getters.hasOfficeEditor({ name: 'report.docx' })).toBe(true);
    expect(getters.hasOfficeEditor({ name: 'photo.png' })).toBe(false);
  });

  it('is true for files with an OnlyOffice session', () => {
    globalVarsMock.officeProduct = 'onlyoffice';
    expect(getters.hasOfficeEditor({ name: 'report.docx', onlyOfficeId: 'abc' })).toBe(true);
    expect(getters.hasOfficeEditor({ name: 'report.docx' })).toBe(false);
  });

  it('respects the user disabling office viewing for an extension', () => {
    stateMock.user.disableOnlyOfficeExt = '.docx';
    expect(getters.hasOfficeEditor({ name: 'report.docx' })).toBe(false);
    expect(getters.hasOfficeEditor({ name: 'report.docx', onlyOfficeId: 'abc' })).toBe(false);
  });
});

describe('getters.officeViewerFirst', () => {
  beforeEach(() => {
    stateMock.user = { username: 'alice', preferViewerForOffice: false };
    window.location.hash = '';
  });

  it('is off by default: office files keep opening in the editor', () => {
    expect(getters.officeViewerFirst()).toBe(false);
  });

  it('follows the preference', () => {
    stateMock.user.preferViewerForOffice = true;
    expect(getters.officeViewerFirst()).toBe(true);
  });

  it('gives way to #edit, used by the Edit action', () => {
    stateMock.user.preferViewerForOffice = true;
    window.location.hash = '#edit';
    expect(getters.officeViewerFirst()).toBe(false);
  });
});

describe('getters.currentView for office files in viewer-first mode', () => {
  const docx = 'application/vnd.openxmlformats-officedocument.wordprocessingml.document';

  beforeEach(() => {
    stateMock.user = { username: 'alice', disableOnlyOfficeExt: '', preferViewerForOffice: true };
    stateMock.navigation = { isTransitioning: false };
    stateMock.route = { path: '/files/srv/docs' };
    globalVarsMock.officeProduct = 'collabora';
    globalVarsMock.officeExtensions = { docx: 'edit', xlsx: 'edit' };
    getTypeInfo.mockReturnValue({ simpleType: 'document' });
    window.location.hash = '';
  });

  it('opens a document in the docx viewer', () => {
    stateMock.req = { name: 'report.docx', type: docx, size: 1234 };
    expect(getters.currentView()).toBe('docViewer');
  });

  it('opens an empty document in the preview, not the text editor', () => {
    // The backend sends the empty-file marker as the content of an empty file
    stateMock.req = { name: 'new.docx', type: docx, size: 0, content: 'empty-file-x6OlSil' };
    expect(getters.currentView()).toBe('preview');
  });

  it('opens an empty spreadsheet in the preview, not the text editor', () => {
    stateMock.req = {
      name: 'new.xlsx',
      type: 'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet',
      size: 0,
      content: 'empty-file-x6OlSil',
    };
    expect(getters.currentView()).toBe('preview');
  });

  it('still opens plain text named .docx in the text editor', () => {
    stateMock.req = { name: 'notes.docx', type: docx, size: 12, content: 'hello world\n' };
    expect(getters.currentView()).toBe('editor');
  });

  it('opens the office editor with #edit, empty or not', () => {
    window.location.hash = '#edit';
    stateMock.req = { name: 'new.docx', type: docx, size: 0, content: 'empty-file-x6OlSil' };
    expect(getters.currentView()).toBe('wopiEditor');
  });

  it('still opens other empty files in the text editor', () => {
    stateMock.req = { name: 'notes.txt', type: 'text/plain', size: 0, content: 'empty-file-x6OlSil' };
    expect(getters.currentView()).toBe('editor');
  });
});

describe('getters.viewingDisabled', () => {
  beforeEach(() => {
    stateMock.user = { username: 'alice', disableViewingExt: '.docx .pdf' };
    stateMock.navigation = { isTransitioning: false };
  });

  it('is true for a type the user disabled viewing for, in any case', () => {
    expect(getters.viewingDisabled('report.docx')).toBe(true);
    expect(getters.viewingDisabled('REPORT.DOCX')).toBe(true);
  });

  it('is false for other types', () => {
    expect(getters.viewingDisabled('sheet.xlsx')).toBe(false);
  });

  it('keeps a disabled office type in the preview, even with #edit', () => {
    stateMock.user = { ...stateMock.user, preferViewerForOffice: true };
    stateMock.route = { path: '/files/srv/docs' };
    globalVarsMock.officeProduct = 'collabora';
    globalVarsMock.officeExtensions = { docx: 'edit' };
    window.location.hash = '#edit';
    stateMock.req = {
      name: 'report.docx',
      type: 'application/vnd.openxmlformats-officedocument.wordprocessingml.document',
      size: 1234,
    };
    expect(getters.currentView()).toBe('preview');
    window.location.hash = '';
  });
});
