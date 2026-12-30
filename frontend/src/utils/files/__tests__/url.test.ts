import { describe, expect, it, vi } from 'vitest';

vi.mock('@/utils/config/constants', () => {
  return {
    globalVars: {
      baseURL: "/files/",
      name: "Test App",
      docPreviewExtensions: ["pdf", "docx"],
      onlyOfficeUrl: "",
      recaptcha: false,
      recaptchaKey: "",
      darkMode: false,
      oidcAvailable: false,
      passwordAvailable: true,
      externalUrl: "",
      minSearchLength: 1,
      disableNavButtons: false,
      userSelectableThemes: {},
      enableThumbs: true,
      noAuth: false,
      signup: false,
      version: "test",
      commitSHA: "test",
      disableExternal: false,
      externalLinks: [],
      updateAvailable: "",
    },
    shareInfo: {
      isShare: false,
      disableThumbnails: false,
      hash: "",
      enforceDarkLightMode: "",
      disableSidebar: false,
      isValid: true,
    },
    logoURL: "test-logo.png",
    origin: "http://localhost",
    settings: [],
  };
});

import { buildWebDavUrl, extractSourceFromPath, getApiPath, getPublicApiPath, pathsMatch, removePrefix, shareHashFromPath } from '../url.ts';

describe('testurl', () => {

  it('url prefix', () => {
    const tests = [
      {input: "/files/share/hash", trimArg:"/files/",expected: "/share/hash",},
      {input: "/files/files", trimArg: "/files/",expected: "/files",},
      {input: "/files/share/something/", trimArg: "files", expected:"/share/something/"},
      {input: "test/iscool/", trimArg: "test",expected:"/iscool/"},
      {input: "test",trimArg: "",expected:"/test"},
      {input: "/test", trimArg: "test",expected:"/"},
      {input: "/my/test/file", trimArg: "",expected:"/my/test/file"},
      {input: "/my/test/file", trimArg: "my",expected:"/test/file"},
      {input: "/files/my/test/file", trimArg: "files",expected:"/my/test/file"},
    ]
    for (const test of tests) {
      expect(removePrefix(test.input, test.trimArg)).toEqual(test.expected);
    }
  });

});

describe('getApiPath default', () => {
  it('url prefix', () => {
    const tests = [
      {input: "resources", expected: "/files/api/resources",},
      {input: "share/hash", expected: "/files/api/share/hash",},
      {input: "tools/search", expected: "/files/api/tools/search",},
      {input: "tools/duplicate-finder", expected: "/files/api/tools/duplicate-finder",},
      {input: "tools/file-watcher", expected: "/files/api/tools/file-watcher",},
      {input: "tools/file-watcher/sse", expected: "/files/api/tools/file-watcher/sse",},
      {input: "office/config", expected: "/files/api/office/config",},
      {input: "office/callback", expected: "/files/api/office/callback",},
      {input: "health", expected: "/files/api/health",},
    ]
    for (const test of tests) {
      expect(getApiPath(test.input)).toEqual(test.expected);
    }
  });
});

describe('getApiPath default with params', () => {
  it('url prefix', () => {
    const tests = [
      {input: "resources", expected: "/files/api/resources?param=resources%20are%20awesome",},
      {input: "share/hash", expected: "/files/api/share/hash?param=resources%20are%20awesome",},
    ]
    for (const test of tests) {
      expect(getApiPath(test.input, { param: "resources are awesome" })).toEqual(test.expected);
    }
  });
});
describe('getApiPath default without encode', () => {
  it('url prefix', () => {
    const tests = [
      {input: "resources", expected: "/files/api/resources?param=resources are awesome",},
    ]
    for (const test of tests) {
      expect(getApiPath(test.input, { param: "resources are awesome" }, true)).toEqual(test.expected);
    }
  });
});

describe('getApiPath public', () => {
  it('url prefix', () => {
    const tests = [
      {input: "resources", expected: "/files/public/api/resources",},
      {input: "office/config", expected: "/files/public/api/office/config",},
      {input: "office/callback", expected: "/files/public/api/office/callback",},
    ]
    for (const test of tests) {
      expect(getPublicApiPath(test.input)).toEqual(test.expected);
    }
  });
});

