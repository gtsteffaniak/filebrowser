import { existsSync, globSync, readFileSync, writeFileSync } from "node:fs";
import { join } from "node:path";
import type { Node } from "@babel/types";
import { isHTMLTag, isSVGTag } from "@vue/shared";
import { NodeTypes, parse as parseHTML, type TemplateChildNode } from "@vue/compiler-dom";
import { parse } from "vue/compiler-sfc";

const root = join(import.meta.dirname, "..");
const jsonOutput = join(root, "src/utils/ui/class-inventory.json");
const read = (file: string) => readFileSync(file, "utf8");

const counts = new Map<string, number>();

// Custom elements match isCustomElement in vite.config.ts; other unknown tags are Vue components.
const isElement = (tag: string) =>
  isHTMLTag(tag) || isSVGTag(tag) || tag === "video-player" || tag === "audio-player" || tag.startsWith("media-");

function count(selector: string) {
  counts.set(selector, (counts.get(selector) ?? 0) + 1);
}

// Only count the possible values of a binding, never the test in a ternary or an object value.
function literals(node: Node | null | undefined, emit: (value: string) => void) {
  switch (node?.type) {
    case "StringLiteral": emit(node.value); break;
    case "ConditionalExpression":
      literals(node.consequent, emit);
      literals(node.alternate, emit);
      break;
    case "LogicalExpression":
      if (node.operator !== "&&") literals(node.left, emit);
      literals(node.right, emit);
      break;
    case "ArrayExpression":
      for (const element of node.elements) literals(element, emit);
      break;
    case "ObjectExpression":
      for (const prop of node.properties) {
        if (prop.type !== "ObjectProperty" || prop.computed) continue;
        if (prop.key.type === "Identifier") emit(prop.key.name);
        else literals(prop.key, emit);
      }
  }
}

function scan(nodes: TemplateChildNode[]) {
  for (const node of nodes) {
    if (node.type !== NodeTypes.ELEMENT) continue;
    if (isElement(node.tag)) count(node.tag);
    const selectors = new Set<string>();
    for (const attr of node.props) {
      const name = attr.type === NodeTypes.ATTRIBUTE ? attr.name :
        attr.name === "bind" && attr.arg?.type === NodeTypes.SIMPLE_EXPRESSION && attr.arg.isStatic ? attr.arg.content : "";
      if (name !== "class" && name !== "id") continue;
      const add = (value: string) => {
        for (const token of value.split(/\s+/)) {
          if (!/^-?[a-z_][\w-]*$/i.test(token)) continue;
          const sel = (name === "class" ? "." : "#") + token;
          selectors.add(sel);
        }
      };
      if (attr.type === NodeTypes.ATTRIBUTE) add(attr.value?.content ?? "");
      else if (attr.exp?.type === NodeTypes.SIMPLE_EXPRESSION && attr.exp.ast) literals(attr.exp.ast, add);
    }
    for (const selector of selectors) count(selector);
    scan(node.children);
  }
}

function scanFile(relativeFromFrontend: string) {
  const path = join(root, relativeFromFrontend);
  let script = read(path);
  if (relativeFromFrontend.endsWith(".vue")) {
    const { descriptor, errors } = parse(script, { filename: relativeFromFrontend });
    if (errors.length) throw new Error(`${relativeFromFrontend} ${errors.join("\n")}`);
    scan(descriptor.template?.ast?.children ?? []);
    script = [descriptor.script?.content, descriptor.scriptSetup?.content].join("\n");
  }
  for (const match of script.matchAll(/\.classList\.(?:toggle|add)\(\s*["']([\w-]+)["']/g)) {
    count(`.${match[1]}`);
  }
}

function scanStylesheet(relativePath: string) {
  // drop comments, strings and URLs, then read only the text in front of each "{"
  const text = read(join(root, relativePath))
    .replace(/\/\*[\s\S]*?\*\/|"(?:\\.|[^"\\\n])*"|'(?:\\.|[^'\\\n])*'|url\([^)]*\)/gi, "");
  const selectors = text.match(/[^{};]+(?=\{)/g)?.join("\n") ?? "";
  for (const match of selectors.matchAll(/\.(-?[a-z_][\w-]*)/gi)) {
    const token = match[1];
    if (!token || token.toLowerCase() === "root") continue;
    count(`.${token}`);
  }
}

// Count source locations, not runtime instances or tests.
for (const file of globSync("src/**/*.{vue,ts,js}", { cwd: root })) {
  if (/(^|[\\/])__tests__[\\/]|\.(test|spec|d)\.[jt]s$/.test(file)) continue;
  scanFile(file);
}
scan(parseHTML(read(join(root, "public/index.html")).replace(/\{\{.*?\}\}/g, "")).children);
scan(parseHTML(read(join(root, "../backend/internal/web/theme_preview.html"))).children);
for (const file of globSync("src/css/**/*.css", { cwd: root })) scanStylesheet(file);
for (const file of globSync("../backend/internal/themes/bundled/*.css", { cwd: root })) scanStylesheet(file);

count(":root");

const rows = [...counts].sort(([a, x], [b, y]) => y - x || (a < b ? -1 : a > b ? 1 : 0))
  .map(([selector, uses]) => ({ selector, uses }));
const json = `[\n  ${rows.map(row => JSON.stringify(row)).join(",\n  ")}\n]\n`;

if (process.argv.includes("--check")) {
  if (!existsSync(jsonOutput) || readFileSync(jsonOutput, "utf8") !== json) {
    console.error("Class inventory out of date. Run make sync-classes.");
    process.exitCode = 1;
  }
} else {
  writeFileSync(jsonOutput, json);
}
console.log(`${rows.length} selectors.`);