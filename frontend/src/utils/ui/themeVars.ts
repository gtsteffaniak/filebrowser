export type ThemeScope = ":root" | ".dark-mode";

interface Declaration {
  name: string;
  value: string;
  start: number;
  valueStart: number;
  end: number;
}

interface Rule {
  start: number;
  bodyStart: number;
  bodyEnd: number;
  declarations: Declaration[];
}

// Comments are blanked with spaces
function maskComments(source: string): string {
  return source.replace(/\/\*[\s\S]*?\*\//g, (comment) => " ".repeat(comment.length));
}

function isNested(source: string, index: number): boolean {
  const before = source.slice(0, index);
  return before.split("{").length > before.split("}").length;
}

function findRules(source: string, scope: ThemeScope): Rule[] {
  const rules: Rule[] = [];
  const masked = maskComments(source);
  for (const match of masked.matchAll(/([^{}]*)\{([^{}]*)\}/g)) {
    const [text, selector = "", body = ""] = match;
    if (selector.trim() !== scope || isNested(masked, match.index)) continue;
    const bodyStart = match.index + selector.length + 1;
    const declarations: Declaration[] = [];
    let offset = bodyStart;
    for (const part of body.split(";")) {
      const colon = part.indexOf(":");
      if (colon >= 0) {
        const rest = part.slice(colon + 1);
        declarations.push({
          name: part.slice(0, colon).trim(),
          value: rest.replace(/!important\s*$/i, "").trim(),
          start: offset + part.length - part.trimStart().length,
          valueStart: offset + colon + 1 + rest.length - rest.trimStart().length,
          end: offset + part.trimEnd().length,
        });
      }
      offset += part.length + 1;
    }
    rules.push({
      start: match.index + selector.length - selector.trimStart().length,
      bodyStart,
      bodyEnd: match.index + text.length - 1,
      declarations,
    });
  }
  return rules;
}

function findDeclarations(source: string, scope: ThemeScope, name: string): Declaration[] {
  return findRules(source, scope)
    .flatMap((rule) => rule.declarations)
    .filter((declaration) => declaration.name === name);
}

export function getThemeVar(source: string, scope: ThemeScope, name: string): string | undefined {
  return findDeclarations(source, scope, name).at(-1)?.value;
}

export function setThemeVar(
  source: string,
  scope: ThemeScope,
  name: string,
  value: string,
  important = false,
): string {
  const text = important ? `${value} !important` : value;
  const existing = findDeclarations(source, scope, name).at(-1);
  if (existing) {
    return source.slice(0, existing.valueStart) + text + source.slice(existing.end);
  }
  const line = `  ${name}: ${text};\n`;
  const rule = findRules(source, scope).at(-1);
  if (rule) {
    const body = maskComments(source).slice(rule.bodyStart, rule.bodyEnd).trimEnd();
    const separatorAt = rule.bodyStart + body.length;
    const separator = body && !body.endsWith(";") ? ";" : "";
    const head = source.slice(0, separatorAt) + separator + source.slice(separatorAt, rule.bodyEnd);
    return `${head.trimEnd()}\n${line}${source.slice(rule.bodyEnd)}`;
  }
  const block = `${scope} {\n${line}}\n`;
  if (!source.trim()) return block;
  return scope === ":root" ? `${block}\n${source}` : `${source.trimEnd()}\n\n${block}`;
}

export function removeThemeVar(source: string, scope: ThemeScope, name: string): string {
  let next = source;
  for (const declaration of findDeclarations(source, scope, name).toReversed()) {
    const after = next.slice(declaration.end).replace(/^[ \t]*;?[ \t]*\n?/, "");
    next = next.slice(0, declaration.start).replace(/[ \t]+$/, "") + after;
  }
  if (next === source) return source;
  for (const rule of findRules(next, scope).toReversed()) {
    if (next.slice(rule.bodyStart, rule.bodyEnd).trim()) continue;
    next = next.slice(0, rule.start) + next.slice(rule.bodyEnd + 1).replace(/^\n{1,2}/, "");
  }
  return next;
}
