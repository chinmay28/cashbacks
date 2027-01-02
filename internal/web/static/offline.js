// Working without the server: what was last read is kept, and shown when
// the server cannot be reached.
//
// Nothing here touches the page or the network, so it runs under test
// (extension/test/dashboard-offline.test.ts).

const MINUTE = 60 * 1000;

/** The wait before the first look for the server, and the longest wait. */
export const FIRST_RETRY_MS = 5 * MINUTE;
export const LONGEST_RETRY_MS = 60 * MINUTE;

/**
 * How long to wait before look number `attempt` (0 is the first) for a
 * server that cannot be reached: five minutes, then twice as long each
 * time, and never more than an hour. 5, 10, 20, 40, 60, 60, ... minutes.
 */
export function retryDelayMs(attempt) {
  const n = Math.max(0, Math.floor(Number(attempt) || 0));
  // 2 ** 4 already passes the hour; the cap keeps a large n finite.
  return Math.min(FIRST_RETRY_MS * 2 ** Math.min(n, 8), LONGEST_RETRY_MS);
}

/**
 * True when a failed request says the server could not be reached, as
 * against the server answering with a refusal. `err` is what fetch threw
 * (a TypeError, or an AbortError after a timeout) or an error that carries
 * the `status` of a gateway that found nothing behind it.
 */
export function unreachable(err) {
  if (!err) return false;
  if (err.name === "TypeError" || err.name === "AbortError" || err.name === "TimeoutError") return true;
  return err.status === 502 || err.status === 503 || err.status === 504;
}

const PREFIX = "cashbacks.saved:";

/**
 * A store of the last answer to each read, kept in `storage` (the page's
 * localStorage, or anything with getItem, setItem, removeItem, key and
 * length).
 *
 *   put(path, data)  keeps the answer and when it was read
 *   get(path)        returns {data, at} or null; `at` is epoch milliseconds
 *   oldest()         the earliest `at` of everything kept, or null
 *   clear()          forgets everything this store kept, and nothing else
 *
 * A store that is full forgets everything and keeps the new answer; one
 * that still cannot keep it does nothing. Keeping never throws.
 */
export function createSaved(storage, now = () => Date.now()) {
  const names = () => {
    const out = [];
    for (let i = 0; i < storage.length; i++) {
      const k = storage.key(i);
      if (k && k.startsWith(PREFIX)) out.push(k);
    }
    return out;
  };
  const read = (key) => {
    try {
      const got = JSON.parse(storage.getItem(key) ?? "null");
      return got && typeof got.at === "number" && "data" in got ? got : null;
    } catch {
      return null;
    }
  };
  const clear = () => names().forEach((k) => storage.removeItem(k));
  return {
    put(path, data) {
      const text = JSON.stringify({ at: now(), data });
      try {
        storage.setItem(PREFIX + path, text);
      } catch {
        clear();
        try {
          storage.setItem(PREFIX + path, text);
        } catch {
          /* too large to keep at all */
        }
      }
    },
    get: (path) => read(PREFIX + path),
    oldest() {
      const times = names().map((k) => read(k)?.at).filter((at) => typeof at === "number");
      return times.length ? Math.min(...times) : null;
    },
    clear,
  };
}

/**
 * Looks for the server again on the schedule of retryDelayMs, until told
 * to stop.
 *
 *   start()  begins waiting, if not waiting already
 *   now()    looks at once; if that fails, the next look is in five
 *            minutes and the schedule starts over from there
 *   stop()   stops waiting
 *
 * `probe` resolves to true when the server answered. `onBack` runs once
 * when it did, after which the watch is stopped. `timers` is
 * {set(fn, ms), clear(id)}; the default is the page's own.
 */
export function createWatch(probe, onBack, timers = { set: (fn, ms) => setTimeout(fn, ms), clear: (id) => clearTimeout(id) }) {
  let attempt = 0;
  let timer = null;
  let looking = false;
  const stop = () => {
    if (timer !== null) timers.clear(timer);
    timer = null;
  };
  const wait = () => {
    stop();
    timer = timers.set(look, retryDelayMs(attempt));
  };
  async function look() {
    if (looking) return false;
    looking = true;
    timer = null;
    let up = false;
    try {
      up = (await probe()) === true;
    } catch {
      up = false;
    }
    looking = false;
    if (up) {
      attempt = 0;
      onBack();
      return true;
    }
    attempt++;
    wait();
    return false;
  }
  return {
    start() {
      if (timer === null && !looking) wait();
    },
    now() {
      stop();
      attempt = -1; // a failed look makes it 0: five minutes
      return look();
    },
    stop() {
      stop();
      attempt = 0;
    },
    /** True while a look is scheduled or under way. */
    get waiting() {
      return timer !== null || looking;
    },
  };
}
