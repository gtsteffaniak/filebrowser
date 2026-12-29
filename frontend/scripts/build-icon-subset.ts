// scripts/build-icon-subset.ts
import fs, { globSync } from 'node:fs';
import { createRequire } from 'node:module';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const wawoff2: { compress(input: Uint8Array): Promise<Uint8Array> } = createRequire(import.meta.url)('wawoff2');
const __filename = fileURLToPath(import.meta.url);
const __dirname = path.dirname(__filename);
const frontendRoot = path.resolve(__dirname, '..');
const srcDir = path.join(frontendRoot, 'src');
const inventoryPath = path.join(srcDir, 'utils/ui/icon-inventory-core.json');
const coreFontPath = path.join(frontendRoot, 'public/fonts/material-symbols-core-filled.woff2');

const args = process.argv.slice(2);
const checkOnly = args.includes('--check') || args.includes('-c');

const ICON_NAME = '[a-z][a-z0-9_]*';
const ICON_NAME_RE = new RegExp(`^${ICON_NAME}$`);

const ICON_MAP_FILES = [
  'components/layout/AppHeader.vue',
  'views/files/ListingView.vue',
];

/** Icons referenced dynamically (not visible to template scan). */
const EXTRA_ICONS = [
  'arrow_downward',
  'arrow_upward',
  'autorenew',
  'dark_mode',
  'light_mode',
  'routine',
  'build',
  'check',
  'cloud_off',
  'copy_all',
  'create_new_folder',
  'do_not_disturb_on',
  'done',
  'equalizer',
  'error_outline',
  'file',
  'file_copy',
  'forward',
  'forward_10',
  'grid_view',
  'help',
  'gps_off',
  'insert_drive_file',
  'ios_share',
  'keyboard_arrow_up',
  'lock',
  'lock_open',
  'more_vert',
  'movie',
  'note_add',
  'photo',
  'progress_activity',
  'qr_code',
  'replay_10',
  'repeat',
  'repeat_one',
  'select_all',
  'table_rows_narrow',
  'unarchive',
  'view_list',
  'view_module',
  'volume_up',
  'download',
];

function addIcon(icons: Set<string>, value: string | undefined): void {
  if (value === undefined) return;
  const name = value.trim();
  if (!name || !ICON_NAME_RE.test(name)) return;
  icons.add(name);
}

function scanVueAndTemplates(icons: Set<string>): void {
  const files = globSync(path.join(srcDir, '**/*.vue'));
  const materialTag = new RegExp(
    `material-symbols(?:-outlined)?[^>]*>\\s*(${ICON_NAME})\\s*<`,
    'g',
  );
  const materialInHtml = new RegExp(
    `material-symbols(?:-outlined)?[^>]*>(${ICON_NAME})<`,
    'g',
  );
  const iconProp = new RegExp(`\\bicon="(${ICON_NAME})"`, 'g');
  const ternaryIconPatterns = [
    // :icon="cond ? 'foo' : 'bar'"
    new RegExp(
      `:icon=["'][^"']*\\?\\s*["'](${ICON_NAME})["']\\s*:\\s*["'](${ICON_NAME})["']`,
      'g',
    ),
    // <i class="material-symbols">{{ cond ? 'foo' : 'bar' }}</i>
    new RegExp(
      `material-symbols[^>]*>\\s*\\{\\{[^}]*\\?\\s*["'](${ICON_NAME})["']\\s*:\\s*["'](${ICON_NAME})["']`,
      'g',
    ),
    // this.skipFeedbackIcon = cond ? 'foo' : 'bar'
    new RegExp(
      `skipFeedbackIcon\\s*=\\s*[^;]*\\?\\s*["'](${ICON_NAME})["']\\s*:\\s*["'](${ICON_NAME})["']`,
      'g',
    ),
    // iconName(), thumbIcon(), etc.
    new RegExp(
      `\\b\\w*Icon\\w*\\s*\\([^)]*\\)\\s*\\{[\\s\\S]*?\\?\\s*["'](${ICON_NAME})["']\\s*:\\s*["'](${ICON_NAME})["']`,
      'g',
    ),
  ];

  for (const file of files) {
    const content = fs.readFileSync(file, 'utf8');
    for (const match of content.matchAll(materialTag)) addIcon(icons, match[1]);
    for (const match of content.matchAll(materialInHtml)) addIcon(icons, match[1]);
    for (const match of content.matchAll(iconProp)) addIcon(icons, match[1]);
    for (const pattern of ternaryIconPatterns) {
      for (const match of content.matchAll(pattern)) {
        addIcon(icons, match[1]);
        addIcon(icons, match[2]);
      }
    }
  }
}

