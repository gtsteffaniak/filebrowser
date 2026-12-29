/** Any value a wrapped function can take as an argument. */
type Argument = object | string | number | bigint | boolean | symbol | null | undefined;

/**
 * Trailing-edge debounce: `fn` runs once, `wait` ms after the last call, with the
 * arguments from that last call. The returned function exposes `cancel()` to drop
 * a pending invocation (e.g. when a search is closed before it fires).
 */
export function debounce<A extends Argument[]>(fn: (...args: A) => void, wait: number) {
  let timer: ReturnType<typeof setTimeout> | null = null;
  const debounced = (...args: A) => {
    if (timer !== null) {
      clearTimeout(timer);
    }
    timer = setTimeout(() => {
      timer = null;
      fn(...args);
    }, wait);
  };
  debounced.cancel = () => {
    if (timer !== null) {
      clearTimeout(timer);
      timer = null;
    }
  };
  return debounced;
}

/** Leading-edge throttle: runs `func` at most once per `limit` ms. */
export function throttle<A extends Argument[], T = void>(func: (this: T, ...args: A) => void, limit: number) {
  let inThrottle = false;
  return function (this: T, ...args: A) {
    if (!inThrottle) {
      func.apply(this, args);
      inThrottle = true;
      setTimeout(() => {
        inThrottle = false;
      }, limit);
    }
  };
}