describe(extractSourceFromPath, () => {
  it('extracts source and path from URL', () => {
    const tests = [
      { url: "/files/default/root/file1.txt", expected: { source: "default", path: "/root/file1.txt" } },
      { url: "/files/default/root/folder1/file1.txt", expected: { source: "default", path: "/root/folder1/file1.txt" } },
      { url: "/files/first/root/file1.txt", expected: { source: "first", path: "/root/file1.txt" } },
      { url: "/files/second/root/folder1/file1.txt", expected: { source: "second", path: "/root/folder1/file1.txt" } },
      { url: "/graham/", expected: { source: "graham", path: "/" } },
      { url: "/files/files/graham/docs", expected: { source: "graham", path: "/docs" } },
      { url: "/files/files/docs", expected: { source: "files", path: "/docs" } },
      { url: "/files/files/", expected: { source: "files", path: "/" } },
    ];

    for (const test of tests) {
      const result = extractSourceFromPath(test.url);
      expect(result.source).toEqual(test.expected.source);
      expect(result.path).toEqual(test.expected.path);
    }
  });

  it('preserves source named "files" when it is a configured source', () => {
    // knownSources tells the function that "files" is a real source, not a doubled prefix.
    const knownSources = ["files"];
    const tests = [
      // Source named "files" with a single subfolder — source must not be stripped.
      { url: "/files/files/subfolder", expected: { source: "files", path: "/subfolder" } },
      // Source named "files" with a nested subfolder — this is the bug: without the fix the
      // heuristic (parts.length > i+2) incorrectly strips "files" and returns source="subfolder".
      { url: "/files/files/subfolder/nested", expected: { source: "files", path: "/subfolder/nested" } },
      // Root of a source named "files".
      { url: "/files/files/", expected: { source: "files", path: "/" } },
    ];

    for (const test of tests) {
      const result = extractSourceFromPath(test.url, knownSources);
      expect(result.source).toEqual(test.expected.source);
      expect(result.path).toEqual(test.expected.path);
    }
  });

  it('strips the doubled route-prefix when "files" is not a configured source', () => {
    // Without knownSources containing "files", the heuristic strips the extra segment.
    const tests = [
      { url: "/files/files/graham/docs", expected: { source: "graham", path: "/docs" } },
      { url: "/files/files/mysource/a/b", expected: { source: "mysource", path: "/a/b" } },
    ];

    for (const test of tests) {
      const result = extractSourceFromPath(test.url);
      expect(result.source).toEqual(test.expected.source);
      expect(result.path).toEqual(test.expected.path);
    }
  });
});

describe(pathsMatch, () => {
  it('ignores a trailing slash', () => {
    expect(pathsMatch('/trip/b.jpg/', '/trip/b.jpg')).toBe(true);
    expect(pathsMatch('/trip/b.jpg', '/trip/b.jpg')).toBe(true);
    expect(pathsMatch('/trip/', '/trip')).toBe(true);
    expect(pathsMatch('/b.jpg/', '/b.jpg')).toBe(true);
  });

  it('does not match different paths', () => {
    expect(pathsMatch('/trip/a.jpg/', '/trip/b.jpg')).toBe(false);
    expect(pathsMatch('/trip/b.jpg/', '/other/b.jpg')).toBe(false);
  });

  it('never matches a missing path', () => {
    expect(pathsMatch(undefined, '/trip/b.jpg')).toBe(false);
    expect(pathsMatch('/trip/b.jpg', undefined)).toBe(false);
    expect(pathsMatch(undefined, undefined)).toBe(false);
  });
});

describe(shareHashFromPath, () => {
  it('reads the hash from a public share path', () => {
    expect(shareHashFromPath('/public/share/abc123/testdata/')).toBe('abc123');
    expect(shareHashFromPath('/public/share/abc123')).toBe('abc123');
    expect(shareHashFromPath('/files/src/docs')).toBe('');
    expect(shareHashFromPath('')).toBe('');
  });
});

describe(buildWebDavUrl, () => {
  it('replaces the files route with dav and keeps the base URL', () => {
    expect(buildWebDavUrl('data', '/my/files')).toBe('/files/dav/data/my/files');
  });

  it('encodes the source and each path segment', () => {
    expect(buildWebDavUrl('my data', '/a b/c#1.txt')).toBe('/files/dav/my%20data/a%20b/c%231.txt');
  });

  it('points at the source root for the root path', () => {
    expect(buildWebDavUrl('data', '/')).toBe('/files/dav/data/');
  });
});