function scanIconMapLiterals(icons: Set<string>): void {
  for (const rel of ICON_MAP_FILES) {
    const content = fs.readFileSync(path.join(srcDir, rel), 'utf8');
    const block = content.match(/const icons = \{([^}]+)\}/s)?.[1];
    if (block === undefined) continue;
    for (const match of block.matchAll(/["']([a-z][a-z0-9_]*)["']/g)) {
      addIcon(icons, match[1]);
    }
  }
}

function scanMimetype(icons: Set<string>): void {
  const content = fs.readFileSync(path.join(srcDir, 'utils/files/mimetype.ts'), 'utf8');
  const materialSymbol = new RegExp(`materialSymbol:\\s*["'](${ICON_NAME})["']`, 'g');
  for (const match of content.matchAll(materialSymbol)) addIcon(icons, match[1]);
}

function scanConstants(icons: Set<string>): void {
  const content = fs.readFileSync(path.join(srcDir, 'utils/config/constants.ts'), 'utf8');
  const iconField = new RegExp(`\\bicon:\\s*["'](${ICON_NAME})["']`, 'g');
  for (const match of content.matchAll(iconField)) addIcon(icons, match[1]);
}

function scanPlaybackQueue(icons: Set<string>): void {
  const content = fs.readFileSync(path.join(srcDir, 'player/playback/playbackQueue.ts'), 'utf8');
  const switchReturn = new RegExp(`return\\s+['"](${ICON_NAME})['"]`, 'g');
  for (const match of content.matchAll(switchReturn)) addIcon(icons, match[1]);
}

function scanErrors(icons: Set<string>): void {
  const content = fs.readFileSync(path.join(srcDir, 'views/Errors.vue'), 'utf8');
  const errorIcon = new RegExp(`\\bicon:\\s*["'](${ICON_NAME})["']`, 'g');
  for (const match of content.matchAll(errorIcon)) addIcon(icons, match[1]);
}

function scanSearchFilters(icons: Set<string>): void {
  const content = fs.readFileSync(path.join(srcDir, 'components/layout/Search.vue'), 'utf8');
  const filterIcon = new RegExp(`\\bicon:\\s*["'](${ICON_NAME})["']`, 'g');
  for (const match of content.matchAll(filterIcon)) addIcon(icons, match[1]);
}

function scanMarkdownViewer(icons: Set<string>): void {
  const content = fs.readFileSync(path.join(srcDir, 'views/files/MarkdownViewer.vue'), 'utf8');
  const materialInHtml = new RegExp(
    `material-symbols(?:-outlined)?[^>]*>(${ICON_NAME})<`,
    'g',
  );
  for (const match of content.matchAll(materialInHtml)) addIcon(icons, match[1]);
}

function collectIcons(): string[] {
  const icons = new Set<string>(EXTRA_ICONS);
  scanVueAndTemplates(icons);
  scanIconMapLiterals(icons);
  scanMimetype(icons);
  scanConstants(icons);
  scanPlaybackQueue(icons);
  scanErrors(icons);
  scanSearchFilters(icons);
  scanMarkdownViewer(icons);
  icons.delete('close_back');
  return [...icons].sort((a, b) => (a < b ? -1 : a > b ? 1 : 0));
}

function readInventory(): string[] | null {
  if (!fs.existsSync(inventoryPath)) return null;
  const inventory: string[] = JSON.parse(fs.readFileSync(inventoryPath, 'utf8'));
  return inventory;
}

function writeInventory(icons: string[]): void {
  fs.writeFileSync(inventoryPath, `${JSON.stringify(icons, null, 2)}\n`);
}

function inventoriesMatch(a: string[] | null, b: string[]): boolean {
  if (!Array.isArray(a) || !Array.isArray(b) || a.length !== b.length) return false;
  return a.every((icon, index) => icon === b[index]);
}

function coreFontExists(): boolean {
  return fs.existsSync(coreFontPath);
}

async function fetchGoogleSubsetCss(iconNames: string[]): Promise<string> {
  const family = 'Material+Symbols+Outlined:opsz,wght,FILL,GRAD@24,400,1,0';
  const iconNamesParam = iconNames.join(',');
  const url = `https://fonts.googleapis.com/css2?family=${family}&icon_names=${iconNamesParam}`;
  const response = await fetch(url, {
    headers: { 'User-Agent': 'Mozilla/5.0 (compatible; filebrowser-icon-build/1.0)' },
  });
  if (!response.ok) {
    throw new Error(`Google Fonts API returned ${response.status} for core filled subset`);
  }
  return response.text();
}

function extractFontUrl(css: string): string {
  const match = css.match(/src:\s*url\(([^)]+)\)\s*format\('truetype'\)/);
  const url = match?.[1];
  if (!url) {
    throw new Error('Could not find font URL in Google Fonts CSS response');
  }
  return url;
}

