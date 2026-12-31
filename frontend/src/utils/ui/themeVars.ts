export type ThemeScope = ":root" | ".dark-mode";

interface Declaration {
  name: string;
  value: string;
  start: number;
  valueStart: number;
  end: number;
  important: boolean;
  shared: boolean;
  ruleEnd: number;
}

interface Rule {
  start: number;
  bodyStart: number;
  bodyEnd: number;
  selectors: string[];
  selectorText: string[];
  declarations: Declaration[];
}

interface ParsedSource {
  source: string;
  masked: string;
  rules: Rule[];
}

const CSS_TOKEN = /\/\*[\s\S]*?(?:\*\/|$)|"(?:\\[\s\S]|[^"\\\n])*"?|'(?:\\[\s\S]|[^'\\\n])*'?|[()[\]{}:;,]/g;

function maskSource(source: string): { code: string; masked: string } {
  const code = source.replace(CSS_TOKEN, (token) => (token.startsWith("/*") ? " ".repeat(token.length) : token));
  let depth = 0;
  const masked = code.replace(CSS_TOKEN, (token) => {
    if (token.startsWith('"') || token.startsWith("'")) return "_".repeat(token.length);
    if (token === "(" || token === "[") depth++;
    else if (token === ")" || token === "]") depth--;
    else if (depth > 0) return "_";
    return token;
  });
  return { code, masked };
}

interface Span {
  from: number;
  to: number;
}

function parseDeclaration(code: string, masked: string, { from, to }: Span, shared: boolean, ruleEnd: number): Declaration[] {
  const part = masked.slice(from, to);
  const colon = part.indexOf(":");
  if (colon < 0) return [];
  const raw = code.slice(from, to);
  const rest = raw.slice(colon + 1);
  const priority = part.slice(colon + 1).match(/!\s*important\s*$/i)?.[0] ?? "";
  const end = from + raw.trimEnd().length;
  return [{
    name: raw.slice(0, colon).trim(),
    value: rest.slice(0, rest.length - priority.length).trim(),
    start: from + raw.length - raw.trimStart().length,
    valueStart: Math.min(from + colon + 1 + rest.length - rest.trimStart().length, end),
    end,
    important: priority !== "",
    shared,
    ruleEnd,
  }];
}

function parseRule(code: string, masked: string, prelude: Span, bodyEnd: number, spans: Span[]): Rule {
  const selector = masked.slice(prelude.from, prelude.to);
  const selectors: string[] = [];
  const selectorText: string[] = [];
  let offset = prelude.from;
  for (const entry of selector.split(",")) {
    selectors.push(entry.trim());
    selectorText.push(code.slice(offset, offset + entry.length).trim());
    offset += entry.length + 1;
  }
  const shared = selectors.length > 1;
  return {
    start: prelude.from + selector.length - selector.trimStart().length,
    bodyStart: prelude.to + 1,
    bodyEnd,
    selectors,
    selectorText,
    declarations: spans.flatMap((span) => parseDeclaration(code, masked, span, shared, bodyEnd + 1)),
  };
}

let lastParsed: ParsedSource | undefined;

function parseSource(source: string): ParsedSource {
  if (lastParsed?.source === source) return lastParsed;
  const { code, masked } = maskSource(source);
  const rules: Rule[] = [];
  let depth = 0;
  let start = 0;
  let prelude: Span = { from: 0, to: 0 };
  let spans: Span[] = [];
  for (const { 0: token, index } of masked.matchAll(/[{};]/g)) {
    if (token === "{") {
      if (depth === 0) {
        prelude = { from: start, to: index };
        spans = [];
        start = index + 1;
      }
      depth++;
    } else if (token === ";") {
      if (depth > 1) continue;
      if (depth === 1) spans.push({ from: start, to: index });
      start = index + 1;
    } else {
      if (depth === 1) {
        spans.push({ from: start, to: index });
        rules.push(parseRule(code, masked, prelude, index, spans));
      }
      depth = Math.max(depth - 1, 0);
      if (depth <= 1) start = index + 1;
    }
  }
  lastParsed = { source, masked, rules };
  return lastParsed;
}

