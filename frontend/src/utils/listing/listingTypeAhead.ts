const TYPE_AHEAD_RESET_MS = 1000;

export interface TypeAheadItem {
  name: string;
  index: number;
}

export interface TypeAheadResult<T extends TypeAheadItem> {
  prefix: string;
  matches: T[];
  /** Position in `matches` of the item to select */
  nextPos: number;
}

const session = {
  prefix: "",
  lastKey: "",
};

let resetTimeoutId: ReturnType<typeof setTimeout> | null = null;

export function normalizeTypeAheadName(name: string): string {
  return name.normalize("NFC").toLocaleLowerCase();
}

export function getTypeAheadPrefix(): string {
  return session.prefix;
}

export function isTypeAheadSessionActive(): boolean {
  return session.prefix !== "";
}

function clearResetTimeout(): void {
  if (resetTimeoutId !== null) {
    clearTimeout(resetTimeoutId);
    resetTimeoutId = null;
  }
}

export function resetTypeAheadSession(): void {
  clearResetTimeout();
  session.prefix = "";
  session.lastKey = "";
}

function scheduleTypeAheadReset(): void {
  clearResetTimeout();
  resetTimeoutId = setTimeout(resetTypeAheadSession, TYPE_AHEAD_RESET_MS);
}

export function processTypeAheadKey<T extends TypeAheadItem>(
  key: string,
  items: T[],
  selectedIndex: number | null = null,
): TypeAheadResult<T> {
  if (!/^[a-z0-9]$/i.test(key)) {
    return { prefix: session.prefix, matches: [], nextPos: 0 };
  }
  const lowerKey = key.toLocaleLowerCase();

  // Repeating a key cycles through the matches instead of extending the prefix
  const isSameKeyRepeat = lowerKey === session.lastKey && isTypeAheadSessionActive();
  if (!isSameKeyRepeat) {
    session.prefix += lowerKey;
  }
  session.lastKey = lowerKey;
  scheduleTypeAheadReset();

  const { prefix } = session;
  const normalizedPrefix = normalizeTypeAheadName(prefix);
  const matches = items.filter((item) => normalizeTypeAheadName(item.name).startsWith(normalizedPrefix));

  let nextPos = 0;
  if (isSameKeyRepeat && selectedIndex !== null) {
    const curPos = matches.findIndex((match) => match.index === selectedIndex);
    if (curPos !== -1) {
      nextPos = (curPos + 1) % matches.length;
    }
  }

  return { prefix, matches, nextPos };
}
