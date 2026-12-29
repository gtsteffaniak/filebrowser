import { existsSync, globSync, readFileSync, writeFileSync } from "node:fs";
import { join } from "node:path";
import type { Node } from "@babel/types";
import { NodeTypes, parse as parseHTML, type TemplateChildNode } from "@vue/compiler-dom";
import { parse } from "vue/compiler-sfc";

const root = join(import.meta.dirname, "..");
const jsonOutput = join(root, "src/utils/ui/class-inventory.json");
const goOutput = join(root, "../backend/internal/themes/css/allowed_selectors_gen.go");
const read = (file: string) => readFileSync(file, "utf8");

const classNames = new Set<string>();
const idNames = new Set<string>();
const typeNames = new Set<string>();
const counts = new Map<string, number>();

function noteClass(name: string) {
  classNames.add(name.toLowerCase());
}
function noteId(name: string) {
  idNames.add(name.toLowerCase());
}
function noteType(name: string) {
  if (/^[a-z][\w-]*$/i.test(name)) typeNames.add(name.toLowerCase());
}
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
    noteType(node.tag);
    count(node.tag);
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
          if (name === "class") noteClass(token);
          else noteId(token);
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
    if (errors.length) throw new Error(relativeFromFrontend + " " + errors.join("\n"));
    scan(descriptor.template?.ast?.children ?? []);
    script = [descriptor.script?.content, descriptor.scriptSetup?.content].join("\n");
  }
  for (const match of script.matchAll(/\.classList\.(?:toggle|add)\(\s*["']([\w-]+)["']/g)) {
    count("." + match[1]);
    noteClass(match[1]);
  }
}

function scanStylesheet(relativePath: string) {
  const text = read(join(root, relativePath))
    .replace(/\/\*[\s\S]*?\*\//g, "")
    .replace(/\/\/[^\n]*/g, "");
  for (const match of text.matchAll(/\.(-?[a-z_][\w-]*)/gi)) {
    const token = match[1];
    if (token.toLowerCase() === "root") continue;
    noteClass(token);
    count("." + token.toLowerCase());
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

noteClass("dark-mode");
count(":root");

function goMap(name: string, keys: Iterable<string>) {
  const sorted = [...keys].sort((a, b) => a.localeCompare(b));
  const entries = sorted.map(k => `\t${JSON.stringify(k)}: {},`).join("\n");
  return `var ${name} = map[string]struct{}{\n${entries}\n}`;
}

const goSource = `// Code generated by frontend/scripts/build-class-inventory.ts; DO NOT EDIT.

package css

${goMap("allowedTypeSelectors", typeNames)}

${goMap("allowedIDs", idNames)}

${goMap("allowedClasses", classNames)}
`;

const rows = [...counts].sort(([a, x], [b, y]) => y - x || (a < b ? -1 : a > b ? 1 : 0))
  .map(([selector, uses]) => ({ selector, uses }));
const json = "[\n  " + rows.map(row => JSON.stringify(row)).join(",\n  ") + "\n]\n";

if (process.argv.includes("--check")) {
  let failed = false;
  if (!existsSync(jsonOutput) || readFileSync(jsonOutput, "utf8") !== json) {
    console.error("Class inventory out of date. Run make sync-classes.");
    failed = true;
  }
  if (!existsSync(goOutput) || readFileSync(goOutput, "utf8") !== goSource) {
    console.error("Theme selector allowlist out of date. Run make sync-classes.");
    failed = true;
  }
  if (failed) process.exitCode = 1;
} else {
  writeFileSync(jsonOutput, json);
  writeFileSync(goOutput, goSource);
}
console.log(rows.length + " selectors (" + classNames.size + " classes, " + idNames.size + " ids, " + typeNames.size + " elements).");