function findRules(source: string, scopes: ThemeScope[]): Rule[] {
  return parseSource(source).rules.filter((rule) => scopes.some((scope) => rule.selectors.includes(scope)));
}

// the last !important otherwise the last one
function findWinner(source: string, scopes: ThemeScope[], name: string): Declaration | undefined {
  const declarations = findRules(source, scopes)
    .flatMap((rule) => rule.declarations)
    .filter((declaration) => declaration.name === name);
  return declarations.findLast((declaration) => declaration.important) ?? declarations.at(-1);
}

const appliedScopes = (scope: ThemeScope): ThemeScope[] => (scope === ".dark-mode" ? [":root", ".dark-mode"] : [":root"]);

export function getThemeVar(source: string, scope: ThemeScope, name: string): string | undefined {
  return findWinner(source, [scope], name)?.value;
}

/** The value the browser uses while the scope mode is active */
export function getEffectiveThemeVar(source: string, scope: ThemeScope, name: string): string | undefined {
  return findWinner(source, appliedScopes(scope), name)?.value;
}

export function setThemeVar(
  source: string,
  scope: ThemeScope,
  name: string,
  value: string,
  important = false,
): string {
  const existing = findWinner(source, appliedScopes(scope), name);
  const own = findWinner(source, [scope], name);
  const priority = important || !!existing?.important;
  const text = priority ? `${value} !important` : value;
  if (own && !own.shared && existing && own.start >= existing.start) {
    if (own.value === value && own.important === priority) return source;
    return source.slice(0, own.valueStart) + text + source.slice(own.end);
  }
  const line = `  ${name}: ${text};\n`;
  const rule = findRules(source, [scope])
    .filter((candidate) => candidate.selectors.length === 1 && (!existing || candidate.start > existing.ruleEnd))
    .at(-1);
  if (rule) {
    const body = parseSource(source).masked.slice(rule.bodyStart, rule.bodyEnd).trimEnd();
    const separatorAt = rule.bodyStart + body.length;
    const separator = body && !/[;}]$/.test(body) ? ";" : "";
    const head = source.slice(0, separatorAt) + separator + source.slice(separatorAt, rule.bodyEnd);
    return `${head.trimEnd()}\n${line}${source.slice(rule.bodyEnd)}`;
  }
  const block = `${scope} {\n${line}}\n`;
  if (!source.trim()) return block;
  if (existing && scope === ":root") {
    return `${source.slice(0, existing.ruleEnd)}\n\n${block.trimEnd()}${source.slice(existing.ruleEnd)}`;
  }
  return scope === ":root" ? `${block}\n${source}` : `${source.trimEnd()}\n\n${block}`;
}

export function removeThemeVar(source: string, scope: ThemeScope, name: string): string {
  let next = source;
  for (const rule of findRules(source, [scope]).toReversed()) {
    const targets = rule.declarations.filter((declaration) => declaration.name === name);
    if (!targets.length) continue;
    const open = rule.bodyStart - 1;
    let body = source.slice(open, rule.bodyEnd + 1);
    for (const declaration of targets.toReversed()) {
      const after = body.slice(declaration.end - open).replace(/^[ \t]*;?[ \t]*\n?/, "");
      body = body.slice(0, declaration.start - open).replace(/[ \t]+$/, "") + after;
    }
    const empty = !body.slice(1, -1).trim();
    const others = rule.selectorText.filter((_, index) => rule.selectors[index] !== scope);
    let replacement = empty ? "" : `${source.slice(rule.start, open)}${body}`;
    if (others.length) {
      const kept = `${others.join(", ")} ${source.slice(open, rule.bodyEnd + 1)}`;
      replacement = empty ? kept : `${kept}\n\n${scope} ${body}`;
    }
    const tail = next.slice(rule.bodyEnd + 1);
    next = next.slice(0, rule.start) + replacement + (replacement ? tail : tail.replace(/^\n{1,2}/, ""));
  }
  if (next === source || parseSource(next).masked.includes("{")) return next;
  return next.trim() ? `${next.trimEnd()}\n\n:root {}\n` : ":root {}\n";
}