async function downloadTtf(url: string): Promise<Buffer> {
  const response = await fetch(url);
  if (!response.ok) {
    throw new Error(`Failed to download subset font (${response.status})`);
  }
  return Buffer.from(await response.arrayBuffer());
}

async function convertTtfToWoff2(ttfBuffer: Buffer, outputPath: string): Promise<void> {
  const woff2Buffer = await wawoff2.compress(ttfBuffer);
  fs.writeFileSync(outputPath, woff2Buffer);
}

async function buildCoreFont(icons: string[]): Promise<void> {
  const css = await fetchGoogleSubsetCss(icons);
  const fontUrl = extractFontUrl(css);
  const ttfBuffer = await downloadTtf(fontUrl);
  await convertTtfToWoff2(ttfBuffer, coreFontPath);
}

async function main(): Promise<void> {
  const icons = collectIcons();
  const existing = readInventory();

  if (checkOnly) {
    if (!existing) {
      console.error('❌ Missing icon-inventory-core.json. Run: make sync-icons');
      process.exit(1);
    }
    if (!coreFontExists()) {
      console.error('❌ Missing material-symbols-core-filled.woff2. Run: make sync-icons');
      process.exit(1);
    }
    if (!inventoriesMatch(existing, icons)) {
      const existingSet = new Set(existing);
      const missing = icons.filter((icon) => !existingSet.has(icon));
      const extra = existing.filter((icon) => !new Set(icons).has(icon));
      console.error('❌ Core icon inventory is out of date. Run: make sync-icons');
      if (missing.length) console.error(`   Missing from inventory (${missing.length}): ${missing.join(', ')}`);
      if (extra.length) console.error(`   Stale in inventory (${extra.length}): ${extra.join(', ')}`);
      process.exit(1);
    }
    console.log(`✅ Core icon inventory up to date (${icons.length} icons).`);
    process.exit(0);
  }

  if (existing && inventoriesMatch(existing, icons) && coreFontExists()) {
    const coreKb = Math.round(fs.statSync(coreFontPath).size / 1024);
    console.log(`✅ Core icon inventory unchanged (${icons.length} icons, ${coreKb} KB font)`);
    return;
  }

  writeInventory(icons);
  await buildCoreFont(icons);
  const coreKb = Math.round(fs.statSync(coreFontPath).size / 1024);
  console.log(`✅ Generated ${icons.length} core icons → filled ${coreKb} KB`);
}

main().catch((error: Error) => {
  console.error('❌ Icon subset build failed:', error);
  process.exit(1);
});
